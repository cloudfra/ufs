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
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/pathutil"
)

func (fsys *nullFS) Stat(name string) (fs.FileInfo, error) {
	if err := pathutil.Validate(types.OpStat, name); err != nil {
		return nil, err
	}
	return nullDirStat, nil
}

func (fsys *nullFS) Lstat(name string) (fs.FileInfo, error) {
	if err := pathutil.Validate(types.OpLstat, name); err != nil {
		return nil, err
	}
	isDir := pathutil.IsDirName(name)
	mode := fs.ModePerm
	size := int64(0)
	if isDir {
		mode = fs.ModeDir | fs.ModePerm
		size = osutil.EmptyDirSize
	}
	return types.NewFileInfo(name, size, mode, nullModTime), nil
}
