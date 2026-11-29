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

// TestMemoryFuseOnLocalFSDriver runs the driver conformance suite over a chain
// rather than over one driver: the memory file system mounted on the host at a
// temporary directory, and a local file system opened on a directory made
// inside that mount. Every call the suite makes leaves the localFS driver as a
// real system call, crosses the kernel and the FUSE adapter, and lands in the
// memory file system, so a verb the adapter does not map onto a driver
// interface fails a case here that passes in drivers/core.
//
// The access time is the one case the chain cannot keep, and the gap is in what
// the memory file system stores rather than in the mount: a node holds one time,
// the modification time, so the attributes the mount reports carry that same
// time as their access time, and a Stat through the mount hands back a platform
// stat structure holding a modification time in its access time field.
// [ufsdriversTesting.Args.NoAccessTime] says what the chain does not keep ahead
// of the case that would otherwise read it back as a time it refused to hold.
func TestMemoryFuseOnLocalFSDriver(t *testing.T) {
	t.Parallel()
	fsys := newMemFS(t)

	mountRootDir := testMount(t, fsys)

	ufsdriversTesting.FS(t, ufsdriversTesting.Args{NoAccessTime: true}, func(t *testing.T) types.SimpleFS {
		testDir, err := os.MkdirTemp(mountRootDir, "drivertest")
		if err != nil {
			t.Fatalf("cannot create temp dir in mount, %q, %s", mountRootDir, err)
		}

		localFsys, err := ufs.New(t.Context(), testDir)
		if err != nil {
			t.Fatalf("cannot create localFS %q, %s", testDir, err)
		}
		return localFsys
	})
}
