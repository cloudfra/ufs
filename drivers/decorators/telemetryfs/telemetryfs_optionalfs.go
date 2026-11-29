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

package telemetryfs

// The optional interfaces of drivers/types beyond the ones telemetryFS already
// carries, each reported around the call it passes to the wrapped file system
// through drivers/polyfills, as Chtimes is. A refusal from a wrapped file
// system that cannot do one is reported as the refusal it is.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

var (
	_ types.ChmodFS     = (*telemetryFS)(nil)
	_ types.ChownFS     = (*telemetryFS)(nil)
	_ types.LchownFS    = (*telemetryFS)(nil)
	_ types.SymlinkFS   = (*telemetryFS)(nil)
	_ types.LinkFS      = (*telemetryFS)(nil)
	_ types.MkdirFS     = (*telemetryFS)(nil)
	_ types.CopyFileFS  = (*telemetryFS)(nil)
	_ types.WriteFileFS = (*telemetryFS)(nil)
)

// Chmod is [types.ChmodFS].
func (fsys *telemetryFS) Chmod(name string, mode fs.FileMode) error {
	span, start := fsys.begin(opChmod)
	err := polyfills.Chmod(fsys.inner, name, mode)
	fsys.end(opChmod, name, span, start, err)
	return err
}

// Chown is [types.ChownFS].
func (fsys *telemetryFS) Chown(name string, uid, gid int) error {
	span, start := fsys.begin(opChown)
	err := polyfills.Chown(fsys.inner, name, uid, gid)
	fsys.end(opChown, name, span, start, err)
	return err
}

// Lchown is [types.LchownFS].
func (fsys *telemetryFS) Lchown(name string, uid, gid int) error {
	span, start := fsys.begin(opLchown)
	err := polyfills.Lchown(fsys.inner, name, uid, gid)
	fsys.end(opLchown, name, span, start, err)
	return err
}

// Symlink is [types.SymlinkFS]. The span names the link it creates.
func (fsys *telemetryFS) Symlink(oldname, newname string) error {
	span, start := fsys.begin(opSymlink)
	err := polyfills.Symlink(fsys.inner, oldname, newname)
	fsys.end(opSymlink, newname, span, start, err)
	return err
}

// Link is [types.LinkFS]. The span names both paths, as Rename's does.
func (fsys *telemetryFS) Link(oldname, newname string) error {
	span, start := fsys.begin(opLink)
	err := polyfills.Link(fsys.inner, oldname, newname)
	fsys.endRename(opLink, oldname, newname, span, start, err)
	return err
}

// Mkdir is [types.MkdirFS].
func (fsys *telemetryFS) Mkdir(name string, perm fs.FileMode) error {
	span, start := fsys.begin(opMkdir)
	err := polyfills.Mkdir(fsys.inner, name, perm)
	fsys.end(opMkdir, name, span, start, err)
	return err
}

// CopyFile is [types.CopyFileFS]. The span names both paths, as Rename's does.
func (fsys *telemetryFS) CopyFile(srcPath, dstPath string) error {
	span, start := fsys.begin(opCopyFile)
	err := polyfills.CopyFile(fsys.inner, srcPath, dstPath)
	fsys.endRename(opCopyFile, srcPath, dstPath, span, start, err)
	return err
}

// WriteFile is [types.WriteFileFS].
func (fsys *telemetryFS) WriteFile(name string, data []byte, perm fs.FileMode) error {
	span, start := fsys.begin(opWriteFile)
	err := polyfills.WriteFile(fsys.inner, name, data, perm)
	fsys.end(opWriteFile, name, span, start, err)
	return err
}
