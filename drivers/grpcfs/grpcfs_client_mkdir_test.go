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

package grpcfs_test

import (
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
)

// TestClientMkdir creates one directory through the client and checks it on
// the served file system, and that a directory whose parent is missing is
// refused rather than created with its parents.
func TestClientMkdir(t *testing.T) {
	t.Parallel()
	inner := localServed(t)
	client := clientOver(t, inner).(types.MkdirFS)
	if err := client.Mkdir("dir", 0o755); err != nil {
		t.Fatalf("Mkdir(dir) = %v, want nil", err)
	}
	if info, err := inner.Stat("dir"); err != nil || !info.IsDir() {
		t.Errorf("Stat(dir) on the server = %v, %v, want a directory", info, err)
	}
	if err := client.Mkdir("none/dir", 0o755); err == nil {
		t.Error("Mkdir(none/dir) with no parent = nil, want an error")
	}
}
