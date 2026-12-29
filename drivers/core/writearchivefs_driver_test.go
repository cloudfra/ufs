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

package core

import (
	"path/filepath"
	"testing"

	ufsdriversTesting "github.com/cloudfra/ufs/drivers/testing"
	"github.com/cloudfra/ufs/drivers/types"
)

// TestWriteArchiveFSDriver runs the shared conformance suites over a
// writable archive mount. Each file system is a fresh archive that does not
// exist yet, so the suites also exercise creating it on Close.
func TestWriteArchiveFSDriver(t *testing.T) {
	ufsdriversTesting.FS(t, ufsdriversTesting.Args{}, func(t *testing.T) types.SimpleFS {
		name := filepath.Join(t.TempDir(), "archive.zip")
		fsys, err := newWriteArchiveFS(t.Context(), name)
		if err != nil {
			t.Fatalf("cannot create writable archiveFS %q, %s", name, err)
		}
		return fsys
	})
}
