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

// batchGroup is the part of a batch that one file system holds, with its
// names already rewritten to that file system. name and subName spell the
// group's first file both ways, which is enough for [rewritePathError] to put
// the caller's path back into an error that the file system reports for one of
// its own.
type batchGroup struct {
	name    string
	subName string
	files   []types.BatchFile
}

// BatchCreate is [types.BatchCreateFS]. Every name is checked before any of
// the batch is written. Each file system that holds part of the batch is
// asked once for the whole part, in the order of the first name it holds, so
// a name later in the batch that belongs to an already-written file system
// lands before a name earlier in the batch that belongs to a later one. What
// an earlier file system wrote stays written when a later one refuses: no
// all-or-none promise is possible across mounts, and a failure leaves the
// same state the [BatchCreate] fallback would.
//
// A part is written through the owner nest's own base file system rather
// than through the nest: polyfills.BatchCreate hands a batch to any
// [types.BatchCreateFS] it is given, so a nest passed here would answer with
// its own BatchCreate and split the same names a second time.
//
// Each file of a part carries the mode [BatchCreate] would have asked for on
// the way down: the file's permission bits, or 0o600 when it names no mode.
// A file system that writes the part itself is then asked for the same mode
// as one that only has [types.CreateFileFS] or [types.OpenFileFS] and takes
// the file-at-a-time path, rather than left to choose a mode of its own.
func (fsys *nestFS) BatchCreate(files []types.BatchFile) error {
	if err := types.ValidateBatchFiles(types.OpBatchCreate, files); err != nil {
		return err
	}
	parts := make(map[*nestFS]*batchGroup, len(files))
	// Map iteration is not an order, and the order the parts are written in
	// is observable through what a failed batch leaves behind, so order
	// records the owners in the order their first names appear.
	var order []*nestFS
	for _, file := range files {
		owner, subName, err := fsys.getFSAndSubpath(file.Name)
		if err != nil {
			return err
		}
		part, ok := parts[owner]
		if !ok {
			part = &batchGroup{name: file.Name, subName: subName}
			parts[owner] = part
			order = append(order, owner)
		}
		part.files = append(part.files, types.BatchFile{
			Name: subName,
			Data: file.Data,
			Perm: polyfills.RequestedPerm(file),
		})
	}
	for _, owner := range order {
		if err := owner.writeBatch(parts[owner]); err != nil {
			return err
		}
	}
	return nil
}

// writeBatch hands one file system its whole part of a batch, under the read
// lock that holds the mount in place and the defer that releases the lock
// however the call ends.
func (fsys *nestFS) writeBatch(part *batchGroup) error {
	fsys.mu.RLock()
	defer fsys.mu.RUnlock()
	if fsys.closed.Load() {
		return ufserrors.NewPathError(types.OpBatchCreate, part.name, fs.ErrClosed)
	}
	err := polyfills.BatchCreate(fsys.fsys, part.files)
	if err != nil {
		return rewritePathError(err, part.name, part.subName)
	}
	return nil
}
