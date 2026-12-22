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

// Stat and Lstat are the [fs.StatFS] half of [types.ReadFS]. An archive holds no symbolic links, so Lstat is Stat with another op in its error. A closed file system reports [fs.ErrClosed].

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

func (fsys *archiveFS) Stat(name string) (fs.FileInfo, error) {
	if err := pathutil.Validate(types.OpStat, name); err != nil {
		return nil, err
	}
	if fsys.closed.Load() {
		return nil, ufserrors.NewPathError(types.OpStat, name, fs.ErrClosed)
	}
	info, err := fsys.fsys.Stat(name)
	if err != nil {
		return nil, err
	}
	return info, nil
}

func (fsys *archiveFS) Lstat(name string) (fs.FileInfo, error) {
	// Archives contain no symlinks, so Lstat == Stat. The error is relabeled
	// so it reports the caller's op, as other Lstat delegations do.
	val, err := fsys.Stat(name)
	return ufserrors.ChangePathErrorOp(val, err, types.OpLstat)
}
