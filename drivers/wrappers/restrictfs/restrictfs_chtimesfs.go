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

// Chtimes is [types.ChtimesFS], refused because a restricted entry reports no
// time that could have been set.

import (
	"time"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.ChtimesFS = (*restrictFS)(nil)

func (fsys *restrictFS) Chtimes(name string, atime time.Time, mtime time.Time) error {
	if _, err := fsys.admit(types.OpChtimes, name); err != nil {
		return err
	}

	return polyfills.Chtimes(fsys.inner, name, atime, mtime)
}
