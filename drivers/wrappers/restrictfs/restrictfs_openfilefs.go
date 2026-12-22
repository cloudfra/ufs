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

// OpenFile is the [types.OpenFileFS] half of [types.FS], refused whatever the
// flags ask for.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
)

func (fsys *restrictFS) OpenFile(name string, flag int, perm fs.FileMode) (types.File, error) {
	at, err := fsys.admit(types.OpOpen, name)
	if err != nil {
		return nil, err
	}
	file, err := fsys.inner.OpenFile(name, flag, perm)
	if err != nil {
		return nil, err
	}

	return fsys.guardHandle(at, file)
}
