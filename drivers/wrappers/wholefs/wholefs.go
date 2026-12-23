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

// Package wholefs wraps a file system so that a file written through it is
// there as a whole or not at all: a write that fails or is given up leaves the
// name as it was, and nobody reads a file that is still being written.
//
// It works over any driver. One that can replace a file in one step does so, see
// [types.CreateStagedFS]. For the others the content is written to a hidden file
// beside the name, which is renamed when it is complete. Replacing a file is then
// two steps: a reader can find the name missing for a moment, and a crash between
// them leaves the old and the new content under hidden names.
//
// Two things stay with the caller. One that stops writing early, because what it
// copies from failed, has to call Abort, as [types.StagedFile] describes, since
// Close says that the content is complete. ops.Copy does so. And a wrapper on top
// of this one can hide Abort, so this one belongs outermost.
//
// A symbolic link at the name is replaced, not written through. A file that is
// changed in place, opened for writing without [os.O_TRUNC], is passed on as it
// is. A copy inside the file system moves the content, also where the driver has
// a [types.CopyFileFS] that would not.
//
// The implementation is split by the interface each method belongs to, one file
// per interface: this one holds the value and staging, the siblings named
// wholefs_<interface>.go hold the rest.
package wholefs

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

const (
	// stagedPrefix starts the name of a file that is not complete yet.
	stagedPrefix = ".ufs-staged-"
	// replacedPrefix starts the name of a file that is being replaced.
	replacedPrefix = ".ufs-replaced-"
)

var (
	_ types.WriteFS        = (*wholeFS)(nil)
	_ types.WrapperFS      = (*wholeFS)(nil)
	_ types.CreateStagedFS = (*wholeFS)(nil)
	_ types.OpenFileFS     = (*wholeFS)(nil)
	_ types.WriteFileFS    = (*wholeFS)(nil)
	_ types.RenameFS       = (*wholeFS)(nil)
	_ types.SymlinkFS      = (*wholeFS)(nil)
	_ types.ChmodFS        = (*wholeFS)(nil)
	_ types.ChtimesFS      = (*wholeFS)(nil)
)

// Options says what else a file has to be before it takes its name.
type Options struct {
	// Sync puts each file on stable storage first, so that it survives a crash
	// of the machine once Close has returned nil. A back end that does not
	// implement [types.CreateStagedFS] has no way to be asked for it, and a
	// write to one fails with [errors.ErrUnsupported].
	Sync bool `yaml:"sync"`
}

// wholeFS reads through its inner file system and stages what is written.
type wholeFS struct {
	types.WriteFS
	sync bool
}

// New wraps inner so that files are written to it whole.
func New(inner types.WriteFS, opts Options) types.WriteFS {
	return &wholeFS{WriteFS: inner, sync: opts.Sync}
}

// stage stages a new version of the file at name, natively if the inner file
// system can. reads says whether the handle may be read from.
func (fsys *wholeFS) stage(op types.OpType, name string, perm fs.FileMode, reads bool) (types.StagedFile, error) {
	if err := pathutil.ValidateFileName(op, name); err != nil {
		return nil, err
	}
	info, err := fsys.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	case info.IsDir():
		return nil, ufserrors.NewPathError(op, name, fmt.Errorf("is a directory: %w", fs.ErrInvalid))
	case info.Mode().IsRegular():
		perm = info.Mode().Perm()
	case info.Mode().Type() != fs.ModeSymlink:
		return nil, ufserrors.NewPathError(op, name, fmt.Errorf("cannot replace a file of type %s: %w", info.Mode().Type(), errors.ErrUnsupported))
	}

	staged, err := fsys.stageNative(name, perm)
	if errors.Is(err, errors.ErrUnsupported) && !fsys.sync {
		staged, err = fsys.stageBeside(op, name, perm)
	}
	if err != nil {
		return nil, err
	}
	return &file{StagedFile: staged, name: name, reads: reads, sync: fsys.sync}, nil
}

func (fsys *wholeFS) stageNative(name string, perm fs.FileMode) (types.StagedFile, error) {
	sFS, ok := fsys.WriteFS.(types.CreateStagedFS)
	if !ok {
		return nil, ufserrors.NewUnimplemented(fsys.WriteFS, types.OpCreateStaged)
	}
	return sFS.CreateStaged(name, perm)
}

// stageBeside writes to a hidden file in the directory of name.
func (fsys *wholeFS) stageBeside(op types.OpType, name string, perm fs.FileMode) (types.StagedFile, error) {
	dir := path.Dir(name)
	if op == types.OpCreateStaged || op == types.OpWriteFile {
		// These two report a missing directory, while the Create below may make it.
		if _, err := fsys.Stat(dir); err != nil {
			return nil, renamed(err, dir, name)
		}
	}
	staged := path.Join(dir, stagedPrefix+rand.Text())
	f, err := polyfills.OpenFile(fsys.WriteFS, staged, os.O_RDWR|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return nil, renamed(err, staged, name)
	}
	return &besideFile{File: f, inner: fsys.WriteFS, staged: staged, name: name}, nil
}

// renamed returns err about the name the caller used, if it is about used.
func renamed(err error, used, name string) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok && pathErr.Path == used {
		return &fs.PathError{Op: pathErr.Op, Path: name, Err: pathErr.Err}
	}
	return err
}
