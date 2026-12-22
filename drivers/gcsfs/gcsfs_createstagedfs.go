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

// CreateStaged is [types.CreateStagedFS], which [types.WriteFS] does not ask for: a caller asks for it with a type assertion.

import (
	"context"
	"io/fs"
	"path"

	"cloud.google.com/go/storage"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var (
	_ types.CreateStagedFS = (*gcsFS)(nil)
	_ types.StagedFile     = (*gcsStagedFile)(nil)
)

// CreateStaged uploads a new version of an object. A bucket shows an object
// only once its upload is complete, so this is Create with a way to give up. An
// object has no permission bits, so perm is not used.
func (fsys *gcsFS) CreateStaged(name string, _ fs.FileMode) (types.StagedFile, error) {
	if err := pathutil.ValidateFileName(types.OpCreateStaged, name); err != nil {
		return nil, err
	}
	if fsys.closed.Load() {
		return nil, ufserrors.NewPathError(types.OpCreateStaged, name, fs.ErrClosed)
	}
	return fsys.stageObject(name, fsys.client.Bucket(fsys.bucket).Object(path.Join(fsys.baseDir, name))), nil
}

func (fsys *gcsFS) stageObject(name string, object *storage.ObjectHandle) *gcsStagedFile {
	ctx, cancel := context.WithCancel(fsys.ctx)
	w := object.NewWriter(ctx)
	w.ChunkSize = minChunkSize
	return &gcsStagedFile{gcsFile: &gcsFile{name: name, fsys: fsys, writer: w}, cancel: cancel}
}

// gcsStagedFile is an upload that can be given up, which the storage client does
// when its context is canceled.
type gcsStagedFile struct {
	*gcsFile
	cancel context.CancelFunc
	// started says that the writer has an upload under way for Abort to end.
	started bool
}

func (f *gcsStagedFile) Write(p []byte) (int, error) {
	f.started = true
	return f.gcsFile.Write(p)
}

func (f *gcsStagedFile) WriteString(s string) (int, error) {
	f.started = true
	return f.gcsFile.WriteString(s)
}

// Sync has nothing to do, since an object is durable once Close reports it
// stored.
func (f *gcsStagedFile) Sync() error {
	return nil
}

func (f *gcsStagedFile) Close() error {
	if f.writer == nil {
		return ufserrors.NewPathError(types.OpClose, f.name, fs.ErrClosed)
	}
	err := f.gcsFile.Close()
	f.cancel()
	if err != nil {
		return ufserrors.NewPathError(types.OpClose, f.name, err)
	}
	return nil
}

func (f *gcsStagedFile) Abort() error {
	if f.writer == nil {
		return nil
	}
	w := f.writer
	f.writer = nil
	f.cancel()
	if !f.started {
		// Close would start an upload in order to finish it.
		return nil
	}
	// Close on its own would end the content where it stands and leave it to the
	// cancellation to stop the request that stores it. After an error it only
	// waits for the upload to be over.
	_ = w.CloseWithError(context.Canceled) //nolint:errcheck,staticcheck // always nil, and canceling alone does not say when the upload is over
	_ = w.Close()                          //nolint:errcheck // it reports the cancellation
	return nil
}
