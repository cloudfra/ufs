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

// Mkdir is [types.MkdirFS]: one directory, made in the file system holding the
// name.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.MkdirFS = (*nestFS)(nil)

// Mkdir is [types.MkdirFS]: one directory, in the file system holding name.
func (fsys *nestFS) Mkdir(name string, perm fs.FileMode) error {
	return fsys.onLeaf(types.OpMkdir, name, func(leaf types.WriteFS, sub string) error {
		return polyfills.Mkdir(leaf, sub, perm)
	})
}
