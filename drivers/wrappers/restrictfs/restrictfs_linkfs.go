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

// Link is [types.LinkFS], refused at either end as Rename is: a second name for
// a restricted file would be readable.

import (
	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ types.LinkFS = (*restrictFS)(nil)

func (fsys *restrictFS) Link(oldname string, newname string) error {
	if err := pathutil.ValidateNamePair(types.OpLink, oldname, newname); err != nil {
		return err
	}
	for _, name := range []string{oldname, newname} {
		if _, err := fsys.admit(types.OpLink, name); err != nil {
			return ufserrors.NewLinkError(types.OpLink, oldname, newname, err)
		}
	}

	return polyfills.Link(fsys.inner, oldname, newname)
}
