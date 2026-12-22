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

// WriteFile is [types.WriteFileFS], which replaces a file without a handle and
// so without passing Create.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.WriteFileFS = (*restrictFS)(nil)

func (fsys *restrictFS) WriteFile(name string, data []byte, mode fs.FileMode) error {
	if _, err := fsys.admit(types.OpWriteFile, name); err != nil {
		return err
	}

	return polyfills.WriteFile(fsys.inner, name, data, mode)
}
