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

package core

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/archive"
)

// writeArchiveExts are the archive formats the writable mount is tested with,
// one plain, one compressed, and the one format that is not a tar.
var writeArchiveExts = []string{".tar", ".tar.gz", ".zip"}

// seedArchive creates the archive at name holding files, and returns name.
func seedArchive(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	srcDir := t.TempDir()
	for path, contents := range files {
		full := filepath.Join(srcDir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatalf("cannot make directory for %s, %v", path, err)
		}
		if err := os.WriteFile(full, []byte(contents), 0o600); err != nil {
			t.Fatalf("cannot write %s, %v", path, err)
		}
	}
	file, err := os.Create(filepath.Clean(name))
	if err != nil {
		t.Fatalf("cannot create %s, %v", name, err)
	}
	if err := archive.Create(t.Context(), name, srcDir, file); err != nil {
		t.Fatalf("cannot seed archive %s, %v, %v", name, err, file.Close())
	}
	if err := file.Close(); err != nil {
		t.Fatalf("cannot close %s, %v", name, err)
	}
	return name
}

// mustCreateFile writes contents to path in fsys, making parent directories.
func mustCreateFile(t *testing.T, fsys types.WriteFS, path, contents string) {
	t.Helper()
	if err := fsys.MkdirAll(filepath.Dir(path), 0o750); err != nil && filepath.Dir(path) != "." {
		t.Fatalf("cannot mkdir %s, %v", filepath.Dir(path), err)
	}
	file, err := fsys.Create(path)
	if err != nil {
		t.Fatalf("cannot create %s, %v", path, err)
	}
	if _, err := io.WriteString(file, contents); err != nil {
		t.Fatalf("cannot write %s, %v, %v", path, err, file.Close())
	}
	if err := file.Close(); err != nil {
		t.Fatalf("cannot close %s, %v", path, err)
	}
}

// TestWriteArchiveFSCreateNew asserts that mounting an absent archive,
// writing into it and closing creates the archive with what was written.
func TestWriteArchiveFSCreateNew(t *testing.T) {
	t.Parallel()
	for _, ext := range writeArchiveExts {
		t.Run(ext, func(t *testing.T) {
			t.Parallel()
			name := filepath.Join(t.TempDir(), "out"+ext)
			fsys, err := newWriteArchiveFS(t.Context(), name)
			if err != nil {
				t.Fatalf("newWriteArchiveFS(%q) = %v, want nil", name, err)
			}
			mustCreateFile(t, fsys, "a.txt", "hello")
			mustCreateFile(t, fsys, "dir/b.txt", "world")
			if err := fsys.Close(); err != nil {
				t.Fatalf("cannot close writable archive %s, %v", name, err)
			}
			seeded := readArchiveFiles(t, name)
			want := map[string]string{"a.txt": "hello", "dir/b.txt": "world"}
			compareFileMaps(t, seeded, want)
		})
	}
}

// TestWriteArchiveFSModifyExisting asserts that mounting an existing archive,
// adding, changing and removing entries, and closing replaces the archive
// with exactly the edited contents.
func TestWriteArchiveFSModifyExisting(t *testing.T) {
	t.Parallel()
	for _, ext := range writeArchiveExts {
		t.Run(ext, func(t *testing.T) {
			t.Parallel()
			name := seedArchive(t, filepath.Join(t.TempDir(), "seed"+ext), map[string]string{
				"keep.txt":    "keep",
				"drop.txt":    "drop",
				"edit.txt":    "old",
				"dir/one.txt": "one",
			})
			fsys, err := newWriteArchiveFS(t.Context(), name)
			if err != nil {
				t.Fatalf("newWriteArchiveFS(%q) = %v, want nil", name, err)
			}
			contents, err := fs.ReadFile(fsys, "keep.txt")
			if err != nil {
				t.Fatalf("cannot read keep.txt from the mounted archive, %v", err)
			}
			if string(contents) != "keep" {
				t.Errorf("keep.txt holds %q, want %q", contents, "keep")
			}
			mustCreateFile(t, fsys, "edit.txt", "new")
			mustCreateFile(t, fsys, "added.txt", "added")
			if err := fsys.Remove("drop.txt"); err != nil {
				t.Fatalf("cannot remove drop.txt, %v", err)
			}
			if err := fsys.Close(); err != nil {
				t.Fatalf("cannot close writable archive %s, %v", name, err)
			}
			seeded := readArchiveFiles(t, name)
			want := map[string]string{"keep.txt": "keep", "edit.txt": "new", "added.txt": "added", "dir/one.txt": "one"}
			compareFileMaps(t, seeded, want)
		})
	}
}

