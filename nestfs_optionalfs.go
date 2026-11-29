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

package ufs

// The optional interfaces of drivers/types that act on names, passed through
// to the file system holding each name. Without these a caller of [New] gets a
// nest that answers them as unsupported even when the file system under it
// implements them: chmod or a hard link through a mount of a local directory
// would fail although localFS does both.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var (
	_ types.ChmodFS    = (*nestFS)(nil)
	_ types.ChownFS    = (*nestFS)(nil)
	_ types.LchownFS   = (*nestFS)(nil)
	_ types.SymlinkFS  = (*nestFS)(nil)
	_ types.LinkFS     = (*nestFS)(nil)
	_ types.MkdirFS    = (*nestFS)(nil)
	_ types.CopyFileFS = (*nestFS)(nil)
)

// onLeaf runs call on the file system that holds name, with name as that file
// system sees it, inside the read section that keeps the call apart from that
// nest's Close, and puts the nest's path back into a *fs.PathError it returns.
func (fsys *nestFS) onLeaf(op, name string, call func(leaf types.WriteFS, subName string) error) error {
	if err := fsys.validPath(op, name); err != nil {
		return err
	}
	mountFS, subName, err := fsys.getFSAndSubpath(name)
	if err != nil {
		return err
	}
	mountFS.mu.RLock()
	if mountFS.closed.Load() {
		mountFS.mu.RUnlock()
		return ufserrors.NewPathError(op, name, fs.ErrClosed)
	}
	err = call(mountFS.fsys, subName)
	mountFS.mu.RUnlock()
	return rewritePathError(err, name, subName)
}

// Chmod is [types.ChmodFS].
func (fsys *nestFS) Chmod(name string, mode fs.FileMode) error {
	return fsys.onLeaf("chmod", name, func(leaf types.WriteFS, sub string) error {
		return polyfills.Chmod(leaf, sub, mode)
	})
}

// Chown is [types.ChownFS].
func (fsys *nestFS) Chown(name string, uid, gid int) error {
	return fsys.onLeaf("chown", name, func(leaf types.WriteFS, sub string) error {
		return polyfills.Chown(leaf, sub, uid, gid)
	})
}

// Lchown is [types.LchownFS].
func (fsys *nestFS) Lchown(name string, uid, gid int) error {
	return fsys.onLeaf("lchown", name, func(leaf types.WriteFS, sub string) error {
		return polyfills.Lchown(leaf, sub, uid, gid)
	})
}

// Mkdir is [types.MkdirFS]: one directory, in the file system holding name.
func (fsys *nestFS) Mkdir(name string, perm fs.FileMode) error {
	return fsys.onLeaf("mkdir", name, func(leaf types.WriteFS, sub string) error {
		return polyfills.Mkdir(leaf, sub, perm)
	})
}

// Symlink is [types.SymlinkFS]. newname is resolved through the mounts like
// any name; oldname is the link's content, stored as given, so a relative
// target is read relative to the link inside the file system holding it.
func (fsys *nestFS) Symlink(oldname, newname string) error {
	return fsys.onLeaf("symlink", newname, func(leaf types.WriteFS, sub string) error {
		return polyfills.Symlink(leaf, oldname, sub)
	})
}

// Link is [types.LinkFS]. Both names must be in one mounted file system, as
// hard links cannot span two: across mounts it reports an *os.LinkError
// wrapping [errors.ErrUnsupported], as link(2) reports EXDEV.
func (fsys *nestFS) Link(oldname, newname string) error {
	const op = "link"
	if err := pathutil.ValidateNamePair(op, oldname, newname); err != nil {
		return err
	}
	if fsys.closed.Load() {
		return ufserrors.NewLinkError(op, oldname, newname, fs.ErrClosed)
	}
	src, srcSub, err := fsys.getFSAndSubpath(oldname)
	if err != nil {
		return ufserrors.NewLinkError(op, oldname, newname, err)
	}
	dst, dstSub, err := fsys.getFSAndSubpath(newname)
	if err != nil {
		return ufserrors.NewLinkError(op, oldname, newname, err)
	}
	if src != dst {
		return ufserrors.NewLinkError(op, oldname, newname,
			fmt.Errorf("the names are in different mounted file systems: %w", errors.ErrUnsupported))
	}
	src.mu.RLock()
	if src.closed.Load() {
		src.mu.RUnlock()
		return ufserrors.NewLinkError(op, oldname, newname, fs.ErrClosed)
	}
	err = polyfills.Link(src.fsys, srcSub, dstSub)
	src.mu.RUnlock()
	if err != nil {
		return ufserrors.NewLinkError(op, oldname, newname, err)
	}
	return nil
}

// CopyFile is [types.CopyFileFS]. Within one mounted file system it is that
// file system's copy, so a native one (a server-side copy, a reflink) keeps
// its efficiency. Across two the content is streamed from one to the other
// through this nest, after checking that dstPath is not already there.
func (fsys *nestFS) CopyFile(srcPath, dstPath string) error {
	const op = "copy"
	for _, name := range []string{srcPath, dstPath} {
		if err := fsys.validPath(op, name); err != nil {
			return err
		}
		if pathutil.IsCwd(name) {
			return ufserrors.NewPathError(op, name, fs.ErrPermission)
		}
	}
	src, srcSub, err := fsys.getFSAndSubpath(srcPath)
	if err != nil {
		return err
	}
	dst, dstSub, err := fsys.getFSAndSubpath(dstPath)
	if err != nil {
		return err
	}
	if src == dst {
		return fsys.onLeaf(op, srcPath, func(leaf types.WriteFS, _ string) error {
			return polyfills.CopyFile(leaf, srcSub, dstSub)
		})
	}
	if _, err := fsys.Lstat(dstPath); err == nil {
		return ufserrors.NewPathError(op, dstPath, fs.ErrExist)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	in, err := fsys.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close() //nolint:errcheck // a read-only handle has nothing to report on close
	out, err := fsys.Create(dstPath)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		return ufserrors.Join(ufserrors.NewPathError(op, dstPath, err), out.Close())
	}
	return out.Close()
}
