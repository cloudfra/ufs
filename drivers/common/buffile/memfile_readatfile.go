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
	"fmt"
	"io"
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// ReadAt reads len(p) bytes starting at off without moving the offset. It
// reports [io.EOF] only when it came up short, and no error when a read
// fills p exactly at the end, as [os.File.ReadAt] does.
func (f *memFile) ReadAt(p []byte, off int64) (int, error) {
	f.contentMu.RLock()
	if err := f.checkClosed(types.OpReadAt); err != nil {
		f.contentMu.RUnlock()
		return 0, err
	}
	if off < 0 {
		f.contentMu.RUnlock()
		return 0, ufserrors.NewPathError(types.OpReadAt, f.path, fmt.Errorf("offset %d is negative: %w", off, fs.ErrInvalid))
	}
	if off >= int64(f.content.Len()) {
		f.contentMu.RUnlock()
		return 0, io.EOF
	}
	n := copy(p, f.content.Bytes()[off:])
	f.contentMu.RUnlock()
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