// TestWriteArchiveFSUntouchedUntilClose asserts the archive file at name is
// only written by Close: an unclosed mount leaves a pre-existing archive
// byte-for-byte unchanged and leaves an absent archive absent.
func TestWriteArchiveFSUntouchedUntilClose(t *testing.T) {
	t.Parallel()
	name := seedArchive(t, filepath.Join(t.TempDir(), "seed.tar"), map[string]string{"a.txt": "original"})
	before, err := os.ReadFile(name) //nolint:gosec // a path this test built from its own temp dir
	if err != nil {
		t.Fatalf("cannot read seeded archive, %v", err)
	}
	fsys, err := newWriteArchiveFS(t.Context(), name)
	if err != nil {
		t.Fatalf("newWriteArchiveFS(%q) = %v, want nil", name, err)
	}
	mustCreateFile(t, fsys, "b.txt", "staged only")
	if after, err := os.ReadFile(name); err != nil { //nolint:gosec // a path this test built from its own temp dir
		t.Fatalf("cannot read archive during mount, %v", err)
	} else if string(after) != string(before) {
		t.Error("archive changed before Close")
	}
	if err := fsys.Close(); err != nil {
		t.Fatalf("cannot close writable archive %s, %v", name, err)
	}
	seeded := readArchiveFiles(t, name)
	compareFileMaps(t, seeded, map[string]string{"a.txt": "original", "b.txt": "staged only"})

	absent := filepath.Join(t.TempDir(), "absent.tar")
	mount, err := newWriteArchiveFS(t.Context(), absent)
	if err != nil {
		t.Fatalf("newWriteArchiveFS(%q) = %v, want nil", absent, err)
	}
	mustCreateFile(t, mount, "only.txt", "staged only")
	if _, err := os.Stat(absent); !os.IsNotExist(err) {
		t.Errorf("the archive exists before Close, stat err = %v, want fs.ErrNotExist", err)
	}
	if err := mount.Close(); err != nil {
		t.Fatalf("cannot close writable archive %s, %v", absent, err)
	}
	if _, err := os.Stat(absent); err != nil {
		t.Errorf("Close did not create the archive, %v", err)
	}
}

// TestWriteArchiveFSUntouchedNoWrites asserts a mount that was only read
// never rewrites its archive: an existing archive keeps its bytes and an
// absent archive stays absent after Close.
func TestWriteArchiveFSUntouchedNoWrites(t *testing.T) {
	t.Parallel()
	name := seedArchive(t, filepath.Join(t.TempDir(), "seed.tar.gz"), map[string]string{"a.txt": "original"})
	before, err := os.ReadFile(name) //nolint:gosec // a path this test built from its own temp dir
	if err != nil {
		t.Fatalf("cannot read seeded archive, %v", err)
	}
	fsys, err := newWriteArchiveFS(t.Context(), name)
	if err != nil {
		t.Fatalf("newWriteArchiveFS(%q) = %v, want nil", name, err)
	}
	if _, err := fs.ReadFile(fsys, "a.txt"); err != nil {
		t.Fatalf("cannot read a.txt from the mount, %v", err)
	}
	if err := fsys.Close(); err != nil {
		t.Fatalf("cannot close writable archive %s, %v", name, err)
	}
	after, err := os.ReadFile(name) //nolint:gosec // a path this test built from its own temp dir
	if err != nil {
		t.Fatalf("cannot read archive after Close, %v", err)
	}
	if string(after) != string(before) {
		t.Error("a clean mount rewrote its archive on Close")
	}

	absent := filepath.Join(t.TempDir(), "absent.zip")
	mount, err := newWriteArchiveFS(t.Context(), absent)
	if err != nil {
		t.Fatalf("newWriteArchiveFS(%q) = %v, want nil", absent, err)
	}
	if _, err := fs.ReadDir(mount, "."); err != nil {
		t.Fatalf("cannot read the root of an empty mount, %v", err)
	}
	if err := mount.Close(); err != nil {
		t.Fatalf("cannot close writable archive %s, %v", absent, err)
	}
	if _, err := os.Stat(absent); !os.IsNotExist(err) {
		t.Errorf("a clean mount of an absent archive created it, stat err = %v, want fs.ErrNotExist", err)
	}
}

