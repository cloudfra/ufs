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

package readwrapfs

// ExternalPath is [types.ExternalPathGetFS], an optional interface held beside
// [types.ReadFS]. A readWrapFS covers what its name covers, so the place a name
// has outside the file system is the wrapped file system's to report, through
// [polyfills.ExternalPath]: one that reports none leaves this one with none
// either.

import (
	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
)

var _ types.ExternalPathGetFS = (*readWrapFS)(nil)

func (fsys *readWrapFS) ExternalPath(name string) (string, error) {
	if err := pathutil.Validate(types.OpExternalPath, name); err != nil {
		return "", err
	}
	return polyfills.ExternalPath(fsys.fsys, name)
}
