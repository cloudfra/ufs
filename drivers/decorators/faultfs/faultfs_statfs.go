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

// Stat and Lstat are the [fs.StatFS] half of [types.ReadFS], each faulted
// and then delegated to the wrapped file system.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
)

func (fsys *faultFS) Stat(name string) (fs.FileInfo, error) {
	if err := fsys.maybeInjectFault(types.OpStat, name); err != nil {
		return nil, err
	}
	return fsys.inner.Stat(name)
}

func (fsys *faultFS) Lstat(name string) (fs.FileInfo, error) {
	if err := fsys.maybeInjectFault(types.OpLstat, name); err != nil {
		return nil, err
	}
	return fsys.inner.Lstat(name)
}
