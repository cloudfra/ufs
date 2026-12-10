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
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/pathutil"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// TestNestFSClosestParent checks the walk above a name in a nest with no
// mounts, where the file system below answers every level.
func TestNestFSClosestParent(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	ufsTesting.Must(t, fsys.MkdirAll("dir", 0o755))
	writeTestFile(t, fsys, "dir/file.txt", []byte("here"))

	testCases := []struct {
		name    string
		want    string
		wantDir bool
	}{
		{name: "dir/file.txt", want: "dir/file.txt", wantDir: false},
		{name: "dir/missing", want: "dir", wantDir: true},
		{name: "dir/missing/deeper", want: "dir", wantDir: true},
		{name: "dir/file.txt/below-a-file", want: "dir/file.txt", wantDir: false},
		{name: "missing/deeper", want: pathutil.CwdPath, wantDir: true},
	}
	closest := fsys.(types.ClosestParentFS)
	for _, tc := range testCases {
		got, gotDir, err := closest.ClosestParent(tc.name)
		if err != nil {
			t.Errorf("ClosestParent(%q) = %v, want %q", tc.name, err, tc.want)
			continue
		}
		if got != tc.want || gotDir != tc.wantDir {
			t.Errorf("ClosestParent(%q) = (%q, %t), want (%q, %t)", tc.name, got, gotDir, tc.want, tc.wantDir)
		}
	}

	if _, _, err := closest.ClosestParent(pathutil.CwdPath); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("ClosestParent(.) = %v, want fs.ErrInvalid", err)
	}
	if _, _, err := closest.ClosestParent("/abs"); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("ClosestParent(/abs) = %v, want fs.ErrInvalid", err)
	}
	refusedWhenClosed(t, func(fsys FS) error {
		_, _, err := fsys.(types.ClosestParentFS).ClosestParent("dir/missing")
		return err
	})
}

// TestNestFSClosestParentMountParent covers the levels that exist only because
// a file system is mounted below them: the base has no "a", but "a/b" is a
// mount, so "a" is a directory here and the walk must stop at it rather than
// carry on to the root that the base does have.
func TestNestFSClosestParentMountParent(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory:?a%2Fb=memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	closest := fsys.(types.ClosestParentFS)

	testCases := []struct {
		name string
		want string
	}{
		{name: "a", want: "a"},
		{name: "a/b", want: "a/b"},
		{name: "a/b/missing/deeper", want: "a/b"},
		{name: "a/missing", want: "a"},
		{name: "missing/other", want: pathutil.CwdPath},
	}
	for _, tc := range testCases {
		got, gotDir, err := closest.ClosestParent(tc.name)
		if err != nil {
			t.Errorf("ClosestParent(%q) = %v, want %q", tc.name, err, tc.want)
			continue
		}
		if got != tc.want || !gotDir {
			t.Errorf("ClosestParent(%q) = (%q, %t), want (%q, true)", tc.name, got, gotDir, tc.want)
		}
	}
}

// TestNestFSClosestParentThroughMount checks that the file system holding the
// name answers the walk, with the name as that file system sees it, and that
// its answer comes back with the mount point in front of it.
func TestNestFSClosestParentThroughMount(t *testing.T) {
	t.Parallel()
	inner := newRecordingFS(t)
	fsys, err := NewFSBuilder("memory://").MountFS("m", inner).Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	ufsTesting.Must(t, fsys.MkdirAll("m/here", 0o755))
	writeTestFile(t, fsys, "m/here/file.txt", []byte("mounted"))

	got, gotDir, err := fsys.(types.ClosestParentFS).ClosestParent("m/here/missing/deeper")
	if err != nil {
		t.Fatalf("ClosestParent(m/here/missing/deeper) = %v", err)
	}
	if got != "m/here" || !gotDir {
		t.Errorf("ClosestParent(m/here/missing/deeper) = (%q, %t), want (\"m/here\", true)", got, gotDir)
	}
	want := []string{"closestparent here/missing/deeper"}
	if got := inner.took(); len(got) != 1 || got[0] != want[0] {
		t.Errorf("the mounted file system received %q, want %q", got, want)
	}
}

// TestNestFSClosestParentMountPoint checks the two ways a mount point answers:
// as the name itself, and as the answer when the mounted file system has
// nothing of its own at or above the name.
func TestNestFSClosestParentMountPoint(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory:?m=memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	closest := fsys.(types.ClosestParentFS)

	for _, name := range []string{"m", "m/missing", "m/missing/deeper"} {
		got, gotDir, err := closest.ClosestParent(name)
		if err != nil {
			t.Errorf("ClosestParent(%q) = %v, want \"m\"", name, err)
			continue
		}
		if got != "m" || !gotDir {
			t.Errorf("ClosestParent(%q) = (%q, %t), want (\"m\", true)", name, got, gotDir)
		}
	}
}

// missingRootFS is a file system whose root cannot be found, which is how a
// mount whose backing store is gone looks from the nest above it.
type missingRootFS struct {
	types.WriteFS
}

func (m *missingRootFS) Stat(string) (fs.FileInfo, error) {
	return nil, &fs.PathError{Op: string(types.OpStat), Path: pathutil.CwdPath, Err: fs.ErrNotExist}
}

