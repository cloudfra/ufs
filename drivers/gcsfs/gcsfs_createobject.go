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

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"

	"cloud.google.com/go/storage"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"google.golang.org/api/googleapi"
)

// ErrGenerationChanged says that an object is no longer the version that
// [ObjectOptions.IfGeneration] named, because somebody replaced or deleted it.
var ErrGenerationChanged = errors.New("the object has changed")

// ObjectOptions are the properties of an object, and the conditions on writing
// it, that a file system has no words for.
type ObjectOptions struct {
	// ContentType is the media type the object is served with. Cloud Storage
	// guesses one from the content when it is empty.
	ContentType string
	// CacheControl is the Cache-Control header the object is served with. A
	// public object without one may be served from a cache for an hour after it
	// was replaced, so an index that changes needs "no-store" or a short age.
	CacheControl string

	// IfNotExist stores the object only if there is none, so that a published
	// version is never replaced. Close reports [fs.ErrExist] otherwise.
	IfNotExist bool
	// IfGeneration, when it is not zero, stores the object only over this
	// version of it, as [Generation] returned it, so that two writers cannot
	// undo each other's change. Close reports [ErrGenerationChanged] otherwise.
	IfGeneration int64
}

// CreateObject is CreateStaged with options for the object. fsys has to be a file
// system that [New] or [NewWithClient] returned; one that wraps it, as [ufs.New]
// does, is refused with [errors.ErrUnsupported].
//
// The condition is checked by Cloud Storage when the object is stored, so it
// holds against other writers too. It can also be reported when the object was
// stored but the answer was lost on the way.
func CreateObject(fsys fs.FS, name string, opts ObjectOptions) (types.StagedFile, error) {
	bucketFS, ok := fsys.(*gcsFS)
	if !ok {
		return nil, ufserrors.NewUnimplemented(fsys, types.OpCreateStaged)
	}
	if err := pathutil.ValidateFileName(types.OpCreateStaged, name); err != nil {
		return nil, err
	}
	if opts.IfNotExist && opts.IfGeneration != 0 {
		return nil, ufserrors.NewPathError(types.OpCreateStaged, name, fmt.Errorf("an object cannot be both missing and at generation %d: %w", opts.IfGeneration, fs.ErrInvalid))
	}
	if bucketFS.closed.Load() {
		return nil, ufserrors.NewPathError(types.OpCreateStaged, name, fs.ErrClosed)
	}

	object := bucketFS.client.Bucket(bucketFS.bucket).Object(path.Join(bucketFS.baseDir, name))
	var unmet error
	switch {
	case opts.IfNotExist:
		object, unmet = object.If(storage.Conditions{DoesNotExist: true}), fs.ErrExist
	case opts.IfGeneration != 0:
		object, unmet = object.If(storage.Conditions{GenerationMatch: opts.IfGeneration}), ErrGenerationChanged
	}
	staged := bucketFS.stageObject(name, object)
	staged.writer.ContentType = opts.ContentType
	staged.writer.CacheControl = opts.CacheControl
	return &conditionalFile{gcsStagedFile: staged, unmet: unmet}, nil
}

// Generation returns the number of the version of the object at name, for
// [ObjectOptions.IfGeneration]. Ask for it before reading the content that the
// new version is made from. fsys is as for [CreateObject].
func Generation(fsys fs.FS, name string) (int64, error) {
	bucketFS, ok := fsys.(*gcsFS)
	if !ok {
		return 0, ufserrors.NewUnimplemented(fsys, types.OpStat)
	}
	if err := pathutil.ValidateFileName(types.OpStat, name); err != nil {
		return 0, err
	}
	if bucketFS.closed.Load() {
		return 0, ufserrors.NewPathError(types.OpStat, name, fs.ErrClosed)
	}
	attrs, err := bucketFS.client.Bucket(bucketFS.bucket).Object(path.Join(bucketFS.baseDir, name)).Attrs(bucketFS.ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		err = fs.ErrNotExist
	}
	if err != nil {
		return 0, ufserrors.NewPathError(types.OpStat, name, err)
	}
	return attrs.Generation, nil
}

// conditionalFile reports a condition that was not met as unmet. A large upload
// can learn of it while it is still being written.
type conditionalFile struct {
	*gcsStagedFile
	unmet error
}

func (f *conditionalFile) Write(p []byte) (int, error) {
	n, err := f.gcsStagedFile.Write(p)
	return n, f.explain(types.OpWrite, err)
}

func (f *conditionalFile) WriteString(s string) (int, error) {
	n, err := f.gcsStagedFile.WriteString(s)
	return n, f.explain(types.OpWrite, err)
}

func (f *conditionalFile) Close() error {
	return f.explain(types.OpClose, f.gcsStagedFile.Close())
}

func (f *conditionalFile) explain(op types.OpType, err error) error {
	if apiErr, ok := errors.AsType[*googleapi.Error](err); ok && f.unmet != nil && apiErr.Code == http.StatusPreconditionFailed {
		return ufserrors.NewPathError(op, f.name, fmt.Errorf("%w: %w", f.unmet, apiErr))
	}
	return err
}
