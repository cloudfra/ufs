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

// Symlink is [types.SymlinkFS], which [types.WriteFS] does not ask for: a caller asks for it with a type assertion.

import (
	"github.com/cloudfra/ufs/drivers/types"
)

// Symlink keeps oldname as it is written, so it may lead out of the root. Such a
// link can be made and read, and following it through the root is refused.
func (fsys *localFS) Symlink(oldname string, newname string) error {
	if err := validLocalPath(types.OpSymlink, newname); err != nil {
		return err
	}
	return fsys.osFS.Symlink(oldname, newname)
}
