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

// WriteFile is [types.WriteFileFS], which [types.WriteFS] does not ask for: a caller asks for it with a type assertion.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
)

// WriteFile writes data to name whole. The root is refused as an invalid
// file name, as every other [types.WriteFileFS] here refuses it, rather than
// reaching the OS, which reports it as a directory.
func (fsys *localFS) WriteFile(name string, data []byte, mode fs.FileMode) error {
	if err := validLocalPath(types.OpWriteFile, name); err != nil {
		return err
	}
	if err := pathutil.ValidateFileName(types.OpWriteFile, name); err != nil {
		return err
	}
	return fsys.osFS.WriteFile(name, data, mode)
}
