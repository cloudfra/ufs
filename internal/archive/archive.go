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

// Package archive opens archives (zip, tar, 7z, rar and compressed tar) as
// read-only file systems, and creates archives (zip, tar and compressed tar)
// from a local directory. It is the only package that imports
// github.com/mholt/archives.
package archive

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mholt/archives"

	"github.com/cloudfra/ufs/drivers/common/buffile"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var extList = []string{".tar", ".tar.gz", ".tar.bz2", ".tar.xz", ".tar.lz4", ".tar.br", ".tar.zst", ".rar", ".zip", ".7z"}

// FS is a read-only file system over the contents of an archive. Close
// releases the archive file, after which the operations report
// [fs.ErrClosed].
//
// Stat and ReadDir are part of the interface because the archive library
// answers both from entry metadata, which is much cheaper than the io/fs
// fallbacks that go through Open. Anything else, such as reading a whole
// file, has no faster path than Open and is left to the io/fs helpers.
type FS interface {
	fs.FS
	fs.StatFS
	fs.ReadDirFS
	io.Closer
}

// IsMountablePath reports whether name has the extension of an archive format
// that New can open.
func IsMountablePath(name string) bool {
	lowerPath := strings.ToLower(name)
	for _, suffix := range extList {
		if strings.HasSuffix(lowerPath, suffix) {
			return true
		}
	}
	return false
}

// New opens the archive at the local path name. A directory is opened as a
// file system over its contents.
func New(ctx context.Context, name string) (FS, error) {
	info, err := osutil.Stat(name)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		fsys, err := archives.FileSystem(ctx, name, nil)
		if err != nil {
			return nil, err
		}
		return makeArchiveFS(fsys, name, nil), nil
	}

	// Open the file ourselves and hand archives.FileSystem a stream rather than
	// a bare path. archives.ArchiveFS.Open re-opens the file with os.Open on every
	// call when given only a Path, and leaks that handle whenever the opened name
	// is a directory within the archive (its dirFile.Close is a no-op that never
	// references the opened file). Passing a Stream makes ArchiveFS reuse this
	// single file instead, so the only handle to close is the one we own here.
	file, err := osutil.Open(filepath.Clean(name))
	if err != nil {
		return nil, err
	}
	fsys, err := fileSystem(ctx, name, file)
	if err != nil {
		return nil, ufserrors.Join(err, file.Close())
	}
	return makeArchiveFS(fsys, name, file), nil
}

// NewFromFile opens the archive held by the open file. A file that does not
// support seeking and random reads is copied into a temporary file that does
// and closed once the copy is made. name is the archive's file name and is
// used to help identify its format. The returned FS closes on Close the
// file it ends up reading; on error the file it was given is left open.
func NewFromFile(ctx context.Context, name string, file fs.File) (FS, error) {
	readerAtSeeker, ok := file.(archives.ReaderAtSeeker)
	buffered := false
	if !ok {
		buffer, err := buffile.NewLocalFileCopy(name, file, 0, time.Time{})
		if err != nil {
			return nil, err
		}
		if closeErr := file.Close(); closeErr != nil {
			return nil, ufserrors.Join(closeErr, buffer.Close())
		}
		file, readerAtSeeker, buffered = buffer, buffer, true
	}
	fsys, err := fileSystem(ctx, name, readerAtSeeker)
	if err != nil {
		if buffered {
			// The copy is ours to release; the file we were given was
			// already closed when the copy was made.
			return nil, ufserrors.Join(err, file.Close())
		}
		return nil, err
	}
	return makeArchiveFS(fsys, name, file), nil
}

type archiveFS struct {
	fsys    fs.FS
	name    string
	closer  io.Closer
	indexed sync.Once
	// isIndexed is set once ensureIndexed has successfully built the
	// underlying archive's implicit-directory index, letting Open skip
	// straight to fsys.fsys.Open on every later call instead of repeating the
	// detect-mismatch-then-retry dance. It stays false if indexing failed, so
	// a failed attempt keeps falling back to the slow path (which still works
	// for every explicit entry; only unindexed implicit directories need the
	// index).
	isIndexed atomic.Bool
	// closed is set by the first Close. fsys and closer are never changed
	// after makeArchiveFS, so an operation can never meet a nil archive
	// because another goroutine called Close. Closing a file system that is
	// still in use is the caller's to avoid: an operation that was already
	// under way may meet the released archive and report its error, and a
	// caller that serves the file system concurrently (a host mount or a grpc
	// server) drains its own operations before it closes it.
	closed atomic.Bool
}

func makeArchiveFS(fsys fs.FS, name string, closer io.Closer) *archiveFS {
	return &archiveFS{
		fsys:   fsys,
		name:   name,
		closer: closer,
	}
}

// ensureIndexed triggers the underlying archives.ArchiveFS's implicit-directory
// index build, which requires a full pass over every entry: the mholt/archives
// library has no mode to index directory structure alone, so this is the
// cheapest correct option without bypassing the library to parse archives
// ourselves. It runs at most once per archiveFS (sync.Once) and only when
// Open has already detected that the library returned the wrong entry for an
// implicit directory, so well-formed archives and plain file access never pay
// this cost.
func (fsys *archiveFS) ensureIndexed() {
	fsys.indexed.Do(func() {
		rdfs, ok := fsys.fsys.(fs.ReadDirFS)
		if !ok {
			return
		}
		if _, err := rdfs.ReadDir("."); err != nil {
			slog.Warn("failed to index archive", "name", fsys.name, "error", err)
			return
		}
		fsys.isIndexed.Store(true)
	})
}

