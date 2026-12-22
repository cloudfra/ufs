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

package wholefs

// The halves of the wrapper that write a whole file: [types.CreateFileFS],
// [types.CreateStagedFS], [types.OpenFileFS] and [types.WriteFileFS].

import (
	"errors"
	"io/fs"
	"os"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/fsutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

func (fsys *wholeFS) Create(name string) (types.File, error) {
	return fsys.stage(types.OpCreate, name, 0o666, true)
}

// CreateStaged stages a file on any inner file system, also one that is not a
// [types.CreateStagedFS] itself.
func (fsys *wholeFS) CreateStaged(name string, perm fs.FileMode) (types.StagedFile, error) {
	return fsys.stage(types.OpCreateStaged, name, perm, true)
}

// OpenFile stages the file when flag asks for its content to be written anew.
// Everything else is for the inner file system.
func (fsys *wholeFS) OpenFile(name string, flag int, perm fs.FileMode) (types.File, error) {
	reads, writes := polyfills.OpenFileAccess(flag)
	if !writes {
		return polyfills.OpenFile(fsys.WriteFS, name, flag, perm)
	}
	_, err := fsys.Lstat(name)
	missing := errors.Is(err, fs.ErrNotExist)
	switch {
	case missing && flag&os.O_CREATE == 0, !missing && flag&os.O_TRUNC == 0:
		return polyfills.OpenFile(fsys.WriteFS, name, flag, perm)
	case !missing && flag&(os.O_CREATE|os.O_EXCL) == os.O_CREATE|os.O_EXCL:
		return nil, ufserrors.NewPathError(types.OpOpen, name, fs.ErrExist)
	}
	return fsys.stage(types.OpOpen, name, perm, reads)
}

func (fsys *wholeFS) WriteFile(name string, data []byte, perm fs.FileMode) error {
	f, err := fsys.stage(types.OpWriteFile, name, perm, false)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return fsutil.FinishWrite(f, err)
}
