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
	"github.com/cloudfra/ufs/drivers/types"
)

// Write writes p at the current offset, overwriting existing bytes or
// extending the file (zero-filling any gap left by a Seek past the end), and
// marks the file dirty. It never touches the backing store.
func (f *memFile) Write(p []byte) (int, error) {
	f.contentMu.Lock()
	if err := f.checkClosed(types.OpWrite); err != nil {
		f.contentMu.Unlock()
		return 0, err
	}
	if len(p) == 0 {
		f.contentMu.Unlock()
		return 0, nil
	}
	n := copy(f.overwritableLocked(len(p)), p)
	f.content.Write(p[n:])
	f.offset.Add(int64(len(p)))
	f.dirty = true
	f.contentMu.Unlock()
	return len(p), nil
}
