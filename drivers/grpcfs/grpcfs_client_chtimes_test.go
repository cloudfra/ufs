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
	"time"

	"github.com/cloudfra/ufs/drivers/types"
)

// TestClientChtimes sets a modification time through the client, leaving the
// access time unset, and checks it on the served file system.
func TestClientChtimes(t *testing.T) {
	t.Parallel()
	inner := localServed(t)
	client := clientOver(t, inner)
	mustWrite(t, client, "a.txt", "alpha")
	mtime := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := client.(types.ChtimesFS).Chtimes("a.txt", time.Time{}, mtime); err != nil {
		t.Fatalf("Chtimes(a.txt) = %v, want nil", err)
	}
	if info, err := inner.Stat("a.txt"); err != nil || !info.ModTime().Equal(mtime) {
		t.Errorf("mtime of a.txt on the server = %v, %v, want %v", info.ModTime(), err, mtime)
	}
}
