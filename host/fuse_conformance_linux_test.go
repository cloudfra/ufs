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

package host

import (
	"os"
	"testing"

	"github.com/cloudfra/ufs"

	ufsdriversTesting "github.com/cloudfra/ufs/drivers/testing"
	"github.com/cloudfra/ufs/drivers/types"
)

func TestMemoryFuseOnLocalFSDriver(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fsys, err := ufs.New(t.Context(), "memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(validateClose(t, fsys))

	mountRootDir := testMount(t, fsys)

	ufsdriversTesting.FS(t, ufsdriversTesting.Args{}, func(t *testing.T) types.SimpleFS {
		testDir, err := os.MkdirTemp(mountRootDir, "drivertest")
		if err != nil {
			t.Fatalf("cannot create temp dir in mount, %q, %s", mountRootDir, err)
		}

		fsys, err := ufs.New(ctx, testDir)
		if err != nil {
			t.Fatalf("cannot create localFS %q, %s", testDir, err)
		}
		return fsys
	})
}
