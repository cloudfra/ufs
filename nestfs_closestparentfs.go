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

// ClosestParent is [types.ClosestParentFS], which a caller asks for beyond
// [fs.StatFS]: the answer has to account for the directories the nest puts in
// the tree itself, the mount points and the mount parents, which no file system
// below the nest holds an entry for.

import (
	"io/fs"
	"path"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// ClosestParent returns the closest node that exists at or above name in this
// file system, name itself included, and reports whether that node is a
// directory. A level that is missing is not an error: the search moves up, and
// the root always answers. A node that exists without being a directory is
// reported as itself, so a name below a file answers that file with a false
// isDir, and only a file system that cannot look a level up answers with an
// error, as [types.ClosestParentFS] documents.
//
// The call cannot be handed to the file system below the nest as a whole: a
// mount parent is a directory here even when that file system has no entry for
// it, so its answer alone can name a shallower node than this file system has.
func (fsys *nestFS) ClosestParent(name string) (string, bool, error) {
	if err := pathutil.ValidateFileName(types.OpClosestParent, name); err != nil {
		return "", false, err
	}
	return fsys.closestParent(name)
}

// closestParent answers for name, which the caller has already checked names a
// place below the root.
func (fsys *nestFS) closestParent(name string) (string, bool, error) {
	// Resolving name is what makes an archive's content directory answer the
	// same way here as it does for [nestFS.Stat]: the archive is mounted, and
	// the search goes on inside it.
	mountFS, subName, err := fsys.getFSAndSubpath(name)
	if err != nil {
		return "", false, err
	}
	if mountFS != fsys {
		mountPoint := mountPrefix(name, subName)
		if pathutil.IsCwd(subName) {
			// name is the mount point, a directory of the file system holding
			// the mount whatever that file system's own root is.
			return mountPoint, true, nil
		}
		parent, isDir, err := mountFS.closestParent(subName)
		if err != nil {
			return "", false, rewritePathError(err, name, subName)
		}
		if !pathutil.IsCwd(parent) {
			return path.Join(mountPoint, parent), isDir, nil
		}
		// Nothing inside the mount reaches above its root, and the mount point
		// is the deepest node above that root, so no lookup of the levels
		// holding the mount can find a deeper answer.
		return mountPoint, true, nil
	}
	return fsys.closestHere(name)
}

// closestHere returns the deepest node that exists at name or above it, which
// the base file system and the mounts answer together. The root settles as the
// last answer.
func (fsys *nestFS) closestHere(name string) (string, bool, error) {
	baseName, baseIsDir, err := fsys.closestInBase(name)
	if err != nil {
		return "", false, err
	}
	// Every level below baseName is missing from the base, so the only deeper
	// node that can exist here is one the nest puts in the tree itself, and the
	// deepest of those along name wins over the base's answer.
	for dir := name; dir != baseName && !pathutil.IsCwd(dir); dir = path.Dir(dir) {
		if fsys.isMountPoint(dir) || fsys.isMountParent(dir) {
			return dir, true, nil
		}
	}
	return baseName, baseIsDir, nil
}

// closestInBase asks this nest's own base file system for the closest node at
// or above name, holding the lifetime read lock across the closed check and the
// call the way [nestFS.statBase] does for one lookup. The base is asked through
// [polyfills.ClosestParent], so a base that answers the call itself is asked
// once instead of level by level.
func (fsys *nestFS) closestInBase(name string) (string, bool, error) {
	if fsys.closed.Load() {
		return "", false, ufserrors.NewPathError(types.OpClosestParent, name, fs.ErrClosed)
	}
	fsys.mu.RLock()
	if fsys.closed.Load() {
		fsys.mu.RUnlock()
		return "", false, ufserrors.NewPathError(types.OpClosestParent, name, fs.ErrClosed)
	}
	parent, isDir, err := polyfills.ClosestParent(fsys.fsys, name)
	fsys.mu.RUnlock()
	return parent, isDir, err
}
