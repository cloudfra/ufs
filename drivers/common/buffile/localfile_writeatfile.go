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

package buffile

import (
	"errors"
	"io"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// WriteAt writes p starting at off of the temporary file without moving its
// offset, extending the file and zero-filling any gap before off, as
// [os.File.WriteAt] does.
func (f *localFile) WriteAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkClosedLocked(types.OpWrite); err != nil {
		return 0, err
	}
	n, err := f.tmp.WriteAt(p, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return n, ufserrors.NewPathError(types.OpWrite, f.path, err)
	}
	if n > 0 {
		f.dirty = true
	}
	return n, err
}
