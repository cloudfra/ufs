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
	"bytes"
	"fmt"
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// Truncate changes the content to size bytes, extending it with zeros when
// size reaches past the end, and leaves the offset where it stands, as
// [os.File.Truncate] does.
func (f *memFile) Truncate(size int64) error {
	f.contentMu.Lock()
	if err := f.checkClosed(types.OpTruncate); err != nil {
		f.contentMu.Unlock()
		return err
	}
	if size < 0 {
		f.contentMu.Unlock()
		return ufserrors.NewPathError(types.OpTruncate, f.path, fmt.Errorf("size %d is negative: %w", size, fs.ErrInvalid))
	}
	current := int64(f.content.Len())
	switch {
	case size < current:
		f.content = *bytes.NewBuffer(bytes.Clone(f.content.Bytes()[:size]))
	case size > current:
		f.writeZerosLocked(size - current)
	}
	f.dirty = true
	f.contentMu.Unlock()
	return nil
}
