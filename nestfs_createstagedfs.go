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

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ types.CreateStagedFS = (*nestFS)(nil)

// CreateStaged stages a file on the file system holding name. One that cannot
// replace a file in one step is reported as [errors.ErrUnsupported].
func (fsys *nestFS) CreateStaged(name string, perm fs.FileMode) (types.StagedFile, error) {
	if err := fsys.validPath(types.OpCreateStaged, name); err != nil {
		return nil, err
	}
	mountFS, subName, err := fsys.getFSAndSubpath(name)
	if err != nil {
		return nil, err
	}
	cFS, ok := mountFS.fsys.(types.CreateStagedFS)
	if !ok {
		return nil, ufserrors.NewUnimplemented(mountFS.fsys, types.OpCreateStaged)
	}
	// The closed check and the create on the file system holding name are one
	// critical section with respect to that nest's Close.
	mountFS.mu.RLock()
	defer mountFS.mu.RUnlock()
	if mountFS.closed.Load() {
		return nil, ufserrors.NewPathError(types.OpCreateStaged, name, fs.ErrClosed)
	}
	f, err := cFS.CreateStaged(subName, perm)
	if err != nil {
		return nil, rewritePathError(err, name, subName)
	}
	return f, nil
}
