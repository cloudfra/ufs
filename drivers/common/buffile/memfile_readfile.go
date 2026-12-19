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
	"io"

	"github.com/cloudfra/ufs/drivers/types"
)

// Read reads from the current offset and advances it, returning [io.EOF]
// once the offset reaches the end of the content.
func (f *memFile) Read(p []byte) (int, error) {
	f.contentMu.RLock()
	if err := f.checkClosed(types.OpRead); err != nil {
		f.contentMu.RUnlock()
		return 0, err
	}
	offset := f.offset.Load()
	if offset >= int64(f.content.Len()) {
		f.contentMu.RUnlock()
		return 0, io.EOF
	}
	n := copy(p, f.content.Bytes()[offset:])
	f.offset.Add(int64(n))
	f.contentMu.RUnlock()
	return n, nil
}
