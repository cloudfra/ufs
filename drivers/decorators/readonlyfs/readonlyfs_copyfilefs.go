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

// CopyFile is [types.CopyFileFS], refused with fs.ErrPermission as Chtimes is:
// a wrapper that refuses writes does not pass a write through to what it wraps.

import (
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
)

var _ types.CopyFileFS = (*readOnlyFS)(nil)

// CopyFile is refused: the copy is a write to dstPath.
func (fsys *readOnlyFS) CopyFile(srcPath string, dstPath string) error {
	if err := pathutil.Validate(types.OpCopy, srcPath); err != nil {
		return err
	}
	return refuse(types.OpCopy, dstPath)
}
