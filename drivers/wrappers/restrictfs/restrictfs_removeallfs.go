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

// RemoveAll is the [types.RemoveAllFS] half of [types.WriteFS].

import (
	"github.com/cloudfra/ufs/drivers/types"
)

// RemoveAll also refuses a folder that holds a restricted entry at any depth,
// and then removes nothing.
func (fsys *restrictFS) RemoveAll(name string) error {
	if err := fsys.admitTree(types.OpRemoveAll, name); err != nil {
		return err
	}

	return fsys.inner.RemoveAll(name)
}
