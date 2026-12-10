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

// ClosestParent is [types.ClosestParentFS]: the walk above name is done by the
// file system that holds name, and its answer is put back into this nest's
// path space.

import (
	"errors"
	"io/fs"
	"path"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ types.ClosestParentFS = (*nestFS)(nil)

// ClosestParent is [types.ClosestParentFS]. The levels of name that a mount
// covers are answered by that mount in one walk of its own, so a native
// implementation below a mount is still worth one call. The levels this nest
// holds are answered by the file system underneath it, where a directory that
// has a mount below it is there even when that file system has nothing for it.
func (fsys *nestFS) ClosestParent(name string) (string, bool, error) {
	if err := pathutil.ValidateFileName(types.OpClosestParent, name); err != nil {
		return "", false, err
	}
	if fsys.closed.Load() {
		return "", false, ufserrors.NewPathError(types.OpClosestParent, name, fs.ErrClosed)
	}
	leaf, subName, err := fsys.getFSAndSubpath(name)
	if err != nil {
		return "", false, err
	}
	if leaf == fsys {
		return fsys.closestParentInBase(name)
	}
	mountPath := mountPrefix(name, subName)
	if pathutil.IsCwd(subName) {
		// name is a mount point, so whether it is a node here at all is the
		// mounted file system's answer about its own root.
		info, statErr := leaf.Stat(pathutil.CwdPath)
		if statErr == nil {
			return mountPath, info.IsDir(), nil
		}
		if !errors.Is(statErr, fs.ErrNotExist) {
			return "", false, rewritePathError(statErr, name, pathutil.CwdPath)
		}
		return fsys.closestParentInBase(path.Dir(mountPath))
	}
	parent, isDir, err := leaf.ClosestParent(subName)
	switch {
	case err == nil:
		if pathutil.IsCwd(parent) {
			// The mount answered with its own root, which sits at mountPath
			// here, and it is a directory because a mount is there.
			return mountPath, true, nil
		}
		return path.Join(mountPath, parent), isDir, nil
	case errors.Is(err, fs.ErrNotExist):
		// The mounted file system has nothing even at its own root, so
		// mountPath is not a node of this file system: the answer is above the
		// mount point, where this nest holds the levels.
		return fsys.closestParentInBase(path.Dir(mountPath))
	default:
		return "", false, rewritePathError(err, name, subName)
	}
}

// closestParentInBase answers the closest node at or above name for the levels
// that sit in this nest's own file system, which is where they sit when no
// mount of this nest covers name.
func (fsys *nestFS) closestParentInBase(name string) (string, bool, error) {
	if pathutil.IsCwd(name) {
		info, err := fsys.statBase(name)
		if err != nil {
			return "", false, err
		}
		return name, info.IsDir(), nil
	}
	// The closed check and the walk up through the file system below are one
	// critical section with respect to this nest's Close.
	fsys.mu.RLock()
	if fsys.closed.Load() {
		fsys.mu.RUnlock()
		return "", false, ufserrors.NewPathError(types.OpClosestParent, name, fs.ErrClosed)
	}
	parent, isDir, err := polyfills.ClosestParent(fsys.fsys, name)
	fsys.mu.RUnlock()
	if err != nil {
		return "", false, err
	}
	// The walk stopped at parent, so the levels of name below it are missing
	// from the file system underneath. Each of them is a directory here when a
	// mount lives below it, and the closest such level is the answer. No mount
	// covers name, so none of these levels is itself a mount point.
	for dir := name; dir != parent && !pathutil.IsCwd(dir); dir = path.Dir(dir) {
		if fsys.isMountParent(dir) {
			return dir, true, nil
		}
	}
	return parent, isDir, nil
}
