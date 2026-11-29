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

package ufs

import (
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
)

// TestNestFSSymlink checks that Symlink, with its target stored as given,
// reaches the file system mounted below the nest, with the name relative to the
// mount, and is refused once the nest is closed.
func TestNestFSSymlink(t *testing.T) {
	t.Parallel()
	passesThrough(t, func(fsys FS) error { return fsys.(types.SymlinkFS).Symlink("../target", "m/dir/l") }, "symlink ../target dir/l")
	refusedWhenClosed(t, func(fsys FS) error { return fsys.(types.SymlinkFS).Symlink("t", "a") })
}
