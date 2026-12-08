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

// CopyFile is [types.CopyFileFS]: the native copy within one mounted file
// system, a streamed one across two.

import (
	"errors"
	"io"
	"io/fs"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ types.CopyFileFS = (*nestFS)(nil)

// CopyFile is [types.CopyFileFS]. Within one mounted file system it is that
// file system's copy, so a native one (a server-side copy, a reflink) keeps
// its efficiency. Across two the content is streamed from one to the other
// through this nest, after checking that dstPath is not already there.
func (fsys *nestFS) CopyFile(srcPath string, dstPath string) error {
	for _, name := range []string{srcPath, dstPath} {
		if err := fsys.validPath(types.OpCopy, name); err != nil {
			return err
		}
		if pathutil.IsCwd(name) {
			return ufserrors.NewPathError(types.OpCopy, name, fs.ErrPermission)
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
		return fsys.onLeaf(types.OpCopy, srcPath, func(leaf types.WriteFS, _ string) error {
			return polyfills.CopyFile(leaf, srcSub, dstSub)
		})
	}
	if _, err := fsys.Lstat(dstPath); err == nil {
		return ufserrors.NewPathError(types.OpCopy, dstPath, fs.ErrExist)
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
		return ufserrors.Join(ufserrors.NewPathError(types.OpCopy, dstPath, err), out.Close())
	}
	return out.Close()
}
