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

// Seek sets the offset of the temporary file for the next Read or Write.
// Seeking past the end is allowed; seeking before the start or seeking after
// Close returns the error [os.File.Seek] gives for the same case. An unknown
// whence is refused here rather than left to the OS, whose seek validates it
// unevenly across platforms: this keeps both buffile implementations answering
// the same way.
func (f *localFile) Seek(offset int64, whence int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkClosedLocked(types.OpSeek); err != nil {
		return 0, err
	}
	switch whence {
	case io.SeekStart, io.SeekCurrent, io.SeekEnd:
	default:
		return 0, ufserrors.NewPathError(types.OpSeek, f.path, fmt.Errorf("offset=%d whence=%d: invalid whence: %w", offset, whence, fs.ErrInvalid))
	}
	newOffset, err := f.tmp.Seek(offset, whence)
	if err != nil {
		return 0, ufserrors.NewPathError(types.OpSeek, f.path, err)
	}
	return newOffset, nil
}
