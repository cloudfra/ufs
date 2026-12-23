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
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// file is a staged file that Close drops when a write to it failed.
type file struct {
	types.StagedFile
	name   string
	reads  bool
	sync   bool
	failed error
}

func (f *file) Read(p []byte) (int, error) {
	if !f.reads {
		return 0, ufserrors.NewPathError(types.OpRead, f.name, fs.ErrPermission)
	}
	return f.StagedFile.Read(p)
}

func (f *file) ReadAt(p []byte, off int64) (int, error) {
	if !f.reads {
		return 0, ufserrors.NewPathError(types.OpRead, f.name, fs.ErrPermission)
	}
	return f.StagedFile.ReadAt(p, off)
}

func (f *file) Write(p []byte) (int, error) {
	n, err := f.StagedFile.Write(p)
	return n, f.note(err)
}

func (f *file) WriteString(s string) (int, error) {
	n, err := f.StagedFile.WriteString(s)
	return n, f.note(err)
}

func (f *file) note(err error) error {
	if err != nil && f.failed == nil {
		f.failed = err
	}
	return err
}

func (f *file) Close() error {
	if f.failed == nil && f.sync {
		f.failed = f.Sync()
	}
	if err := f.failed; err != nil {
		f.failed = nil
		return ufserrors.Join(err, f.Abort())
	}
	return f.StagedFile.Close()
}
