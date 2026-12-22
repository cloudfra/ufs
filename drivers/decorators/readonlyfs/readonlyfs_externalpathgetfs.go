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

package readonlyfs

// ExternalPath is [types.ExternalPathGetFS], which [types.WriteFS] does not ask
// for: a caller asks for it with a type assertion. It is not refused with the
// write operations: where a name sits is not a property of the node, and the
// same address is already reported by URI. What it says is where the name is,
// never that the caller may write there, and it says what
// [polyfills.ExternalPath] reports for the file system below.

import (
	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
)

var _ types.ExternalPathGetFS = (*readOnlyFS)(nil)

func (fsys *readOnlyFS) ExternalPath(name string) (string, error) {
	if err := pathutil.Validate(types.OpExternalPath, name); err != nil {
		return "", err
	}
	return polyfills.ExternalPath(fsys.ReadFS, name)
}
