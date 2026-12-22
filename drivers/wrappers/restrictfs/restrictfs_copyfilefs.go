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

// CopyFile is [types.CopyFileFS], refused at either end as Rename is: a copy
// under a clean name would be readable.

import (
	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
)

var _ types.CopyFileFS = (*restrictFS)(nil)

func (fsys *restrictFS) CopyFile(srcPath, dstPath string) error {
	if err := pathutil.Validate(types.OpCopy, dstPath); err != nil {
		return err
	}
	for _, name := range []string{srcPath, dstPath} {
		if _, err := fsys.admit(types.OpCopy, name); err != nil {
			return err
		}
	}

	return polyfills.CopyFile(fsys.inner, srcPath, dstPath)
}
