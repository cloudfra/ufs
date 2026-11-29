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

// TestMkdirRefused checks that the view refuses Mkdir with fs.ErrPermission, and reports an
// invalid name as invalid first.
func TestMkdirRefused(t *testing.T) {
	t.Parallel()
	fsys := New(ufsdecoratorsTesting.InnerFS(t)).(types.MkdirFS)
	wantRefused(t, "Mkdir", fsys.Mkdir("a", 0o755), false)
	if err := fsys.Mkdir("../a", 0o755); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("Mkdir of an invalid name = %v, want fs.ErrInvalid", err)
	}
}
