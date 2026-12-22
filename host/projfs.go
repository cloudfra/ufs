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

package host

// The platform-independent parts of the ProjFS mount (mount_windows.go). They
// only touch the ufs interfaces, so they live outside the _windows files and
// their tests run on every platform.

import (
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"
	"sync"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// placeholderFiles maps the IDs that file placeholders carry in their
// ContentID to the current paths of those files in the mounted file system.
// ProjFS asks for a file's data by the name its placeholder had when it was
// created, even after a rename, so the ID is what finds the file.
type placeholderFiles struct {
	mu     sync.Mutex
	paths  map[uint64]string
	lastID uint64
}

// add returns the ID of a new file placeholder for path p. IDs start at 1, so
// zero (a placeholder without version info) is never a known ID.
func (f *placeholderFiles) add(p string) uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.paths == nil {
		f.paths = make(map[uint64]string)
	}
	f.lastID++
	f.paths[f.lastID] = p
	return f.lastID
}

// path returns the current path of the placeholder with the given ID.
func (f *placeholderFiles) path(id uint64) (string, bool) {
	if id == 0 {
		return "", false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.paths[id]
	return p, ok
}

// rename moves the placeholders at or below oldPath to newPath.
func (f *placeholderFiles) rename(oldPath string, newPath string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, p := range f.paths {
		if rest, ok := cutTree(p, oldPath); ok {
			f.paths[id] = newPath + rest
		}
	}
}

// remove forgets the placeholders at or below name, which ProjFS replaces
// with tombstones and never asks for again.
func (f *placeholderFiles) remove(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, p := range f.paths {
		if _, ok := cutTree(p, name); ok {
			delete(f.paths, id)
		}
	}
}

// cutTree reports whether p is root or below it, and returns what follows root
// in p: "" for root itself and "/rest" below it.
func cutTree(p string, root string) (string, bool) {
	if p == root {
		return "", true
	}
	if rest, ok := strings.CutPrefix(p, root); ok && strings.HasPrefix(rest, "/") {
		return rest, true
	}
	return "", false
}

// projectedInfo returns the information ProjFS projects for the entry e of the
// directory dir. The mount projects a symbolic link as the node it points at,
// as GetPlaceholderInfo (Stat) and GetFileData (Open) do, so a link to a
// directory enumerates as a directory and a dangling link fails here as it
// would there.
func projectedInfo(fsys fs.StatFS, dir string, e fs.DirEntry) (fs.FileInfo, error) {
	if e.Type()&fs.ModeSymlink != 0 {
		return fsys.Stat(path.Join(dir, e.Name()))
	}
	return e.Info()
}

// writeBack replaces the content of the file name in fsys with what src holds.
func writeBack(fsys types.WriteFS, name string, src io.Reader) (err error) {
	f, err := fsys.Create(name)
	if err != nil {
		return err
	}
	defer func() {
		err = ufserrors.Join(err, f.Close())
	}()
	_, err = io.Copy(f, src)
	return err
}

// createInBacking makes the file or directory that was just created on the
// host at name in fsys too: an empty file, whose content follows when the
// handle that writes it is closed (see writeBack), or a single directory.
func createInBacking(fsys types.WriteFS, name string, isDir bool) error {
	if isDir {
		return polyfills.Mkdir(fsys, name, fs.ModePerm)
	}
	f, err := fsys.Create(name)
	if err != nil {
		return err
	}
	return f.Close()
}

// removeFromBacking removes name from fsys before the host deletes it. A name
// that fsys does not have was only ever on the host, so the host may delete it.
func removeFromBacking(fsys types.WriteFS, name string) error {
	if err := fsys.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// hresultFromWin32 is HRESULT_FROM_WIN32: it turns a Win32 error code into the
// HRESULT for it. A code that already is an HRESULT, with the failure bit set,
// is returned as it is, and zero (ERROR_SUCCESS) stays S_OK.
func hresultFromWin32(code uint32) uint32 {
	if code == 0 || code&0x80000000 != 0 {
		return code
	}
	return code&0xFFFF | 0x80070000
}
