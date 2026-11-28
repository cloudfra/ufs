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

package host

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

func TestPlaceholderFiles(t *testing.T) {
	t.Parallel()
	var files placeholderFiles
	ids := map[string]uint64{}
	for _, p := range []string{"a.txt", "dir/f.txt", "dir/sub/g.txt", "dirx/h.txt", "gone/x.txt", "gonex.txt"} {
		ids[p] = files.add(p)
	}
	if _, ok := files.path(0); ok {
		t.Error("path(0) is known, want zero never to be an ID")
	}
	files.rename("a.txt", "b.txt")
	files.rename("dir", "moved")
	files.remove("gone")

	for orig, want := range map[string]string{
		"a.txt":         "b.txt",
		"dir/f.txt":     "moved/f.txt",
		"dir/sub/g.txt": "moved/sub/g.txt",
		"dirx/h.txt":    "dirx/h.txt",
		"gonex.txt":     "gonex.txt",
	} {
		if got, ok := files.path(ids[orig]); !ok || got != want {
			t.Errorf("path(ID of %q) = %q, %t, want %q", orig, got, ok, want)
		}
	}
	if got, ok := files.path(ids["gone/x.txt"]); ok {
		t.Errorf("path(ID of removed gone/x.txt) = %q, want unknown", got)
	}
}

func TestCutTree(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		p, root, rest string
		ok            bool
	}{
		{"a", "a", "", true},
		{"a/b", "a", "/b", true},
		{"a/b/c", "a/b", "/c", true},
		{"ab", "a", "", false},
		{"a", "a/b", "", false},
		{"b/a", "a", "", false},
	} {
		if rest, ok := cutTree(tc.p, tc.root); rest != tc.rest || ok != tc.ok {
			t.Errorf("cutTree(%q, %q) = %q, %t, want %q, %t", tc.p, tc.root, rest, ok, tc.rest, tc.ok)
		}
	}
}

func newMemFS(t *testing.T) types.WriteFS {
	t.Helper()
	fsys, err := ufs.New(t.Context(), "memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(validateClose(t, fsys))
	return fsys
}

func TestWriteBack(t *testing.T) {
	t.Parallel()
	fsys := newMemFS(t)
	if err := writeFile(fsys, "f.txt", "a much longer old content"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"f.txt", "new.txt"} {
		if err := writeBack(fsys, name, strings.NewReader("new")); err != nil {
			t.Fatalf("writeBack(%q) = %v", name, err)
		}
		if data, err := fs.ReadFile(fsys, name); err != nil || string(data) != "new" {
			t.Errorf("ReadFile(%q) = %q, %v, want %q", name, data, err, "new")
		}
	}
}

func TestCreateInBacking(t *testing.T) {
	t.Parallel()
	fsys := newMemFS(t)
	if err := writeFile(fsys, "f.txt", "old"); err != nil {
		t.Fatal(err)
	}
	if err := createInBacking(fsys, "dir", true); err != nil {
		t.Fatalf("createInBacking(dir) = %v", err)
	}
	if fi, err := fsys.Stat("dir"); err != nil || !fi.IsDir() {
		t.Errorf("Stat(dir) = %v, %v, want a directory", fi, err)
	}
	// An existing directory is left as it is.
	if err := createInBacking(fsys, "dir", true); err != nil {
		t.Errorf("createInBacking(dir) again = %v", err)
	}
	// A new file, and an overwritten one, are empty until written back.
	for _, name := range []string{"dir/new.txt", "f.txt"} {
		if err := createInBacking(fsys, name, false); err != nil {
			t.Fatalf("createInBacking(%q) = %v", name, err)
		}
		if data, err := fs.ReadFile(fsys, name); err != nil || len(data) != 0 {
			t.Errorf("ReadFile(%q) = %q, %v, want empty", name, data, err)
		}
	}
	// A directory is only made one level deep, as on the host.
	if err := createInBacking(fsys, "no/such/dir", true); err == nil {
		t.Error("createInBacking(no/such/dir) = nil, want an error for the missing parent")
	}
}

func TestRemoveFromBacking(t *testing.T) {
	t.Parallel()
	fsys := newMemFS(t)
	if err := fsys.MkdirAll("full", fs.ModePerm); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(fsys, "full/f.txt", "f"); err != nil {
		t.Fatal(err)
	}
	if err := removeFromBacking(fsys, "full"); !errors.Is(err, ufserrors.ErrDirNotEmpty) {
		t.Errorf("removeFromBacking(full) = %v, want %v", err, ufserrors.ErrDirNotEmpty)
	}
	for _, name := range []string{"full/f.txt", "full", "only-on-host.txt"} {
		if err := removeFromBacking(fsys, name); err != nil {
			t.Errorf("removeFromBacking(%q) = %v", name, err)
		}
	}
	if _, err := fsys.Stat("full"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Stat(full) = %v, want %v", err, fs.ErrNotExist)
	}
}

func TestProjectedInfo(t *testing.T) {
	t.Parallel()
	srcDir := t.TempDir()
	if err := osutil.MkdirAll(filepath.Join(srcDir, "dir")); err != nil {
		t.Fatal(err)
	}
	if err := osutil.WriteFile(filepath.Join(srcDir, "f.txt"), []byte("12345")); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"dirlink": "dir", "filelink": "f.txt", "dangling": "missing"} {
		if err := os.Symlink(target, filepath.Join(srcDir, link)); err != nil {
			t.Skipf("cannot create symlinks here: %v", err)
		}
	}
	fsys, err := ufs.New(t.Context(), srcDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(validateClose(t, fsys))

	entries, err := fsys.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Name()] = true
		info, err := projectedInfo(fsys, ".", e)
		switch e.Name() {
		case "dangling":
			if !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("projectedInfo(dangling) = %v, %v, want %v", info, err, fs.ErrNotExist)
			}
		case "dir", "dirlink":
			if err != nil || !info.IsDir() {
				t.Errorf("projectedInfo(%s) = %v, %v, want a directory", e.Name(), info, err)
			}
		case "f.txt", "filelink":
			if err != nil || info.IsDir() || info.Size() != 5 {
				t.Errorf("projectedInfo(%s) = %v, %v, want a 5 byte file", e.Name(), info, err)
			}
		}
	}
	if len(seen) != 5 {
		t.Errorf("ReadDir(.) = %v, want the five entries", seen)
	}
}

func TestHresultFromWin32(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ code, want uint32 }{
		{0, 0},
		{2, 0x80070002},          // ERROR_FILE_NOT_FOUND
		{145, 0x80070091},        // ERROR_DIR_NOT_EMPTY
		{0x80004005, 0x80004005}, // E_FAIL is already an HRESULT
	} {
		if got := hresultFromWin32(tc.code); got != tc.want {
			t.Errorf("hresultFromWin32(%d) = %#x, want %#x", tc.code, got, tc.want)
		}
	}
}
