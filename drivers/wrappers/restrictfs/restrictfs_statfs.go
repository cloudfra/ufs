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

// Stat and Lstat are the [fs.StatFS] half of [types.ReadFS]. A restricted entry
// is described rather than refused, with zero values.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
)

func (fsys *restrictFS) Stat(name string) (fs.FileInfo, error) {
	return fsys.describe(types.OpStat, name, fsys.inner.Stat)
}

func (fsys *restrictFS) Lstat(name string) (fs.FileInfo, error) {
	return fsys.describe(types.OpLstat, name, fsys.inner.Lstat)
}

// describe answers for name with stat, one of the inner file system's two, and
// with zero values for a restricted entry.
func (fsys *restrictFS) describe(op types.OpType, name string, stat func(string) (fs.FileInfo, error)) (fs.FileInfo, error) {
	if err := pathutil.Validate(op, name); err != nil {
		return nil, err
	}
	at, err := fsys.resolve(op, name)
	if err != nil {
		return nil, err
	}
	info, err := stat(name)
	if err != nil {
		return nil, err
	}
	if at.restricted {
		return zeroValues(info), nil
	}

	return info, nil
}
