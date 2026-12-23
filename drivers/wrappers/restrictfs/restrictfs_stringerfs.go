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

// String is the [types.StringerFS] half of [types.ReadFS].

import (
	"fmt"
	"strconv"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/fsutil"
)

// String says that a policy is in place and how large it is, not what is in it.
func (fsys *restrictFS) String() string {
	configured := fsys.policy
	if exempted, ok := configured.(*mountPolicy); ok {
		configured = exempted.Policy
	}
	policy := map[string]any{"type": fmt.Sprintf("%T", configured)}
	if shipped, ok := configured.(*SensitiveFilePolicy); ok {
		policy["patterns"] = strconv.Itoa(len(shipped.patterns))
		policy["markers"] = strconv.Itoa(len(shipped.markers))
	}

	return types.Description(map[string]any{
		"restrictFS": map[string]any{
			"files":  strconv.Itoa(len(fsys.files)),
			"inner":  types.Nested(fsutil.String(fsys.inner)),
			"policy": policy,
		},
	})
}
