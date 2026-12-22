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

// ReadDir is the [fs.ReadDirFS] half of [types.ReadFS]. A listing keeps every
// name, those in a restricted folder included.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
)

func (fsys *restrictFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if err := pathutil.Validate(types.OpReadDir, name); err != nil {
		return nil, err
	}
	dir, err := fsys.resolve(types.OpReadDir, name)
	if err != nil {
		return nil, err
	}
	entries, err := fsys.inner.ReadDir(name)

	return fsys.guardEntries(dir, entries), err
}
