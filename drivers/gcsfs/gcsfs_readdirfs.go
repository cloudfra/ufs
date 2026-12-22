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

package gcsfs

// ReadDir is the [fs.ReadDirFS] half of [types.ReadFS]: a virtual directory is whatever lies under an object prefix.

import (
	"errors"
	"io/fs"
	"path"

	"cloud.google.com/go/storage"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// ReadDir lists the root or a virtual directory. A name that is an object is
// refused from its attributes, so asking never downloads one. A closed file
// system reports [fs.ErrClosed].
func (fsys *gcsFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if name != pathutil.CwdPath {
		if err := pathutil.Validate(types.OpReadDir, name); err != nil {
			return nil, err
		}
	}
	if fsys.closed.Load() {
		return nil, ufserrors.NewPathError(types.OpReadDir, name, fs.ErrClosed)
	}
	if name == pathutil.CwdPath {
		entries, err := fsys.listDir(name)
		if err != nil {
			return nil, ufserrors.NewPathError(types.OpReadDir, name, err)
		}
		return entries, nil
	}

	_, err := fsys.client.Bucket(fsys.bucket).Object(path.Join(fsys.baseDir, name)).Attrs(fsys.ctx)
	if err == nil {
		return nil, ufserrors.NewPathError(types.OpReadDir, name, fs.ErrInvalid)
	}
	if !errors.Is(err, storage.ErrObjectNotExist) {
		return nil, ufserrors.NewPathError(types.OpReadDir, name, err)
	}
	dir, err := fsys.openDir(name)
	if err != nil {
		return nil, err
	}
	return dir.dirEntries, nil
}
