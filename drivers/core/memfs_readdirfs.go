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

// ReadDir is the [fs.ReadDirFS] half of [types.ReadFS].

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

func (fsys *memFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if fsys.isClosed() {
		return nil, ufserrors.NewPathError(types.OpReadDir, name, fs.ErrClosed)
	}
	if name == pathutil.CwdPath {
		return fsys.listDir(pathutil.CwdPath)
	}
	if err := pathutil.Validate(types.OpReadDir, name); err != nil {
		return nil, err
	}
	fsys.mu.RLock()
	node, ok := fsys.nodes[name]
	fsys.mu.RUnlock()
	if !ok {
		return nil, ufserrors.NewPathError(types.OpReadDir, name, fs.ErrNotExist)
	}
	if !node.isDir {
		return nil, ufserrors.NewPathError(types.OpReadDir, name, fs.ErrInvalid)
	}
	return fsys.listDir(name)
}
