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

package readonlyfs

// Rename is the [types.RenameFS] half of [types.FS], refused because
// this file system is read-only.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

func (fsys *readOnlyFS) Rename(oldPath, newPath string) error {
	if err := pathutil.ValidateRename(types.OpRename, oldPath, newPath); err != nil {
		return err
	}
	return ufserrors.NewLinkError(types.OpRename, oldPath, newPath, fs.ErrPermission)
}
