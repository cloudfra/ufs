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

// Lchown is [types.LchownFS], with a fault injected first and the call then
// passed to the wrapped file system through drivers/polyfills, as Chtimes is.

import (
	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.LchownFS = (*faultFS)(nil)

// Lchown is [types.LchownFS].
func (fsys *faultFS) Lchown(name string, uid int, gid int) error {
	if err := fsys.maybeInjectFault(types.OpLchown, name); err != nil {
		return err
	}
	return polyfills.Lchown(fsys.inner, name, uid, gid)
}
