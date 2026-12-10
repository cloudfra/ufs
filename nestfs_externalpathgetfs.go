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

// ExternalPath is [types.ExternalPathGetFS]: the file system that holds the
// name says where its files are, and that answer is used as it stands because
// it names a place outside this file system, not one below a mount point.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.ExternalPathGetFS = (*nestFS)(nil)

func (fsys *nestFS) ExternalPath(name string) string {
	if !fs.ValidPath(name) || fsys.closed.Load() {
		return ""
	}
	leaf, subName, err := fsys.getFSAndSubpath(name)
	if err != nil {
		return ""
	}
	if leaf == fsys {
		// The closed check and the lookup in the wrapped file system are one
		// critical section with respect to this nest's Close, as in
		// [nestFS.GetAbsPath].
		fsys.mu.RLock()
		if fsys.closed.Load() {
			fsys.mu.RUnlock()
			return ""
		}
		external := polyfills.ExternalPath(fsys.fsys, name)
		fsys.mu.RUnlock()
		return external
	}
	// A mount is another device: only the file system holding the name can say
	// where the name is, and what it says is already below its own root, so
	// none of the mount point belongs in front of the answer. Asking the nest
	// below is a call that can come back to this nest, so it is made while
	// fsys.mu is not held.
	return leaf.ExternalPath(subName)
}
