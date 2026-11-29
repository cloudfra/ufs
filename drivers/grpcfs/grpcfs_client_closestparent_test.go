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

// TestClientClosestParent asks for the closest existing level above a name
// several levels deeper than anything there, in one call.
func TestClientClosestParent(t *testing.T) {
	t.Parallel()
	inner := localServed(t)
	client := clientOver(t, inner)
	if err := client.MkdirAll("dir", 0o755); err != nil {
		t.Fatal(err)
	}
	parent, isDir, err := client.(types.ClosestParentFS).ClosestParent("dir/x/y/z")
	if err != nil || parent != "dir" || !isDir {
		t.Errorf("ClosestParent(dir/x/y/z) = %q, %v, %v, want dir, true, nil", parent, isDir, err)
	}
}
