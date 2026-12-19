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

// ReadAt reads len(p) bytes starting at off without moving the temporary
// file's offset, reporting [io.EOF] only when it came up short and no error
// when a read fills p exactly at the end, exactly as [os.File.ReadAt] does.
// Any error other than [io.EOF] is wrapped with the path the File was opened
// with.
func (f *localFile) ReadAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkClosedLocked(types.OpReadAt); err != nil {
		return 0, err
	}
	n, err := f.tmp.ReadAt(p, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return n, ufserrors.NewPathError(types.OpReadAt, f.path, err)
	}
	return n, err
}
