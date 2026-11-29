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
	"errors"
	"io/fs"
	"os"
	"testing"

	"github.com/cloudfra/ufs/drivers/grpcfs"
	"github.com/cloudfra/ufs/drivers/types"
)

// TestClientRenameStaysOnTheServer renames on a served file system through a
// client that cannot move content, so the move must happen on the server,
// and checks the error shape of a rename that fails.
func TestClientRenameStaysOnTheServer(t *testing.T) {
	t.Parallel()
	inner := servedFS(t)
	mustWrite(t, inner, "a.txt", "alpha")
	fsys, err := grpcfs.NewWithClient(t.Context(), noContentClient{serve(t, inner)}, servedClientURI())
	if err != nil {
		t.Fatalf("NewWithClient: %v", err)
	}
	t.Cleanup(func() { mustClose(t, fsys) })
	renamer := fsys.(types.RenameFS)
	if err := renamer.Rename("a.txt", "moved.txt"); err != nil {
		t.Fatalf("Rename(a.txt, moved.txt) = %v, want nil", err)
	}
	if got := mustRead(t, inner, "moved.txt"); got != "alpha" {
		t.Errorf("moved.txt on the server = %q, want %q", got, "alpha")
	}
	if _, err := inner.Stat("a.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Stat(a.txt) after the rename = %v, want fs.ErrNotExist", err)
	}
	var linkErr *os.LinkError
	if err := renamer.Rename("missing", "elsewhere"); !errors.As(err, &linkErr) || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Rename(missing, elsewhere) = %v, want an *os.LinkError wrapping fs.ErrNotExist", err)
	}
}
