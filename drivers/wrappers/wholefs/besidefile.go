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

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"path"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// besideFile is the hidden file that becomes name, for an inner file system that
// cannot replace a file in one step.
type besideFile struct {
	types.File
	inner  types.WriteFS
	staged string
	name   string
	done   bool
}

// Stat describes the file under the name it is going to have.
func (f *besideFile) Stat() (fs.FileInfo, error) {
	info, err := f.File.Stat()
	if err != nil {
		return nil, err
	}
	return types.NewFileInfo(path.Base(f.name), info.Size(), info.Mode(), info.ModTime()), nil
}

func (f *besideFile) Sync() error {
	return ufserrors.NewUnimplemented(f.inner, "sync")
}

func (f *besideFile) Close() error {
	if f.done {
		return ufserrors.NewPathError(types.OpClose, f.name, fs.ErrClosed)
	}
	f.done = true
	err := f.File.Close()
	if err == nil {
		err = f.rename()
	}
	if err != nil {
		return ufserrors.Join(err, f.remove(f.staged))
	}
	return nil
}

// rename puts the hidden file at name. Rename does not replace, so a file that
// is there is moved out of the way, and back if the name cannot be taken.
func (f *besideFile) rename() error {
	err := polyfills.Rename(f.inner, f.staged, f.name)
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	replaced := path.Join(path.Dir(f.name), replacedPrefix+rand.Text())
	if err := polyfills.Rename(f.inner, f.name, replaced); err != nil {
		return err
	}
	if err := polyfills.Rename(f.inner, f.staged, f.name); err != nil {
		return ufserrors.Join(err, polyfills.Rename(f.inner, replaced, f.name))
	}
	return f.remove(replaced)
}

func (f *besideFile) remove(name string) error {
	if err := f.inner.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (f *besideFile) Abort() error {
	if f.done {
		return nil
	}
	f.done = true
	return ufserrors.Join(f.File.Close(), f.remove(f.staged))
}
