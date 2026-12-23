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

package ops

import (
	"io"
	"io/fs"
	"log/slog"
	"reflect"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/fsutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// Copy copies the single file at srcFilename in srcFS to destFilename in destFS.
// The parent directory of destFilename must already exist. The destination file
// is created (or truncated) via [types.WriteFS]. An error from closing the
// destination file is returned, since the copy may not have been persisted.
//
// Like cp, a copy that fails partway leaves what it wrote. Wrap destFS with
// [github.com/cloudfra/ufs/drivers/wrappers/wholefs] to leave nothing.
func Copy(srcFS fs.FS, srcFilename string, destFS fs.FS, destFilename string) error {
	if types.SameFS(srcFS, destFS) {
		if srcFilename == destFilename {
			// Creating the destination would truncate what is to be copied.
			return ufserrors.NewPathError(types.OpCopy, destFilename, fs.ErrExist)
		}
		// A wrapper around only one of them is bypassed by a copy inside the
		// other, so only a file system and itself can take the short way.
		if copyFS, ok := destFS.(types.CopyFileFS); ok && identical(srcFS, destFS) {
			return copyFS.CopyFile(srcFilename, destFilename)
		}
	}
	copyDestFS, ok := destFS.(types.CreateFileFS)
	if !ok {
		return ufserrors.NewUnimplemented(destFS, types.OpCreateFile)
	}

	sfp, err := srcFS.Open(srcFilename)
	if err != nil {
		return err
	}
	defer func() {
		if err := sfp.Close(); err != nil {
			slog.Error("failed to close source file", "path", srcFilename, "error", err)
		}
	}()

	dfp, err := copyDestFS.Create(destFilename)
	if err != nil {
		return err
	}
	_, err = io.Copy(dfp, sfp)
	// Backends that buffer writes (object stores, databases) only persist the
	// data on Close, so a failed Close is a failed copy.
	return fsutil.FinishWrite(dfp, err)
}

// identical reports whether a and b are one value. A value that cannot be
// compared is not identical to anything.
func identical(a, b fs.FS) bool {
	return reflect.ValueOf(a).Comparable() && reflect.ValueOf(b).Comparable() && a == b
}
