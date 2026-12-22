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

// RemoveAll is the [types.RemoveAllFS] half of [types.WriteFS]: it deletes an object and every object under its prefix.

import (
	"errors"
	"fmt"
	"io/fs"
	"path"

	"cloud.google.com/go/storage"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"google.golang.org/api/iterator"
)

// RemoveAll deletes an object and everything under its prefix. The root of a
// file system opened on a whole bucket, as gs://bucket is, is refused with
// [fs.ErrPermission], so that clearing a mounted tree cannot empty a bucket; the
// root of gs://bucket/dir removes only what is under dir. A closed file system
// reports [fs.ErrClosed].
func (fsys *gcsFS) RemoveAll(name string) error {
	if name != pathutil.CwdPath {
		if err := pathutil.Validate(types.OpRemoveAll, name); err != nil {
			return err
		}
	}
	if fsys.closed.Load() {
		return ufserrors.NewPathError(types.OpRemoveAll, name, fs.ErrClosed)
	}
	return fsys.removeTree(name)
}

// removeTree is the bucket work behind RemoveAll, once RemoveAll has refused a
// closed file system.
func (fsys *gcsFS) removeTree(name string) error {
	bkt := fsys.client.Bucket(fsys.bucket)

	var listPrefix string
	if name == pathutil.CwdPath {
		if fsys.baseDir == "" {
			return ufserrors.NewPathError(types.OpRemoveAll, name, fmt.Errorf("gs://%s is a whole bucket, not a directory in one: %w", fsys.bucket, fs.ErrPermission))
		}
		listPrefix = fsys.baseDir + "/"
	} else {
		objPath := path.Join(fsys.baseDir, name)
		// Best-effort delete of the exact object; ignore not-found.
		if delErr := bkt.Object(objPath).Delete(fsys.ctx); delErr != nil && !errors.Is(delErr, storage.ErrObjectNotExist) {
			return ufserrors.NewPathError(types.OpRemoveAll, name, delErr)
		}
		listPrefix = objPath + "/"
	}

	it, err := fsys.listObjects(&storage.Query{Prefix: listPrefix})
	if err != nil {
		return ufserrors.NewPathError(types.OpRemoveAll, name, err)
	}
	for {
		attrs, err := it.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			return ufserrors.NewPathError(types.OpRemoveAll, name, err)
		}
		if delErr := bkt.Object(attrs.Name).Delete(fsys.ctx); delErr != nil && !errors.Is(delErr, storage.ErrObjectNotExist) {
			return ufserrors.NewPathError(types.OpRemoveAll, name, delErr)
		}
	}
	return nil
}
