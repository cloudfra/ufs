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
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// Truncate changes the temporary file to size bytes, extending it with zeros
// when size reaches past the end, and leaves its offset where it stands, as
// [os.File.Truncate] does.
func (f *localFile) Truncate(size int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkClosedLocked(types.OpTruncate); err != nil {
		return err
	}
	if err := f.tmp.Truncate(size); err != nil {
		return ufserrors.NewPathError(types.OpTruncate, f.path, err)
	}
	f.dirty = true
	return nil
}
