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
	"errors"
	"io/fs"
	"path"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// BatchCreate writes files to fsys as described by [BatchCreateFS]. It calls
// fsys.BatchCreate when fsys implements [BatchCreateFS]. Otherwise it checks
// every name first and then writes each file with MkdirAll and Create, and
// sets the mode afterwards with Chmod when fsys implements [types.ChmodFS]: a
// file that names no Perm asks for 0o600, and a file system that cannot carry
// out a Chmod keeps whatever mode Create chose. That is not atomic: an error
// can leave the files before it written.
//
// Writing a single file with BatchCreate costs one operation on a file system
// that implements [BatchCreateFS], such as a single transaction, instead of
// one each for MkdirAll, Create and Close.
func BatchCreate(fsys types.WriteFS, files ...types.BatchFile) error {
	if b, ok := fsys.(types.BatchCreateFS); ok {
		return b.BatchCreate(files)
	}
	if err := types.ValidateBatchFiles(types.OpBatchCreate, files); err != nil {
		return err
	}
	for _, file := range files {
		if err := createBatchFile(fsys, file); err != nil {
			return ufserrors.NewPathError(types.OpBatchCreate, file.Name, unwrapPathError(err))
		}
	}
	return nil
}

// createBatchFile writes file to fsys with MkdirAll and Create, and when fsys
// can change permissions, sets the mode the batch asked for with Chmod.
func createBatchFile(fsys types.WriteFS, file types.BatchFile) error {
	if dir := path.Dir(file.Name); !pathutil.IsCwd(dir) {
		if err := fsys.MkdirAll(dir, fs.ModePerm); err != nil {
			return err
		}
	}
	f, err := fsys.Create(file.Name)
	if err != nil {
		return err
	}
	if _, err := f.Write(file.Data); err != nil {
		return ufserrors.Join(err, f.Close())
	}
	if err := f.Close(); err != nil {
		return err
	}
	// Chmod runs after the handle is closed, so a file system that only
	// commits the content at Close has the file in place before the mode
	// is set. A Chmod the file system says it does not support means it
	// cannot take a mode, which the contract allows: the file keeps the
	// mode Create gave. Any other Chmod error fails the entry.
	if chmodFS, ok := fsys.(types.ChmodFS); ok {
		if err := chmodFS.Chmod(file.Name, batchPerm(file)); err != nil && !errors.Is(err, errors.ErrUnsupported) {
			return err
		}
	}
	return nil
}

// batchPerm returns the permission bits a batch file asks its file system to
// set, 0o600 when the file names no mode, so a Chmod is never asked with zero
// permission bits, which would clear the mode Create chose.
func batchPerm(file types.BatchFile) fs.FileMode {
	if perm := file.Perm & fs.ModePerm; perm != 0 {
		return perm
	}
	return 0o600
}

// unwrapPathError returns the error inside err when err is an
// [*fs.PathError], so that wrapping it again does not repeat the path.
func unwrapPathError(err error) error {
	if pathErr, ok := err.(*fs.PathError); ok { //nolint:errorlint // Only the outermost error names the path.
		return pathErr.Err
	}
	return err
}
