// Copyright 2026 Cloudfra
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/archive"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// newWriteArchiveFS mounts the archive at the host path name as a read-write
// file system. Archive formats cannot be modified in place, so the mount is
// simulated: an existing archive is extracted into a temporary directory that
// answers every read and write, and Close rebuilds the archive from that
// directory and replaces the file at name with it. An archive that does not
// exist yet starts empty, so the first edit plus Close creates it. A mount
// that was never edited rebuilds nothing: the file at name stays byte-for-byte
// as it was (or absent, if it was), so reading an archive through this driver
// never rewrites it. Until Close succeeds the file at name is untouched.
//
// The result is an interface, so that it is nil, not a nil *writeArchiveFS in
// an interface, when err is not nil.
func newWriteArchiveFS(ctx context.Context, name string) (types.WriteFS, error) {
	tempDir, cleanup, err := osutil.CreateTempDirectory()
	if err != nil {
		cleanupErr := cleanup()
		return nil, fmt.Errorf("cannot create temp directory, %w", ufserrors.Join(err, cleanupErr))
	}

	// An existing archive seeds the staging directory. One that is absent
	// leaves it empty, which is the archive Close will create.
	stat, err := osutil.Stat(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		cleanupErr := cleanup()
		return nil, fmt.Errorf("cannot stat archive %q, %w", name, ufserrors.Join(err, cleanupErr))
	}
	if stat != nil {
		if stat.IsDir() {
			cleanupErr := cleanup()
			return nil, fmt.Errorf("cannot mount %q as a writable archive, it is a directory, %w", name, cleanupErr)
		}
		if err := archive.Extract(ctx, name, tempDir); err != nil {
			cleanupErr := cleanup()
			return nil, ufserrors.Join(err, cleanupErr)
		}
	}

	lfs, err := newLocalFS(ctx, tempDir)
	if err != nil {
		cleanupErr := cleanup()
		return nil, fmt.Errorf("cannot create local fs for temp directory %s, %w", tempDir, ufserrors.Join(err, cleanupErr))
	}

	// The mount's URI is the file URL of the archive itself, the way
	// localFS names its files, so ufs.New can reopen this mount.
	absName, err := filepath.Abs(name)
	if err != nil {
		cleanupErr := cleanup()
		return nil, fmt.Errorf("cannot resolve archive path %q, %w", name, ufserrors.Join(err, cleanupErr))
	}
	uri := (&url.URL{Scheme: "file", Path: pathutil.CoerceUnix(absName)}).String()

	// The closer is what makes the mount writable: after any edit, it writes
	// the archive from the staging directory before the directory goes away.
	// A mount nobody edited leaves the file at name byte-for-byte as it was
	// (or absent, if it was), so merely reading an archive through this
	// driver never rewrites it. It runs once, so a second Close is a no-op
	// instead of a rebuild against a deleted staging directory. It builds
	// under a context detached from ctx, because Close may arrive after the
	// context that opened the mount is canceled, and a canceled build would
	// throw away the staged edits.
	var once sync.Once
	dirty := &atomic.Bool{}
	buildAndCleanup := func() error {
		var err error
		once.Do(func() {
			if dirty.Load() {
				err = writeArchiveFromDir(context.WithoutCancel(ctx), name, tempDir)
			}
			err = ufserrors.Join(err, cleanup())
		})
		return err
	}
	return &writeArchiveFS{makeTempMountFS(lfs, uri, tempDir, buildAndCleanup), dirty}, nil
}

// writeArchiveFS is the [tempMountFS] that newWriteArchiveFS returns, with
// two differences. It refuses ExternalPath: a staged file's external path
// runs through the temporary staging directory, which is gone once the mount
// closes, so no path outside the archive is ever stable enough to hand out,
// and callers fall back to the path within the archive as they do on a
// read-only mount. And it records on dirty that the mount holds edits, which
// is what settles whether Close rebuilds the archive.
type writeArchiveFS struct {
	*tempMountFS

	// dirty says an operation has changed the staging directory, so Close
	// must rebuild the archive. Every mutating operation sets it.
	dirty *atomic.Bool
}

// Create is [types.CreateFileFS]. It marks the mount dirty before delegating:
// even a created file that is written nothing at all changes the archive.
func (fsys *writeArchiveFS) Create(name string) (types.File, error) {
	fsys.dirty.Store(true)
	return fsys.tempMountFS.Create(name)
}

// MkdirAll is [types.MkdirAllFS]: it marks the mount dirty, then delegates.
func (fsys *writeArchiveFS) MkdirAll(name string, perm fs.FileMode) error {
	fsys.dirty.Store(true)
	return fsys.tempMountFS.MkdirAll(name, perm)
}

// Remove is [types.RemoveFS]: it marks the mount dirty, then delegates.
func (fsys *writeArchiveFS) Remove(name string) error {
	fsys.dirty.Store(true)
	return fsys.tempMountFS.Remove(name)
}

// RemoveAll is [types.RemoveAllFS]: it marks the mount dirty, then delegates.
func (fsys *writeArchiveFS) RemoveAll(name string) error {
	fsys.dirty.Store(true)
	return fsys.tempMountFS.RemoveAll(name)
}

// Rename is [types.RenameFS]: it marks the mount dirty, then delegates.
func (fsys *writeArchiveFS) Rename(oldPath, newPath string) error {
	fsys.dirty.Store(true)
	return fsys.tempMountFS.Rename(oldPath, newPath)
}

// Chtimes is [types.ChtimesFS]: it marks the mount dirty, then delegates,
// because a changed time is a changed entry in a format that stores times.
func (fsys *writeArchiveFS) Chtimes(name string, atime, mtime time.Time) error {
	fsys.dirty.Store(true)
	return fsys.tempMountFS.Chtimes(name, atime, mtime)
}

// ExternalPath is [types.ExternalPathGetFS], answered with the not-supported
// error for every valid name.
func (fsys *writeArchiveFS) ExternalPath(name string) (string, error) {
	if err := pathutil.Validate(types.OpExternalPath, name); err != nil {
		return "", err
	}
	return "", types.ExternalPathNotSupported(name, fsys)
}

// writeArchiveFromDir creates the archive named name holding the contents of
// the directory dir, replacing any file already at name. The new archive is
// written beside the old one and moved over it, so a failed build leaves the
// old archive intact.
func writeArchiveFromDir(ctx context.Context, name, dir string) error {
	tmp, err := osutil.CreateTemp(filepath.Dir(name), "ufs-archive-*")
	if err != nil {
		return fmt.Errorf("cannot create temp file beside %q, %w", name, err)
	}
	err = archive.Create(ctx, name, dir, tmp)
	closeErr := osutil.FlushAndClose(tmp, tmp.Name())
	if err != nil {
		removeErr := osutil.Remove(tmp.Name())
		return ufserrors.Join(err, closeErr, removeErr)
	}
	if closeErr != nil {
		removeErr := osutil.Remove(tmp.Name())
		return ufserrors.Join(closeErr, removeErr)
	}
	if err := osutil.Rename(tmp.Name(), name); err != nil {
		removeErr := osutil.Remove(tmp.Name())
		return fmt.Errorf("cannot replace archive %q, %w", name, ufserrors.Join(err, removeErr))
	}
	return nil
}
