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

// RemoveAll is the [types.RemoveAllFS] half of [types.WriteFS].

import (
	"errors"
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
)

func (fsys *localFS) RemoveAll(name string) error {
	if err := validLocalPath(types.OpRemoveAll, name); err != nil {
		return err
	}
	if fsys.opts.trash {
		// A recursive delete of a name that is not there takes nothing with it,
		// whether or not the trash can is in use.
		if err := fsys.trashRemove(types.OpRemoveAll, name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return fsys.osFS.RemoveAll(name)
}
