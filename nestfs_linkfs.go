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

package ufs

// Link is [types.LinkFS], within one mounted file system.

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ types.LinkFS = (*nestFS)(nil)

// Link is [types.LinkFS]. Both names must be in one mounted file system, as
// hard links cannot span two: across mounts it reports an *os.LinkError
// wrapping [errors.ErrUnsupported], as link(2) reports EXDEV.
func (fsys *nestFS) Link(oldname string, newname string) error {
	if err := pathutil.ValidateNamePair(types.OpLink, oldname, newname); err != nil {
		return err
	}
	if fsys.closed.Load() {
		return ufserrors.NewLinkError(types.OpLink, oldname, newname, fs.ErrClosed)
	}
	src, srcSub, err := fsys.getFSAndSubpath(oldname)
	if err != nil {
		return ufserrors.NewLinkError(types.OpLink, oldname, newname, err)
	}
	dst, dstSub, err := fsys.getFSAndSubpath(newname)
	if err != nil {
		return ufserrors.NewLinkError(types.OpLink, oldname, newname, err)
	}
	if src != dst {
		return ufserrors.NewLinkError(types.OpLink, oldname, newname,
			fmt.Errorf("the names are in different mounted file systems: %w", errors.ErrUnsupported))
	}
	src.mu.RLock()
	if src.closed.Load() {
		src.mu.RUnlock()
		return ufserrors.NewLinkError(types.OpLink, oldname, newname, fs.ErrClosed)
	}
	err = polyfills.Link(src.fsys, srcSub, dstSub)
	src.mu.RUnlock()
	if err != nil {
		return ufserrors.NewLinkError(types.OpLink, oldname, newname, err)
	}
	return nil
}