// TestNewLocalFSWritableArchiveDispatch asserts the driver entry point sends
// writable formats to the writable mount and keeps formats without a pure-Go
// writer on the read-only archive mount.
func TestNewLocalFSWritableArchiveDispatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		ext  string
		want any
	}{
		{ext: ".zip", want: (*writeArchiveFS)(nil)},
		{ext: ".tar.gz", want: (*writeArchiveFS)(nil)},
		{ext: ".7z", want: (*archiveFS)(nil)},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			t.Parallel()
			name := filepath.Join(t.TempDir(), "archive"+tc.ext)
			if tc.ext == ".7z" {
				// The read-only mount opens its file at once, so it needs an
				// actual archive; the writable mount creates its file on
				// Close and is fine with an absent one.
				data, err := os.ReadFile("../../testing/testassets/archives/testassets.7z")
				if err != nil {
					t.Fatalf("cannot read test asset, %v", err)
				}
				if err := os.WriteFile(name, data, 0o600); err != nil { //nolint:gosec // a path this test built from its own temp dir
					t.Fatalf("cannot write test copy, %v", err)
				}
			}
			fsys, err := newLocalFS(t.Context(), name)
			if err != nil {
				t.Fatalf("newLocalFS(%q) = %v, want nil", name, err)
			}
			if err := fsys.Close(); err != nil {
				t.Errorf("cannot close mount, %v", err)
			}
			if got, want := reflect.TypeOf(fsys), reflect.TypeOf(tc.want); got != want {
				t.Errorf("newLocalFS(%q) returned %v, want %v", name, got, want)
			}
		})
	}
}

// TestWriteArchiveFSCloseTwice asserts the second Close is a no-op: the
// archive holds what the first Close wrote and no error is reported.
func TestWriteArchiveFSCloseTwice(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "twice.zip")
	fsys, err := newWriteArchiveFS(t.Context(), name)
	if err != nil {
		t.Fatalf("newWriteArchiveFS(%q) = %v, want nil", name, err)
	}
	mustCreateFile(t, fsys, "a.txt", "hello")
	if err := fsys.Close(); err != nil {
		t.Fatalf("first Close failed, %v", err)
	}
	if err := fsys.Close(); err != nil {
		t.Fatalf("second Close = %v, want nil", err)
	}
	seeded := readArchiveFiles(t, name)
	compareFileMaps(t, seeded, map[string]string{"a.txt": "hello"})
}

// readArchiveFiles mounts the archive at name read-only and returns its
// regular files by path with their contents.
func readArchiveFiles(t *testing.T, name string) map[string]string {
	t.Helper()
	fsys, err := newArchiveFSFromLocalFS(t.Context(), name)
	if err != nil {
		t.Fatalf("cannot reopen archive %s, %v", name, err)
	}
	t.Cleanup(func() {
		if err := fsys.Close(); err != nil {
			t.Errorf("cannot close archive mount, %v", err)
		}
	})
	files := map[string]string{}
	err = fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		contents, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		files[path] = string(contents)
		return nil
	})
	if err != nil {
		t.Fatalf("cannot walk archive %s, %v", name, err)
	}
	return files
}

// compareFileMaps reports entries that are missing, extra, or whose contents
// differ.
func compareFileMaps(t *testing.T, got, want map[string]string) {
	t.Helper()
	for path, contents := range want {
		gotContents, ok := got[path]
		if !ok {
			t.Errorf("archive is missing %q", path)
			continue
		}
		if gotContents != contents {
			t.Errorf("archive entry %q holds %q, want %q", path, gotContents, contents)
		}
	}
	for path := range got {
		if _, ok := want[path]; !ok {
			t.Errorf("archive holds unexpected entry %q", path)
		}
	}
}
