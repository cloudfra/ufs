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

package core

// Stat and Lstat are the [fs.StatFS] half of [types.ReadFS].

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
)

func (fsys *localFS) Stat(name string) (fs.FileInfo, error) {
	if err := validLocalPath(types.OpStat, name); err != nil {
		return nil, err
	}
	fi, err := fsys.osFS.Stat(name)
	if err != nil {
		return nil, err
	}
	return localFSNormalizeDirInfo(fi), nil
}

func (fsys *localFS) Lstat(name string) (fs.FileInfo, error) {
	if err := validLocalPath(types.OpLstat, name); err != nil {
		return nil, err
	}
	fi, err := fsys.osFS.Lstat(name)
	if err != nil {
		return nil, err
	}
	return localFSNormalizeDirInfo(fi), nil
}
