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

package ops

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// Rename moves the file or directory at oldPath to newPath within fsys, as
// described by [types.RenameFS]. It calls fsys.Rename when fsys implements
// [types.RenameFS]. Otherwise it copies oldPath to newPath and then removes
// oldPath, which is not atomic and does not keep file modes or modification
// times. If the copy fails, the partial copy is removed. Symbolic links and
// other special files cannot be copied and fail with [errors.ErrUnsupported].
func Rename(fsys types.WriteFS, oldPath, newPath string) error {
	if r, ok := fsys.(types.RenameFS); ok {
		return r.Rename(oldPath, newPath)
	}
	if err := pathutil.ValidateRename(types.OpRename, oldPath, newPath); err != nil {
		return err
	}
	return RenameByCopy(fsys, oldPath, fsys, newPath)
}

// RenameByCopy moves oldPath in src to newPath in dst by copying it and then
// removing it from src. The paths must have passed pathutil.ValidateRename
// when src and dst are the same file system.
//
// A name that is taken is refused with [fs.ErrExist], also when somebody takes it
// while the copy is under way, as far as dst can create a file exclusively. A
// failed copy is removed, except for what somebody else put into it. When removing a file from src fails, the copy is
// removed too, so only the original remains. When removing a directory from
// src fails, the copy is kept, as part of the original may already be gone.
func RenameByCopy(src types.WriteFS, oldPath string, dst types.WriteFS, newPath string) error {
	info, err := src.Lstat(oldPath)
	if err != nil {
		return ufserrors.NewLinkError(types.OpRename, oldPath, newPath, err)
	}
	if _, err := dst.Lstat(newPath); err == nil {
		return ufserrors.NewLinkError(types.OpRename, oldPath, newPath, fs.ErrExist)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return ufserrors.NewLinkError(types.OpRename, oldPath, newPath, err)
	}

	c := &treeCopier{src: src, dst: dst}
	if err := c.copyTree(oldPath, newPath, info); err != nil {
		return ufserrors.Join(ufserrors.NewLinkError(types.OpRename, oldPath, newPath, err), c.undo())
	}
	if info.IsDir() {
		if err := src.RemoveAll(oldPath); err != nil {
			return ufserrors.NewLinkError(types.OpRename, oldPath, newPath, err)
		}
		return nil
	}
	if err := src.Remove(oldPath); err != nil {
		return ufserrors.Join(ufserrors.NewLinkError(types.OpRename, oldPath, newPath, err), dst.Remove(newPath))
	}
	return nil
}

// treeCopier copies between two file systems and remembers what it created, so
// that taking a copy back leaves alone what others created next to it.
type treeCopier struct {
	src, dst types.WriteFS
	// created lists the names in dst that the copy made, in the order it made
	// them.
	created []string
}

// copyTree copies the file or directory oldPath in src, described by info, to
// newPath in dst.
func (c *treeCopier) copyTree(oldPath, newPath string, info fs.FileInfo) error {
	switch {
	case info.Mode().IsRegular():
		return c.copyFile(oldPath, newPath)
	case info.IsDir():
		if _, err := c.dst.Lstat(newPath); err == nil {
			return ufserrors.NewPathError(types.OpMkdir, newPath, fs.ErrExist)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := c.dst.MkdirAll(newPath, info.Mode().Perm()); err != nil {
			return err
		}
		c.created = append(c.created, newPath)
		entries, err := c.src.ReadDir(oldPath)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			entryInfo, err := entry.Info()
			if err != nil {
				return err
			}
			if err := c.copyTree(path.Join(oldPath, entry.Name()), path.Join(newPath, entry.Name()), entryInfo); err != nil {
				return err
			}
		}
		return nil
	default:
		return ufserrors.NewPathError(types.OpRename, oldPath, fmt.Errorf("cannot copy a file of type %s, %w", info.Mode().Type(), errors.ErrUnsupported))
	}
}

// copyFile copies the regular file oldPath in src to newPath in dst.
func (c *treeCopier) copyFile(oldPath, newPath string) (err error) {
	r, err := c.src.Open(oldPath)
	if err != nil {
		return err
	}
	defer func() {
		err = ufserrors.Join(err, r.Close())
	}()
	w, err := polyfills.OpenFile(c.dst, newPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	c.created = append(c.created, newPath)
	_, err = io.Copy(w, r)
	return ufserrors.Join(err, w.Close())
}

// undo removes what the copy created, the last name first. Remove refuses a
// directory that somebody else has put something into, which keeps it.
func (c *treeCopier) undo() error {
	var errs []error
	for _, name := range slices.Backward(c.created) {
		if err := c.dst.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return ufserrors.Join(errs...)
}
