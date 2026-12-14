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

// BatchCreate is [types.BatchCreateFS]: a batch is split between the file
// systems its names resolve to, and each part is written where it lives.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ types.BatchCreateFS = (*nestFS)(nil)

// batchGroup is the part of a batch that one mounted file system holds. name
// and subName spell the group's first file both ways, which is enough for
// [rewritePathError] to put the caller's path back into an error that the
// file system reports for one of its own.
type batchGroup struct {
	owner   *nestFS
	name    string
	subName string
	files   []types.BatchFile
}

// BatchCreate is [types.BatchCreateFS]. Every name is checked before any of
// the batch is written; the files then go to the file system each name
// resolves to, in the order the names appear: consecutive names one file
// system holds are written with a single call to it instead of one per file.
// What an earlier file system wrote stays written when a later one refuses:
// no all-or-none promise is possible across mounts, and a failure leaves the
// same state the [BatchCreate] fallback would.
//
// A part is written through the owner nest's own base file system rather
// than through the nest: polyfills.BatchCreate hands a batch to any
// [types.BatchCreateFS] it is given, so a nest passed here would answer with
// its own BatchCreate and split the same names a second time.
func (fsys *nestFS) BatchCreate(files []types.BatchFile) error {
	if err := types.ValidateBatchFiles(types.OpBatchCreate, files); err != nil {
		return err
	}
	var groups []*batchGroup
	for _, file := range files {
		owner, subName, err := fsys.getFSAndSubpath(file.Name)
		if err != nil {
			return err
		}
		var group *batchGroup
		if len(groups) > 0 {
			if last := groups[len(groups)-1]; last.owner == owner {
				group = last
			}
		}
		if group == nil {
			group = &batchGroup{owner: owner, name: file.Name, subName: subName}
			groups = append(groups, group)
		}
		group.files = append(group.files, types.BatchFile{
			Name: subName,
			Data: file.Data,
			Perm: file.Perm,
		})
	}
	for _, group := range groups {
		owner := group.owner
		owner.mu.RLock()
		if owner.closed.Load() {
			owner.mu.RUnlock()
			return ufserrors.NewPathError(types.OpBatchCreate, group.name, fs.ErrClosed)
		}
		err := polyfills.BatchCreate(owner.fsys, group.files)
		owner.mu.RUnlock()
		if err != nil {
			return rewritePathError(err, group.name, group.subName)
		}
	}
	return nil
}
