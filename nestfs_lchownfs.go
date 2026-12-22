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

// Lchown is [types.LchownFS], passed through to the file system holding the
// name.

import (
	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.LchownFS = (*nestFS)(nil)

// Lchown is [types.LchownFS].
func (fsys *nestFS) Lchown(name string, uid int, gid int) error {
	return fsys.onLeaf(types.OpLchown, name, func(leaf types.WriteFS, sub string) error {
		return polyfills.Lchown(leaf, sub, uid, gid)
	})
}
