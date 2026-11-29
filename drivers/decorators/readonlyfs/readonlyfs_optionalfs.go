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

package readonlyfs

// The optional interfaces that change a file system, each refused with
// fs.ErrPermission as Chtimes is, so that a caller asking for one through a
// type assertion is told the view is read-only rather than that the method
// does not exist. The wrapped file system is never asked. Watch, which only
// observes, is passed through when the wrapped file system watches.

import (
	"context"
	"io"
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var (
	_ types.ChmodFS     = (*readOnlyFS)(nil)
	_ types.ChownFS     = (*readOnlyFS)(nil)
	_ types.LchownFS    = (*readOnlyFS)(nil)
	_ types.SymlinkFS   = (*readOnlyFS)(nil)
	_ types.LinkFS      = (*readOnlyFS)(nil)
	_ types.MkdirFS     = (*readOnlyFS)(nil)
	_ types.CopyFileFS  = (*readOnlyFS)(nil)
	_ types.WriteFileFS = (*readOnlyFS)(nil)
	_ types.Watcher     = (*watchReadOnlyFS)(nil)
)

// refuse validates name as op does and refuses the operation.
func refuse(op, name string) error {
	if err := pathutil.Validate(op, name); err != nil {
		return err
	}
	return ufserrors.NewPathError(op, name, fs.ErrPermission)
}

// refuseLink is refuse for an operation on two names, which reports an
// *os.LinkError.
func refuseLink(op, oldname, newname string) error {
	if err := pathutil.ValidateNamePair(op, oldname, newname); err != nil {
		return err
	}
	return ufserrors.NewLinkError(op, oldname, newname, fs.ErrPermission)
}

// Chmod is refused.
func (fsys *readOnlyFS) Chmod(name string, _ fs.FileMode) error { return refuse("chmod", name) }

// Chown is refused.
func (fsys *readOnlyFS) Chown(name string, _, _ int) error { return refuse("chown", name) }

// Lchown is refused.
func (fsys *readOnlyFS) Lchown(name string, _, _ int) error { return refuse("lchown", name) }

// Symlink is refused.
func (fsys *readOnlyFS) Symlink(_, newname string) error { return refuse("symlink", newname) }

// Link is refused.
func (fsys *readOnlyFS) Link(oldname, newname string) error {
	return refuseLink("link", oldname, newname)
}

// Mkdir is refused.
func (fsys *readOnlyFS) Mkdir(name string, _ fs.FileMode) error { return refuse("mkdir", name) }

// CopyFile is refused: the copy is a write to dstPath.
func (fsys *readOnlyFS) CopyFile(srcPath, dstPath string) error {
	if err := pathutil.Validate("copy", srcPath); err != nil {
		return err
	}
	return refuse("copy", dstPath)
}

// WriteFile is refused.
func (fsys *readOnlyFS) WriteFile(name string, _ []byte, _ fs.FileMode) error {
	return refuse("writefile", name)
}

// watchReadOnlyFS is the read-only view of a file system that implements
// [types.Watcher]. It is a separate type so that the view only claims to watch
// when the file system it wraps does.
type watchReadOnlyFS struct {
	*readOnlyFS
	watcher types.Watcher
}

// Watch forwards to the wrapped file system: observing changes made by others
// is a read.
func (fsys *watchReadOnlyFS) Watch(ctx context.Context, name string, hook types.NotifyHook) (io.Closer, error) {
	return fsys.watcher.Watch(ctx, name, hook)
}
