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

package core

// Chmod is [types.ChmodFS], which [types.WriteFS] does not ask for: a caller asks for it with a type assertion.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
)

func (fsys *localFS) Chmod(name string, mode fs.FileMode) error {
	if err := validLocalPath(types.OpChmod, name); err != nil {
		return err
	}
	return fsys.osFS.Chmod(name, mode)
}
