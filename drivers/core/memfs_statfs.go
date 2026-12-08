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

// Stat and Lstat are the [fs.StatFS] half of [types.ReadFS]. A stored node is never a symbolic link, so Lstat reads the node Stat reads.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

func (fsys *memFS) Stat(name string) (fs.FileInfo, error) {
	if fsys.isClosed() {
		return nil, ufserrors.NewPathError(types.OpStat, name, fs.ErrClosed)
	}
	if name == pathutil.CwdPath {
		fsys.mu.RLock()
		node := fsys.nodes[pathutil.CwdPath]
		fsys.mu.RUnlock()
		return node.info(), nil
	}
	if err := pathutil.Validate(types.OpStat, name); err != nil {
		return nil, err
	}
	fsys.mu.RLock()
	defer fsys.mu.RUnlock()
	node, ok := fsys.nodes[name]
	if !ok {
		return nil, ufserrors.NewPathError(types.OpStat, name, fs.ErrNotExist)
	}
	return node.info(), nil
}

func (fsys *memFS) Lstat(name string) (fs.FileInfo, error) {
	if fsys.isClosed() {
		return nil, ufserrors.NewPathError(types.OpLstat, name, fs.ErrClosed)
	}
	if name == pathutil.CwdPath {
		fsys.mu.RLock()
		node := fsys.nodes[pathutil.CwdPath]
		fsys.mu.RUnlock()
		return node.info(), nil
	}
	if err := pathutil.Validate(types.OpLstat, name); err != nil {
		return nil, err
	}
	fsys.mu.RLock()
	defer fsys.mu.RUnlock()
	node, ok := fsys.nodes[name]
	if !ok {
		return nil, ufserrors.NewPathError(types.OpLstat, name, fs.ErrNotExist)
	}
	return node.info(), nil
}
