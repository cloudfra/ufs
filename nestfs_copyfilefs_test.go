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
	"errors"
	"io/fs"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
)

// TestNestFSCopyFile checks that CopyFile within one mount reaches the file
// system mounted below the nest, with the name relative to the mount, and is
// refused once the nest is closed.
func TestNestFSCopyFile(t *testing.T) {
	t.Parallel()
	passesThrough(t, func(fsys FS) error { return fsys.(types.CopyFileFS).CopyFile("m/a.txt", "m/c.txt") }, "copy a.txt c.txt")
	refusedWhenClosed(t, func(fsys FS) error { return fsys.(types.CopyFileFS).CopyFile("a", "b") })
}

// TestNestFSCopyAcrossMounts copies a file from one mounted file system to
// another, which no single file system can do natively, and checks the
// content arrives and an existing destination is refused.
func TestNestFSCopyAcrossMounts(t *testing.T) {
	t.Parallel()
	fsys, err := NewFSBuilder("memory://").MountFS("a", mustBaseFS(t, "memory://")).MountFS("b", mustBaseFS(t, "memory://")).Build(t.Context())
	if err != nil {
		t.Fatalf("Build = %v", err)
	}
	t.Cleanup(func() { _ = fsys.Close() }) //nolint:errcheck // the test is about the copy
	if err := fsys.(types.WriteFileFS).WriteFile("a/src.txt", []byte("across"), 0o644); err != nil {
		t.Fatal(err)
	}
	copier := fsys.(types.CopyFileFS)
	if err := copier.CopyFile("a/src.txt", "b/dst.txt"); err != nil {
		t.Fatalf("CopyFile across mounts = %v, want nil", err)
	}
	if got, err := fsys.ReadFile("b/dst.txt"); err != nil || string(got) != "across" {
		t.Errorf("b/dst.txt = %q, %v, want %q", got, err, "across")
	}
	if err := copier.CopyFile("a/src.txt", "b/dst.txt"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("CopyFile onto an existing file across mounts = %v, want fs.ErrExist", err)
	}
	if err := copier.CopyFile("a/missing", "b/other.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("CopyFile of a missing file across mounts = %v, want fs.ErrNotExist", err)
	}
}
