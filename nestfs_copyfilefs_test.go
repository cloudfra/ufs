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
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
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
	assertNotExist(t, fsys, "b/other.txt")
}

// TestNestFSCopyFileWithinMount checks a copy made inside one mounted file
// system, which keeps the source and refuses an existing destination.
func TestNestFSCopyFileWithinMount(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?one=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	ufsTesting.Must(t, fsys.MkdirAll("one/dir", fs.ModePerm))
	writeTestFile(t, fsys, "one/f.txt", []byte("f"))
	writeTestFile(t, fsys, "one/dir/that.txt", []byte("that"))

	if err := ops.Copy(fsys, "one/f.txt", fsys, "one/dir/copy.txt"); err != nil {
		t.Fatalf("Copy(one/f.txt, one/dir/copy.txt) = %v, want nil", err)
	}
	assertFileContent(t, fsys, "one/dir/copy.txt", "f")
	assertFileContent(t, fsys, "one/f.txt", "f")

	if err := ops.Copy(fsys, "one/f.txt", fsys, "one/dir/that.txt"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("Copy(one/f.txt, one/dir/that.txt) = %v, want %v", err, fs.ErrExist)
	}
	assertFileContent(t, fsys, "one/dir/that.txt", "that")
}

// TestNestFSCopyFileMountPoints checks that a copy refuses a mount point and a
// path that is a directory in the nest only because a mount is below it.
func TestNestFSCopyFileMountPoints(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?mnt/one=memory://&other=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "x.txt", []byte("x"))
	writeTestFile(t, fsys, "mnt/one/f.txt", []byte("f"))

	tests := []struct {
		srcPath, dstPath string
		wantErr          error
	}{
		{srcPath: "mnt/one", dstPath: "y.txt", wantErr: fs.ErrPermission},
		{srcPath: "mnt", dstPath: "y.txt", wantErr: fs.ErrPermission},
		{srcPath: "x.txt", dstPath: "mnt/one", wantErr: fs.ErrPermission},
		{srcPath: "x.txt", dstPath: "mnt", wantErr: fs.ErrExist},
		{srcPath: "x.txt", dstPath: "other", wantErr: fs.ErrPermission},
	}
	for _, tc := range tests {
		if err := ops.Copy(fsys, tc.srcPath, fsys, tc.dstPath); !errors.Is(err, tc.wantErr) {
			t.Errorf("Copy(%q, %q) = %v, want %v", tc.srcPath, tc.dstPath, err, tc.wantErr)
		}
	}
	assertFileContent(t, fsys, "x.txt", "x")
	assertFileContent(t, fsys, "mnt/one/f.txt", "f")
	assertNotExist(t, fsys, "y.txt")
}

// TestNestFSCopyFileNestedMount checks a copy whose path passes through a
// nestFS mounted as a file system, which has mounts of its own.
func TestNestFSCopyFileNestedMount(t *testing.T) {
	t.Parallel()
	inner, err := New(t.Context(), "memory://?n=memory://&d/deep=memory://")
	ufsTesting.Must(t, err)
	other := mustBaseFS(t, "memory://")
	fsys, err := NewFSBuilder("memory://").MountFS("m", inner).MountFS("other", other).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	writeTestFile(t, fsys, "m/x.txt", []byte("x"))

	if err := ops.Copy(fsys, "m/x.txt", fsys, "m/n/copy.txt"); err != nil {
		t.Fatalf("Copy(m/x.txt, m/n/copy.txt) = %v, want nil", err)
	}
	assertFileContent(t, inner, "n/copy.txt", "x")
	assertFileContent(t, fsys, "m/x.txt", "x")

	failures := []struct {
		srcPath, dstPath string
		wantErr          error
	}{
		{srcPath: "m/x.txt", dstPath: "m/n", wantErr: fs.ErrPermission},
		{srcPath: "m/x.txt", dstPath: "m/d", wantErr: fs.ErrExist},
		{srcPath: "m/n", dstPath: "other/x.txt", wantErr: fs.ErrPermission},
		{srcPath: "m/d", dstPath: "other/x.txt", wantErr: fs.ErrPermission},
	}
	for _, tc := range failures {
		if err := ops.Copy(fsys, tc.srcPath, fsys, tc.dstPath); !errors.Is(err, tc.wantErr) {
			t.Errorf("Copy(%q, %q) = %v, want %v", tc.srcPath, tc.dstPath, err, tc.wantErr)
		}
	}
	assertNotExist(t, other, "x.txt")
}

