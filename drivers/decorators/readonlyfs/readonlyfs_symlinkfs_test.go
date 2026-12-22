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

package readonlyfs

import (
	"errors"
	"io/fs"
	"testing"

	ufsdecoratorsTesting "github.com/cloudfra/ufs/drivers/decorators/testing"
	"github.com/cloudfra/ufs/drivers/types"
)

// TestSymlinkRefused checks that the view refuses Symlink with fs.ErrPermission, and reports an
// invalid name as invalid first.
func TestSymlinkRefused(t *testing.T) {
	t.Parallel()
	fsys := New(ufsdecoratorsTesting.InnerFS(t)).(types.SymlinkFS)
	wantRefused(t, "Symlink", fsys.Symlink("t", "a"), false)
	if err := fsys.Symlink("t", "../a"); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("Symlink of an invalid name = %v, want fs.ErrInvalid", err)
	}
}
