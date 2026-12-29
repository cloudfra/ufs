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

package archive

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/cloudfra/ufs/internal/ufserrors"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// writablePathTestCases pairs names with whether Create can write their
// format. The readable-only formats (.7z, .rar) and bare compressors (.gz)
// are not writable.
var writablePathTestCases = []struct {
	input string
	want  bool
}{
	{input: "", want: false},
	{input: "abc", want: false},
	{input: "ok.tar", want: true},
	{input: "ok.tar.gz", want: true},
	{input: "ok.tar.bz2", want: true},
	{input: "ok.tar.xz", want: true},
	{input: "ok.tar.lz4", want: true},
	{input: "ok.tar.br", want: true},
	{input: "ok.tar.zst", want: true},
	{input: "ok.zip", want: true},
	{input: "ok.ZIP", want: true},
	{input: "ok.tar.lzma", want: false},
	{input: "ok.7z", want: false},
	{input: "ok.rar", want: false},
	{input: "ok.gz", want: false},
}

func TestIsWritablePath(t *testing.T) {
	t.Parallel()
	for _, tc := range writablePathTestCases {
		t.Run(tc.input, func(t *testing.T) {
			t.Parallel()
			if got := IsWritablePath(tc.input); got != tc.want {
				t.Errorf("IsWritablePath(%q) = %t, want %t", tc.input, got, tc.want)
			}
		})
	}
}

// createRoundTripTree holds the entries of makeTree by name: the contents of
// a file, empty for a directory or a symlink.
type createRoundTripTree map[string]string

// makeTree builds a small directory tree for the creation round trips: one
// file at the root, one in a subdirectory, an empty directory and, on
// platforms that allow it, a symlink to the root file.
func makeTree(t *testing.T) (string, createRoundTripTree) {
	t.Helper()
	dir := t.TempDir()
	tree := createRoundTripTree{}
	writeTreeFile(t, dir, "a.txt", "hello")
	writeTreeFile(t, dir, filepath.Join("dir", "b.txt"), "world")
	if err := os.Mkdir(filepath.Join(dir, "emptydir"), 0o750); err != nil {
		t.Fatalf("cannot make emptydir, %v", err)
	}
	tree["a.txt"] = "hello"
	tree["dir"] = ""
	tree["dir/b.txt"] = "world"
	tree["emptydir"] = ""
	if runtime.GOOS != "windows" {
		if err := os.Symlink("a.txt", filepath.Join(dir, "sym")); err != nil {
			t.Fatalf("cannot symlink sym to a.txt, %v", err)
		}
		tree["sym"] = ""
	}
	return dir, tree
}

// writeTreeFile writes contents to name under dir, making parent directories.
func writeTreeFile(t *testing.T, dir, name, contents string) {
	t.Helper()
	full := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatalf("cannot make directory for %s, %v", name, err)
	}
	if err := os.WriteFile(full, []byte(contents), 0o600); err != nil {
		t.Fatalf("cannot write %s, %v", name, err)
	}
}

func TestCreateRoundTrip(t *testing.T) {
	t.Parallel()
	srcDir, want := makeTree(t)
	exts := []string{".tar", ".tar.gz", ".tar.bz2", ".tar.xz", ".tar.lz4", ".tar.br", ".tar.zst", ".zip"}
	for _, ext := range exts {
		t.Run(ext, func(t *testing.T) {
			t.Parallel()
			name := filepath.Join(t.TempDir(), "out"+ext)
			file, err := os.Create(filepath.Clean(name))
			if err != nil {
				t.Fatalf("cannot create %s, %v", name, err)
			}
			if err := Create(t.Context(), name, srcDir, file); err != nil {
				t.Fatalf("Create(%q) failed, %v, %v", name, err, file.Close())
			}
			if err := file.Close(); err != nil {
				t.Fatalf("cannot close %s, %v", name, err)
			}
			got := readArchiveTree(t, name)
			compareArchiveTrees(t, want, got)
		})
	}
}

