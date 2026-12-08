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

// Chmod is [types.ChmodFS], passed through to the file system holding the name.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.ChmodFS = (*nestFS)(nil)

// Chmod is [types.ChmodFS].
func (fsys *nestFS) Chmod(name string, mode fs.FileMode) error {
	return fsys.onLeaf(types.OpChmod, name, func(leaf types.WriteFS, sub string) error {
		return polyfills.Chmod(leaf, sub, mode)
	})
}
