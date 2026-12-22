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

// TestClientLink makes a hard link through the client on a served file
// system that implements Link, and reads the content through it there.
func TestClientLink(t *testing.T) {
	t.Parallel()
	inner := localServed(t)
	client := clientOver(t, inner)
	mustWrite(t, client, "a.txt", "alpha")
	if err := client.(types.LinkFS).Link("a.txt", "hard.txt"); err != nil {
		t.Fatalf("Link(a.txt, hard.txt) = %v, want nil", err)
	}
	if got := mustRead(t, inner, "hard.txt"); got != "alpha" {
		t.Errorf("hard.txt on the server = %q, want %q", got, "alpha")
	}
}
