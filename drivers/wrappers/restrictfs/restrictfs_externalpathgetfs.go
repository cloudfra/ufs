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

// ExternalPath is [types.ExternalPathGetFS].

import (
	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.ExternalPathGetFS = (*restrictFS)(nil)

// ExternalPath refuses a restricted name, because the path it returns is for
// opening the file without this wrapper. That holds for the path of a folder
// too, whose content the policy no longer covers there.
func (fsys *restrictFS) ExternalPath(name string) (string, error) {
	if _, err := fsys.admit(types.OpExternalPath, name); err != nil {
		return "", err
	}

	return polyfills.ExternalPath(fsys.inner, name)
}
