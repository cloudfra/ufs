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

	"github.com/cloudfra/ufs/drivers/grpcfs"
	"github.com/cloudfra/ufs/drivers/types"
)

// TestClientCopyFileStaysOnTheServer copies on a served file system with no
// CopyFile of its own, through a client that cannot move content, so the
// emulation must run on the server.
func TestClientCopyFileStaysOnTheServer(t *testing.T) {
	t.Parallel()
	inner := servedFS(t)
	mustWrite(t, inner, "a.txt", "alpha")
	fsys, err := grpcfs.NewWithClient(t.Context(), noContentClient{serve(t, inner)}, servedClientURI())
	if err != nil {
		t.Fatalf("NewWithClient: %v", err)
	}
	t.Cleanup(func() { mustClose(t, fsys) })
	if err := fsys.(types.CopyFileFS).CopyFile("a.txt", "b.txt"); err != nil {
		t.Fatalf("CopyFile(a.txt, b.txt) = %v, want nil", err)
	}
	if got := mustRead(t, inner, "b.txt"); got != "alpha" {
		t.Errorf("b.txt on the server = %q, want %q", got, "alpha")
	}
}