// TestNestFSClosestParentDeadMount walks above a mount whose file system has
// nothing even at its own root. The mount point is not a node of this file
// system then, so the answer is above it, in the levels this nest holds, and
// the other mounts of the nest still make their own parents directories.
func TestNestFSClosestParentDeadMount(t *testing.T) {
	t.Parallel()
	base, err := newBaseFS(t.Context(), "memory:")
	if err != nil {
		t.Fatal(err)
	}
	fsys, err := NewFSBuilder("memory://").Mount("a/c", "memory:").
		MountFS("m", &missingRootFS{base}).Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	closest := fsys.(types.ClosestParentFS)

	got, gotDir, err := closest.ClosestParent("m/deeper")
	if err != nil {
		t.Fatalf("ClosestParent(m/deeper) = %v, want %q", err, pathutil.CwdPath)
	}
	if got != pathutil.CwdPath || !gotDir {
		t.Errorf("ClosestParent(m/deeper) = (%q, %t), want (%q, true)", got, gotDir, pathutil.CwdPath)
	}

	got, gotDir, err = closest.ClosestParent("a/c/deeper")
	if err != nil {
		t.Fatalf("ClosestParent(a/c/deeper) = %v, want \"a/c\"", err)
	}
	if got != "a/c" || !gotDir {
		t.Errorf("ClosestParent(a/c/deeper) = (%q, %t), want (\"a/c\", true)", got, gotDir)
	}
}

// TestNestFSClosestParentClosedMount checks that a mount that can no longer
// answer is reported as such: only a level known to be missing moves the walk
// above the mount point, so a mount that cannot answer is an error rather than
// a hole in the file system.
func TestNestFSClosestParentClosedMount(t *testing.T) {
	t.Parallel()
	mounted, err := newBaseFS(t.Context(), "memory:")
	if err != nil {
		t.Fatal(err)
	}
	fsys, err := NewFSBuilder("memory://").MountFS("m", mounted).Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	if err := mounted.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := fsys.(types.ClosestParentFS).ClosestParent("m/missing"); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("ClosestParent(m/missing) through a closed mount = %v, want fs.ErrClosed", err)
	}
}

// TestNestFSClosestParentArchive answers inside the content directory of an
// archive the nest mounted, where every level of the name is reached through
// the archive and the answer has to keep the .d directory in front of it.
func TestNestFSClosestParentArchive(t *testing.T) {
	t.Parallel()
	var content bytes.Buffer
	zw := zip.NewWriter(&content)
	w, err := zw.Create("inner/file.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("inside")); err != nil {
		t.Fatal(err)
	}
	ufsTesting.Must(t, zw.Close())

	fsys, err := New(t.Context(), "memory://")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	writeTestFile(t, fsys, "data.zip", content.Bytes())
	closest := fsys.(types.ClosestParentFS)

	testCases := []struct {
		name string
		want string
	}{
		{name: "data.zip.d", want: "data.zip.d"},
		{name: "data.zip.d/inner", want: "data.zip.d/inner"},
		{name: "data.zip.d/inner/missing", want: "data.zip.d/inner"},
		{name: "data.zip.d/missing/deeper", want: "data.zip.d"},
	}
	for _, tc := range testCases {
		got, gotDir, err := closest.ClosestParent(tc.name)
		if err != nil {
			t.Errorf("ClosestParent(%q) = %v, want %q", tc.name, err, tc.want)
			continue
		}
		if got != tc.want || !gotDir {
			t.Errorf("ClosestParent(%q) = (%q, %t), want (%q, true)", tc.name, got, gotDir, tc.want)
		}
	}

	// The archive is a file to the file system below the nest, so only its
	// content directory reaches inside it: the closest node above a name
	// spelled through the archive is the archive file itself.
	got, gotDir, err := closest.ClosestParent("data.zip/inner/missing")
	if err != nil {
		t.Fatalf("ClosestParent(data.zip/inner/missing) = %v, want \"data.zip\"", err)
	}
	if got != "data.zip" || gotDir {
		t.Errorf("ClosestParent(data.zip/inner/missing) = (%q, %t), want (\"data.zip\", false)", got, gotDir)
	}
}

// TestNestFSClosestParentMountBelowBaseLevel answers a name under a mount whose
// parent the file system below the nest does have: the mount is the closer
// node, so the walk must not stop at the directory the base reports.
func TestNestFSClosestParentMountBelowBaseLevel(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory:?deep%2Flevel=memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	ufsTesting.Must(t, fsys.MkdirAll("deep", 0o755))
	writeTestFile(t, fsys, "deep/other.txt", []byte("base"))

	got, gotDir, err := fsys.(types.ClosestParentFS).ClosestParent("deep/level/missing/deeper")
	if err != nil {
		t.Fatalf("ClosestParent(deep/level/missing/deeper) = %v", err)
	}
	if got != "deep/level" || !gotDir {
		t.Errorf("ClosestParent(deep/level/missing/deeper) = (%q, %t), want (\"deep/level\", true)", got, gotDir)
	}
}

// TestNestFSClosestParentMountedLocalFS runs the walk in a local file system
// mounted into the nest, which is the file system that has the levels the name
// is missing, and checks the answer keeps the mount point in front of it.
func TestNestFSClosestParentMountedLocalFS(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ufsTesting.Must(t, osutil.MkdirAll(filepath.Join(dir, "here")))
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "here/file.txt"), []byte("local")))
	fsys, err := NewFSBuilder("memory://").MountFS("m", mustBaseFS(t, dir)).Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	got, gotDir, err := fsys.(types.ClosestParentFS).ClosestParent("m/here/missing")
	if err != nil {
		t.Fatalf("ClosestParent(m/here/missing) = %v", err)
	}
	if got != "m/here" || !gotDir {
		t.Errorf("ClosestParent(m/here/missing) = (%q, %t), want (\"m/here\", true)", got, gotDir)
	}
}