// TestNestFSCopyFileArchive checks that a copy onto an archive file whose
// content is still mounted from a removed archive remounts that content, that
// the content itself cannot be written to, and that an archive cannot hide a
// content directory that is already used.
func TestNestFSCopyFileArchive(t *testing.T) {
	t.Parallel()
	fsys := mustNestFS(t, "memory://")
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "a.zip", makeTestZip(t, "in"))
	// Reading the content directory of an archive mounts it.
	assertFileContent(t, fsys, "a.zip.d/in.txt", "in")
	writeTestFile(t, fsys, "b.zip", makeTestZip(t, "other"))
	ufsTesting.Must(t, fsys.RemoveAll("a.zip"))

	if err := ops.Copy(fsys, "b.zip", fsys, "a.zip"); err != nil {
		t.Fatalf("Copy(b.zip, a.zip) = %v, want nil", err)
	}
	assertFileContent(t, fsys, "a.zip.d/in.txt", "other")

	ufsTesting.Must(t, fsys.MkdirAll("y.zip.d", fs.ModePerm))
	writeTestFile(t, fsys, "y.zip.d/keep.txt", []byte("keep"))
	if err := ops.Copy(fsys, "b.zip", fsys, "y.zip"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("Copy(b.zip, y.zip) = %v, want %v", err, fs.ErrExist)
	}
	assertNotExist(t, fsys, "y.zip")
	assertFileContent(t, fsys, "y.zip.d/keep.txt", "keep")

	if err := ops.Copy(fsys, "b.zip", fsys, "a.zip.d/new.txt"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("Copy(b.zip, a.zip.d/new.txt) = %v, want %v", err, fs.ErrPermission)
	}
	assertFileContent(t, fsys, "a.zip.d/in.txt", "other")
}

// TestNestFSCopyFileArchiveMounted checks that an archive file whose content is
// mounted can still be copied: the content directory is a sibling of the file,
// not the file itself, so the mount does not hide what the copy reads.
func TestNestFSCopyFileArchiveMounted(t *testing.T) {
	t.Parallel()
	fsys := mustNestFS(t, "memory://")
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "a.zip", makeTestZip(t, "in"))
	// Reading the content directory of an archive mounts it.
	assertFileContent(t, fsys, "a.zip.d/in.txt", "in")

	if err := ops.Copy(fsys, "a.zip", fsys, "b.zip"); err != nil {
		t.Fatalf("Copy(a.zip, b.zip) = %v, want nil", err)
	}
	assertFileContent(t, fsys, "a.zip.d/in.txt", "in")
	assertFileContent(t, fsys, "b.zip.d/in.txt", "in")
}

// TestNestFSCopyFileFromArchive checks that a copy can read from the content of
// a mounted archive, which is one side of a copy between two file systems.
func TestNestFSCopyFileFromArchive(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?out=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "a.zip", makeTestZip(t, "in"))
	// Reading the content directory of an archive mounts it.
	assertFileContent(t, fsys, "a.zip.d/in.txt", "in")

	if err := ops.Copy(fsys, "a.zip.d/in.txt", fsys, "out/taken.txt"); err != nil {
		t.Fatalf("Copy(a.zip.d/in.txt, out/taken.txt) = %v, want nil", err)
	}
	assertFileContent(t, fsys, "out/taken.txt", "in")
	assertFileContent(t, fsys, "a.zip.d/in.txt", "in")
}
