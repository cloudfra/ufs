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

// CreateStaged is [types.CreateStagedFS], which [types.WriteFS] does not ask for: a caller asks for it with a type assertion.

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// stagedPrefix starts the name of a file that is not complete yet. A crash is
// the only thing that leaves one behind.
const stagedPrefix = ".ufs-staged-"

var _ types.StagedFile = (*localStagedFile)(nil)

// CreateStaged writes into a hidden file beside name, which Close renames over
// it. A replaced file keeps its permissions and owner. One that this process may
// not write to is refused with [fs.ErrPermission], as Create refuses it, although
// a rename could replace it.
func (fsys *localFS) CreateStaged(name string, perm fs.FileMode) (types.StagedFile, error) {
	if err := validLocalPath(types.OpCreateStaged, name); err != nil {
		return nil, err
	}
	if err := pathutil.ValidateFileName(types.OpCreateStaged, name); err != nil {
		return nil, err
	}
	old, err := fsys.replaceable(name)
	if err != nil {
		return nil, ufserrors.NewPathError(types.OpCreateStaged, name, pathCause(err))
	}
	if old != nil {
		perm = old.Mode().Perm()
	}

	staged := path.Join(path.Dir(name), stagedPrefix+rand.Text())
	f, err := fsys.osFS.OpenFile(staged, os.O_RDWR|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return nil, ufserrors.NewPathError(types.OpCreateStaged, name, pathCause(err))
	}
	sf := &localStagedFile{File: f, root: fsys.osFS, staged: staged, name: name}
	if old != nil {
		if err := keepOwnerAndMode(f, old); err != nil {
			err = ufserrors.NewPathError(types.OpCreateStaged, name, fmt.Errorf("cannot keep the owner and mode of the file to replace: %w", err))
			return nil, ufserrors.Join(err, sf.Abort())
		}
	}
	return sf, nil
}

// replaceable returns the regular file at name, or nil when there is none and
// name is free or a symbolic link.
func (fsys *localFS) replaceable(name string) (fs.FileInfo, error) {
	info, err := fsys.osFS.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	switch {
	case info.IsDir():
		return nil, fmt.Errorf("a directory is in the way: %w", fs.ErrExist)
	case info.Mode().Type() == fs.ModeSymlink:
		return nil, nil
	case !info.Mode().IsRegular():
		return nil, fmt.Errorf("cannot replace a file of type %s: %w", info.Mode().Type(), errors.ErrUnsupported)
	}
	// Only a refusal counts: a program that is running cannot be opened for
	// writing either, and replacing it is what staging is for.
	f, err := fsys.osFS.OpenFile(name, os.O_WRONLY, 0)
	if errors.Is(err, fs.ErrPermission) {
		return nil, err
	}
	if err == nil {
		if err := f.Close(); err != nil {
			return nil, err
		}
	}
	return info, nil
}

// pathCause returns the cause of an error that names the staged file, or the
// operation behind it, so that it can be reported on the name the caller gave.
func pathCause(err error) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		return pathErr.Err
	}
	if linkErr, ok := errors.AsType[*os.LinkError](err); ok {
		return linkErr.Err
	}
	return err
}

// localStagedFile is the hidden file that becomes name.
type localStagedFile struct {
	*os.File
	root   *os.Root
	staged string
	name   string
	synced bool
	done   bool
}

// Stat describes the file under the name it is going to have.
func (f *localStagedFile) Stat() (fs.FileInfo, error) {
	info, err := f.File.Stat()
	if err != nil {
		return nil, err
	}
	return types.NewFileInfo(path.Base(f.name), info.Size(), info.Mode(), info.ModTime()), nil
}

func (f *localStagedFile) Sync() error {
	f.synced = true
	return f.File.Sync()
}

func (f *localStagedFile) Close() error {
	if f.done {
		return ufserrors.NewPathError(types.OpClose, f.name, fs.ErrClosed)
	}
	f.done = true
	err := f.File.Close()
	if err == nil {
		err = f.root.Rename(f.staged, f.name)
	}
	if err != nil {
		return ufserrors.Join(ufserrors.NewPathError(types.OpClose, f.name, pathCause(err)), f.root.Remove(f.staged))
	}
	if !f.synced {
		return nil
	}
	dir, err := osutil.OpenDir(filepath.Join(f.root.Name(), path.Dir(f.name)))
	if err != nil {
		return err
	}
	return ufserrors.Join(dir.Sync(), dir.Close())
}

func (f *localStagedFile) Abort() error {
	if f.done {
		return nil
	}
	f.done = true
	return ufserrors.Join(f.File.Close(), f.root.Remove(f.staged))
}
