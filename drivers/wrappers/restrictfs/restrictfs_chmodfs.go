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

package restrictfs

// Chmod is [types.ChmodFS], refused because it changes who the storage below
// lets read a file.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.ChmodFS = (*restrictFS)(nil)

func (fsys *restrictFS) Chmod(name string, mode fs.FileMode) error {
	if _, err := fsys.admit(types.OpChmod, name); err != nil {
		return err
	}

	return polyfills.Chmod(fsys.inner, name, mode)
}
