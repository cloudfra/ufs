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

// Seek sets the offset for the next Read or Write. Seeking past the end is
// allowed; seeking before the start returns an error wrapping [fs.ErrInvalid].
// It keeps answering after Close for the reason [memFile.Stat] does.
func (f *memFile) Seek(offset int64, whence int) (int64, error) {
	f.contentMu.RLock()
	var newOffset int64
	switch whence {
	case io.SeekStart:
		newOffset = offset
	case io.SeekCurrent:
		newOffset = f.offset.Load() + offset
	case io.SeekEnd:
		newOffset = int64(f.content.Len()) + offset
	default:
		f.contentMu.RUnlock()
		return 0, ufserrors.NewPathError(types.OpSeek, f.path, fmt.Errorf("offset=%d whence=%d: invalid whence: %w", offset, whence, fs.ErrInvalid))
	}
	if newOffset < 0 {
		f.contentMu.RUnlock()
		return 0, ufserrors.NewPathError(types.OpSeek, f.path, fmt.Errorf("offset=%d whence=%d: position %d is before start of file: %w", offset, whence, newOffset, fs.ErrInvalid))
	}
	f.offset.Store(newOffset)
	f.contentMu.RUnlock()
	return newOffset, nil
}
