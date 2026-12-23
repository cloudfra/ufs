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

// ReadFile is the [fs.ReadFileFS] half of [types.ReadFS].

import (
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

func (fsys *restrictFS) ReadFile(name string) ([]byte, error) {
	if _, err := fsys.admit(types.OpReadFile, name); err != nil {
		return nil, err
	}

	content, err := fsys.inner.ReadFile(name)
	if err != nil {
		return nil, err
	}
	if fsys.scan != nil && len(content) <= fsys.scan.limit && fsys.scan.policy.Sensitive(content) {
		return nil, ufserrors.NewPathError(types.OpReadFile, name, ErrProtected)
	}

	return content, nil
}
