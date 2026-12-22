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

package keyguardfs

// The [fs.ReadFileFS] half of a guard.

import (
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
)

func (fsys *keyGuardFS) ReadFile(name string) ([]byte, error) {
	if err := pathutil.Validate(types.OpReadFile, name); err != nil {
		return nil, err
	}
	if fsys.protected(name) {
		return nil, fsys.denied(types.OpReadFile, name)
	}

	return fsys.inner.ReadFile(name)
}