// TestCreateSymlinkMode asserts the archive stores the symlink itself rather
// than its target's contents, so reading it back reports a symlink.
func TestCreateSymlinkMode(t *testing.T) {
	t.Parallel()
	ufsTesting.SkipTestOnWindows(t)
	srcDir, _ := makeTree(t)
	name := filepath.Join(t.TempDir(), "out.tar")
	file, err := os.Create(filepath.Clean(name))
	if err != nil {
		t.Fatalf("cannot create %s, %v", name, err)
	}
	if err := Create(t.Context(), name, srcDir, file); err != nil {
		t.Fatalf("Create(%q) failed, %v, %v", name, err, file.Close())
	}
	if err := file.Close(); err != nil {
		t.Fatalf("cannot close %s, %v", name, err)
	}
	fsys, err := New(t.Context(), name)
	if err != nil {
		t.Fatalf("cannot open created archive %s, %v", name, err)
	}
	defer func() {
		if err := fsys.Close(); err != nil {
			t.Errorf("cannot close archive, %v", err)
		}
	}()
	info, err := fs.Stat(fsys, "sym")
	if err != nil {
		t.Fatalf("cannot stat sym, %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("sym mode = %v, want a symlink", info.Mode())
	}
}

func TestCreateEmpty(t *testing.T) {
	t.Parallel()
	exts := []string{".tar", ".tar.gz", ".zip"}
	for _, ext := range exts {
		t.Run(ext, func(t *testing.T) {
			t.Parallel()
			name := filepath.Join(t.TempDir(), "out"+ext)
			file, err := os.Create(filepath.Clean(name))
			if err != nil {
				t.Fatalf("cannot create %s, %v", name, err)
			}
			if err := Create(t.Context(), name, t.TempDir(), file); err != nil {
				t.Fatalf("Create(%q) of an empty directory failed, %v, %v", name, err, file.Close())
			}
			if err := file.Close(); err != nil {
				t.Fatalf("cannot close %s, %v", name, err)
			}
			if got := readArchiveTree(t, name); len(got) != 0 {
				t.Errorf("empty archive %s holds %v, want no entries", name, got)
			}
		})
	}
}

func TestCreateUnsupported(t *testing.T) {
	t.Parallel()
	for _, ext := range []string{".7z", ".rar", ".gz"} {
		t.Run(ext, func(t *testing.T) {
			t.Parallel()
			name := filepath.Join(t.TempDir(), "out"+ext)
			if err := Create(t.Context(), name, t.TempDir(), io.Discard); err == nil {
				t.Errorf("Create(%q) succeeded, want an error", name)
			}
		})
	}
}

// TestCreateMissingDir asserts that an absent source directory is reported
// instead of producing an archive.
func TestCreateMissingDir(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "out.tar")
	file, err := os.Create(filepath.Clean(name))
	if err != nil {
		t.Fatalf("cannot create %s, %v", name, err)
	}
	if err := Create(t.Context(), name, filepath.Join(t.TempDir(), "absent"), file); err == nil {
		t.Error("Create with an absent directory succeeded, want an error")
	}
	if err := file.Close(); err != nil {
		t.Errorf("cannot close %s, %v", name, err)
	}
}

// readArchiveTree opens the archive at name and returns its entries by path:
// the contents of a file, empty for a directory or a symlink.
func readArchiveTree(t *testing.T, name string) createRoundTripTree {
	t.Helper()
	fsys, err := New(t.Context(), name)
	if err != nil {
		t.Fatalf("cannot open created archive %s, %v", name, err)
	}
	defer func() {
		if err := fsys.Close(); err != nil {
			t.Errorf("cannot close archive, %v", err)
		}
	}()
	tree := createRoundTripTree{}
	err = fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		if d.IsDir() {
			tree[path] = ""
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			tree[path] = ""
			return nil
		}
		file, err := fsys.Open(path)
		if err != nil {
			return err
		}
		contents, err := io.ReadAll(file)
		if closeErr := file.Close(); closeErr != nil {
			return ufserrors.Join(err, closeErr)
		}
		if err != nil {
			return err
		}
		tree[path] = string(contents)
		return nil
	})
	if err != nil {
		t.Fatalf("cannot walk created archive %s, %v", name, err)
	}
	return tree
}

// compareArchiveTrees reports an entry that is missing, extra, or whose
// contents differ.
func compareArchiveTrees(t *testing.T, want, got createRoundTripTree) {
	t.Helper()
	for name, contents := range want {
		gotContents, ok := got[name]
		if !ok {
			t.Errorf("archive is missing %q", name)
			continue
		}
		if gotContents != contents {
			t.Errorf("archive entry %q holds %q, want %q", name, gotContents, contents)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("archive holds unexpected entry %q", name)
		}
	}
}
