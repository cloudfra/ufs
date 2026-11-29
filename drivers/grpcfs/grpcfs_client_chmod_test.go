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
	"runtime"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
)

// TestClientChmod changes a mode through the client on a served file system
// that implements Chmod, and checks it there.
func TestClientChmod(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows keeps only the read-only bit of a mode")
	}
	inner := localServed(t)
	client := clientOver(t, inner)
	mustWrite(t, client, "a.txt", "alpha")
	if err := client.(types.ChmodFS).Chmod("a.txt", 0o600); err != nil {
		t.Fatalf("Chmod(a.txt, 0600) = %v, want nil", err)
	}
	if info, err := inner.Stat("a.txt"); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode of a.txt on the server = %v, %v, want 0600", info.Mode().Perm(), err)
	}
}

// TestClientChmodUnsupported checks that a served file system without Chmod
// is reported as errors.ErrUnsupported in a *fs.PathError.
func TestClientChmodUnsupported(t *testing.T) {
	t.Parallel()
	client := clientOver(t, servedFS(t))
	mustWrite(t, client, "a.txt", "alpha")
	wantUnsupported(t, "Chmod", client.(types.ChmodFS).Chmod("a.txt", 0o600))
}

// wantUnsupported checks that err says the served file system cannot do op at
// all, which is how a caller tells "not here" from "failed".
func wantUnsupported(t *testing.T, op string, err error) {
	t.Helper()
	var pathErr *fs.PathError
	if !errors.Is(err, errors.ErrUnsupported) || !errors.As(err, &pathErr) {
		t.Errorf("%s on a served file system without it = %v, want a *fs.PathError wrapping errors.ErrUnsupported", op, err)
	}
}