// isClosed reports whether Close has already released the archive.
func (fsys *archiveFS) isClosed() bool {
	return fsys.closed.Load()
}

// Open opens name in the underlying FS. If the archive returns an entry
// whose name doesn't match (implicit directory bug in non-indexed archives),
// it triggers an index build and retries once. Once the archive is known to be
// indexed, name always resolves correctly on the first try, so later calls
// skip the detect-and-retry dance entirely. A closed file system reports
// [fs.ErrClosed].
func (fsys *archiveFS) Open(name string) (fs.File, error) {
	if fsys.isClosed() {
		return nil, ufserrors.NewPathError(types.OpOpen, name, fs.ErrClosed)
	}
	if fsys.isIndexed.Load() {
		return snapshotDir(fsys.fsys.Open(name))
	}

	f, err := fsys.fsys.Open(name)
	if err != nil {
		return nil, err
	}
	if name == "." {
		return snapshotDirFile(f), nil
	}
	info, statErr := f.Stat()
	if statErr != nil || info.Name() == path.Base(name) {
		return snapshotDirFile(f), nil
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("cannot close %q, %w", name, err)
	}
	fsys.ensureIndexed()
	return snapshotDir(fsys.fsys.Open(name))
}

// snapshotDir adapts an archive library handle for a directory so that it
// reports the end of its listing, which io/fs requires and the library does
// not: its handles answer every ReadDir with the whole listing again.
func snapshotDir(file fs.File, err error) (fs.File, error) {
	if err != nil {
		return nil, err
	}
	return snapshotDirFile(file), nil
}

func snapshotDirFile(file fs.File) fs.File {
	dir, ok := file.(fs.ReadDirFile)
	if !ok {
		return file
	}
	return &snapshotDirFileHandle{ReadDirFile: dir}
}

// snapshotDirFileHandle answers ReadDir from one snapshot of the directory
// listing, tracking the position the library's handle does not.
type snapshotDirFileHandle struct {
	fs.ReadDirFile
	entries []fs.DirEntry
	off     int
	listed  bool
}

func (dir *snapshotDirFileHandle) ReadDir(n int) ([]fs.DirEntry, error) {
	if !dir.listed {
		entries, err := dir.ReadDirFile.ReadDir(-1)
		if err != nil {
			return nil, err
		}
		dir.entries = entries
		dir.listed = true
	}
	rest := dir.entries[dir.off:]
	if n <= 0 {
		dir.off = len(dir.entries)
		return rest, nil
	}
	if len(rest) == 0 {
		return nil, io.EOF
	}
	if n < len(rest) {
		rest = rest[:n]
	}
	dir.off += len(rest)
	return rest, nil
}

// Stat forwards to the library's own Stat rather than leaving callers to the
// fs.Stat fallback of Open followed by File.Stat. archives.ArchiveFS.Stat
// resolves implicit directories correctly on its own (it compares the full
// in-archive path, not just the base name), so unlike Open it never needs
// ensureIndexed, and it avoids opening (and decompressing into) a content
// stream just to read metadata. A closed file system reports [fs.ErrClosed].
func (fsys *archiveFS) Stat(name string) (fs.FileInfo, error) {
	if fsys.isClosed() {
		return nil, ufserrors.NewPathError(types.OpStat, name, fs.ErrClosed)
	}
	return fs.Stat(fsys.fsys, name)
}

// ReadDir forwards to the library's own ReadDir, which builds and then reuses
// a directory index, rather than leaving callers to the fs.ReadDir fallback of
// Open followed by ReadDirFile.ReadDir, which would also pay for Open's
// implicit-directory check on every call.
//
// The library answers a name that is absent from that index with an empty
// listing instead of an error, so an empty listing is confirmed with Stat: an
// empty directory that the archive does store stays empty, while a name the
// archive does not store at all reports [fs.ErrNotExist]. A closed file
// system reports [fs.ErrClosed].
func (fsys *archiveFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if fsys.isClosed() {
		return nil, ufserrors.NewPathError(types.OpReadDir, name, fs.ErrClosed)
	}
	entries, err := fs.ReadDir(fsys.fsys, name)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		if _, err := fsys.Stat(name); err != nil {
			return nil, ufserrors.NewPathError(types.OpReadDir, name, fs.ErrNotExist)
		}
	}
	return entries, nil
}

// Close releases the archive file. It is idempotent: only the first call
// closes the underlying reader and every later call reports nil, and it never
// changes fsys or closer, so an operation that was already running keeps the
// archive it is using instead of meeting a nil one, and an operation that
// starts afterwards reports [fs.ErrClosed].
func (fsys *archiveFS) Close() error {
	if !fsys.closed.CompareAndSwap(false, true) {
		return nil
	}
	if fsys.closer != nil {
		return fsys.closer.Close()
	}
	return nil
}
