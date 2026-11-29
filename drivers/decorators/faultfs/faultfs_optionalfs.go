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

package faultfs

// The optional interfaces of drivers/types beyond the ones faultFS already
// carries, each with a fault injected first and then passed to the wrapped file
// system through drivers/polyfills, as Chtimes is. Watch is passed through,
// with a fault injected when the watch starts, when the wrapped file system
// watches.

import (
	"context"
	"io"
	"io/fs"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var (
	_ types.ChmodFS     = (*faultFS)(nil)
	_ types.ChownFS     = (*faultFS)(nil)
	_ types.LchownFS    = (*faultFS)(nil)
	_ types.SymlinkFS   = (*faultFS)(nil)
	_ types.LinkFS      = (*faultFS)(nil)
	_ types.MkdirFS     = (*faultFS)(nil)
	_ types.CopyFileFS  = (*faultFS)(nil)
	_ types.WriteFileFS = (*faultFS)(nil)
	_ types.Watcher     = (*watchFaultFS)(nil)
)

// Chmod is [types.ChmodFS].
func (fsys *faultFS) Chmod(name string, mode fs.FileMode) error {
	if err := fsys.maybeInjectFault("chmod", name); err != nil {
		return err
	}
	return polyfills.Chmod(fsys.inner, name, mode)
}

// Chown is [types.ChownFS].
func (fsys *faultFS) Chown(name string, uid, gid int) error {
	if err := fsys.maybeInjectFault("chown", name); err != nil {
		return err
	}
	return polyfills.Chown(fsys.inner, name, uid, gid)
}

// Lchown is [types.LchownFS].
func (fsys *faultFS) Lchown(name string, uid, gid int) error {
	if err := fsys.maybeInjectFault("lchown", name); err != nil {
		return err
	}
	return polyfills.Lchown(fsys.inner, name, uid, gid)
}

// Symlink is [types.SymlinkFS].
func (fsys *faultFS) Symlink(oldname, newname string) error {
	if err := fsys.maybeInjectFault("symlink", newname); err != nil {
		return err
	}
	return polyfills.Symlink(fsys.inner, oldname, newname)
}

// Link is [types.LinkFS]. An injected fault is reported as the *os.LinkError
// the interface asks for.
func (fsys *faultFS) Link(oldname, newname string) error {
	if err := fsys.maybeInjectFault("link", newname); err != nil {
		return ufserrors.NewLinkError("link", oldname, newname, err)
	}
	return polyfills.Link(fsys.inner, oldname, newname)
}

// Mkdir is [types.MkdirFS].
func (fsys *faultFS) Mkdir(name string, perm fs.FileMode) error {
	if err := fsys.maybeInjectFault("mkdir", name); err != nil {
		return err
	}
	return polyfills.Mkdir(fsys.inner, name, perm)
}

// CopyFile is [types.CopyFileFS].
func (fsys *faultFS) CopyFile(srcPath, dstPath string) error {
	if err := fsys.maybeInjectFault("copy", dstPath); err != nil {
		return err
	}
	return polyfills.CopyFile(fsys.inner, srcPath, dstPath)
}

// WriteFile is [types.WriteFileFS].
func (fsys *faultFS) WriteFile(name string, data []byte, perm fs.FileMode) error {
	if err := fsys.maybeInjectFault("writefile", name); err != nil {
		return err
	}
	return polyfills.WriteFile(fsys.inner, name, data, perm)
}

// watchFaultFS is the decorator for a file system that implements
// [types.Watcher]. It is a separate type so that the decorator only claims to
// watch when the file system it wraps does.
type watchFaultFS struct {
	*faultFS
	watcher types.Watcher
}

// Watch injects a fault when the watch starts, then forwards. The changes the
// watch reports are not faulted: they are the wrapped file system's report of
// what happened, not an operation that could fail.
func (fsys *watchFaultFS) Watch(ctx context.Context, name string, hook types.NotifyHook) (io.Closer, error) {
	if err := fsys.maybeInjectFault("watch", name); err != nil {
		return nil, err
	}
	return fsys.watcher.Watch(ctx, name, hook)
}
