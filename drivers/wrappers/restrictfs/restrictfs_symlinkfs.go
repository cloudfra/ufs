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

// Symlink is [types.SymlinkFS].

import (
	"path"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ types.SymlinkFS = (*restrictFS)(nil)

// Symlink refuses a link that would lead to a restricted entry, or to where the
// wrapper could not follow it.
func (fsys *restrictFS) Symlink(oldname string, newname string) error {
	if err := pathutil.ValidateFileName(types.OpSymlink, newname); err != nil {
		return err
	}
	at, err := fsys.admit(types.OpSymlink, newname)
	if err != nil {
		return err
	}
	target, ok := relativeTarget(oldname)
	if !ok {
		return ufserrors.NewPathError(types.OpSymlink, newname, ErrProtected)
	}
	w := walk{fsys: fsys}
	if _, restricted, err := w.from(path.Dir(at.resolved), target); err != nil {
		return opError(types.OpSymlink, newname, err)
	} else if restricted {
		return ufserrors.NewPathError(types.OpSymlink, newname, ErrProtected)
	}

	return polyfills.Symlink(fsys.inner, oldname, newname)
}
