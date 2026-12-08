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

// Symlink is [types.SymlinkFS], passed through to the file system holding the
// link.

import (
	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.SymlinkFS = (*nestFS)(nil)

// Symlink is [types.SymlinkFS]. newname is resolved through the mounts like
// any name; oldname is the link's content, stored as given, so a relative
// target is read relative to the link inside the file system holding it.
func (fsys *nestFS) Symlink(oldname string, newname string) error {
	return fsys.onLeaf(types.OpSymlink, newname, func(leaf types.WriteFS, sub string) error {
		return polyfills.Symlink(leaf, oldname, sub)
	})
}
