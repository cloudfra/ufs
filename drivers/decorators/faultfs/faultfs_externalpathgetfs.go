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

package faultfs

// ExternalPath is [types.ExternalPathGetFS], which [types.WriteFS] does not ask
// for: a caller asks for it with a type assertion. Where a name sits outside the
// file system is a fact about the store below, so the call is faulted and then
// handed to [polyfills.ExternalPath] over the wrapped file system, which reports
// what that file system reports and refuses one that keeps nothing on the host.

import (
	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.ExternalPathGetFS = (*faultFS)(nil)

func (fsys *faultFS) ExternalPath(name string) (string, error) {
	if err := fsys.maybeInjectFault(types.OpExternalPath, name); err != nil {
		return "", err
	}
	return polyfills.ExternalPath(fsys.inner, name)
}
