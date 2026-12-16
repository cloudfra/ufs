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

package polyfills

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// BatchCreate writes every file in files, replacing any that already exist, and
// does nothing for an empty batch. Every name is checked with
// [types.ValidateBatchFiles] before the first write, so a bad or repeated name
// at the end of the batch cannot leave the files before it written.
//
// fsys's own [types.BatchCreateFS] implementation is used when it has one,
// because that is the whole-batch path the file system offers and it may be the
// cheaper one. The call is best effort and may partially succeed: an error
// partway through a batch leaves the files before it written, whether the file
// system wrote the batch itself or the emulation wrote it a file at a time. A
// file system that implements neither of the write interfaces gets an
// unimplemented error.
//
// [types.BatchFile.Perm] is applied wherever the file system can take a mode: as
// the file is opened or created, and afterwards with [types.ChmodFS] when the
// mode the write reported is not the one the batch asked for. A file system that
// cannot change a mode keeps what its own write gave the file.
//
// The emulated paths create a missing parent directory with [MkdirAll] rather
// than in the same operation as the file, so a file system that can create
// files but no directories needs its parents to exist already. A file that
// fails is reported as an [*fs.PathError] for [types.OpBatchCreate] naming that
// file, whatever operation the emulation reached for.
func BatchCreate(fsys fs.FS, files []types.BatchFile) error {
	if cFS, ok := fsys.(types.BatchCreateFS); ok {
		return cFS.BatchCreate(files)
	}
	if err := types.ValidateBatchFiles(types.OpBatchCreate, files); err != nil {
		return err
	}
	if cFS, ok := fsys.(types.OpenFileFS); ok {
		return batchCreateFromOpenFileFS(cFS, files)
	}
	if cFS, ok := fsys.(types.CreateFileFS); ok {
		return batchCreateFromCreateFileFS(cFS, files)
	}
	return ufserrors.NewUnimplemented(fsys, types.OpBatchCreate)
}

// batchCreateFromCreateFileFS writes the batch one file at a time with Create,
// which takes no permission bits, and then asks for the mode through ChmodFS.
func batchCreateFromCreateFileFS(fsys types.CreateFileFS, files []types.BatchFile) error {
	for _, file := range files {
		perm := RequestedPerm(file)
		if err := mkdirParent(fsys, file.Name); err != nil {
			return batchCreateError(file.Name, err)
		}
		f, err := fsys.Create(file.Name)
		if err != nil {
			return batchCreateError(file.Name, err)
		}
		// The handle that is already open answers the mode Create gave the
		// file, which is the question a Chmod would otherwise ask for nothing.
		info, statErr := f.Stat()
		if err := writeWhole(f, file.Name, file.Data); err != nil {
			return batchCreateError(file.Name, err)
		}
		if err := batchChmod(fsys, file.Name, perm, info, statErr); err != nil {
			return batchCreateError(file.Name, err)
		}
	}
	return nil
}

// batchCreateFromOpenFileFS writes the batch one file at a time with OpenFile,
// creating a missing file and truncating an existing one so that the whole
// batch content is written. OpenFile takes the mode for a file it creates, and
// the mode is asked through ChmodFS for the cases it cannot answer: a file that
// already existed, and a new one whose mode the process umask trimmed.
func batchCreateFromOpenFileFS(fsys types.OpenFileFS, files []types.BatchFile) error {
	for _, file := range files {
		perm := RequestedPerm(file)
		if err := mkdirParent(fsys, file.Name); err != nil {
			return batchCreateError(file.Name, err)
		}
		f, err := fsys.OpenFile(file.Name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
		if err != nil {
			return batchCreateError(file.Name, err)
		}
		info, statErr := f.Stat()
		if err := writeWhole(f, file.Name, file.Data); err != nil {
			return batchCreateError(file.Name, err)
		}
		if err := batchChmod(fsys, file.Name, perm, info, statErr); err != nil {
			return batchCreateError(file.Name, err)
		}
	}
	return nil
}

// batchChmod sets perm on name unless the handle that wrote the file already
// reports it, since the mode is asked for only where the file system can take
// one and cannot already have given it. A handle that will not report its mode
// is treated as needing the Chmod. The emulation trusts the mode a handle does
// report: a file system whose Stat says something other than what it really set
// is not asked to correct itself.
//
// The Chmod runs after the write has closed its handle, so a file system that
// only commits its content at Close has the file in place before the mode is
// set. A Chmod the file system says it does not support means it cannot take a
// mode, which the contract allows: the file keeps the mode the write gave. Any
// other Chmod error fails the entry.
func batchChmod(fsys fs.FS, name string, perm fs.FileMode, info fs.FileInfo, statErr error) error {
	if statErr == nil && info.Mode().Perm() == perm {
		return nil
	}
	chmodFS, ok := fsys.(types.ChmodFS)
	if !ok {
		return nil
	}
	if err := chmodFS.Chmod(name, perm); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	return nil
}

// batchCreateError reports err as the [*fs.PathError] [types.BatchCreateFS]
// promises for the file that failed: one naming the batch rather than the
// operation the emulation happened to use, and holding the reason rather than
// the file system's own path error, which names the same file twice.
func batchCreateError(name string, err error) error {
	if pathErr, ok := err.(*fs.PathError); ok { //nolint:errorlint // Only the outermost error names the path.
		err = pathErr.Err
	}
	return ufserrors.NewPathError(types.OpBatchCreate, name, err)
}

// RequestedPerm returns the permission bits a batch file asks its file system
// to set, 0o600 when the file names no mode. A file system that writes a batch
// of its own is asked for the same mode as one that takes the emulation here,
// so the mode a batch names does not depend on which of the two paths it
// reaches.
func RequestedPerm(file types.BatchFile) fs.FileMode {
	if perm := file.Perm & fs.ModePerm; perm != 0 {
		return perm
	}
	return 0o600
}

// mkdirParent creates the directory that holds name when it is missing, which is
// what [types.BatchCreateFS] promises for a name whose parents do not exist yet.
// The check keeps a file system that can write files but cannot make directories
// working for the names it can already place, and costs one stat per file.
func mkdirParent(fsys fs.FS, name string) error {
	dir := path.Dir(name)
	if pathutil.IsCwd(dir) || isDir(fsys, dir) {
		return nil
	}
	return mkdirAll(fsys, dir, fs.ModePerm)
}

// writeWhole writes the whole of data to a handle that is already open and
// closes the handle whether or not the write got through, since a handle left
// open is a leak in a file system the caller still holds. The write error is
// returned, joined with the close error if there is one too.
func writeWhole(f types.File, name string, data []byte) (err error) {
	defer func() {
		err = ufserrors.Join(err, f.Close())
	}()
	written, err := f.Write(data)
	if err != nil {
		return err
	}
	if written != len(data) {
		return fmt.Errorf("%q: wrote %d of %d bytes", name, written, len(data))
	}
	return nil
}
