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
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/pathutil"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

const (
	testAssetsDir    = "../../testing/testassets/"
	testArchivesDir  = testAssetsDir + "archives/"
	testTarGzArchive = testArchivesDir + "testassets.tar.gz"
	testNoDirArchive = testArchivesDir + "nodir-testassets.zip"
)

var mountablePathTestCases = []struct {
	input string
	want  bool
}{
	{input: "", want: false},
	{input: pathutil.CwdPath, want: false},
	{input: "/", want: false},
	{input: "abc", want: false},
	{input: "/abc/d/", want: false},
	{input: "abc/d/", want: false},
	{input: "/abc/d", want: false},
	{input: "abc\\d", want: false},
	{input: "\\abc\\", want: false},
	{input: "ok.tar", want: true},
	{input: "ok.tar.gz", want: true},
	{input: "ok.tar.bz2", want: true},
	{input: "ok.tar.xz", want: true},
	{input: "ok.tar.lz4", want: true},
	{input: "ok.tar.br", want: true},
	{input: "ok.tar.zst", want: true},
	{input: "ok.zip", want: true},
	{input: "ok.tar.lzma", want: false},
	{input: "ok.7z", want: true},
	{input: "ok.7Z", want: true},
}

func TestIsMountablePath(t *testing.T) {
	t.Parallel()
	for _, tc := range mountablePathTestCases {
		t.Run(tc.input, func(t *testing.T) {
			t.Parallel()
			if got := IsMountablePath(tc.input); got != tc.want {
				t.Errorf("IsMountablePath(%q) got: %v, want: %v", tc.input, got, tc.want)
			}
		})
	}
}

// mustNew opens the archive at name and closes it when the test ends.
func mustNew(t *testing.T, name string) FS {
	t.Helper()
	fsys, err := New(t.Context(), name)
	if err != nil {
		t.Fatalf("New(%q) = %v", name, err)
	}
	t.Cleanup(func() {
		if err := fsys.Close(); err != nil {
			t.Errorf("Close() = %v", err)
		}
	})
	return fsys
}

func TestNew(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"testassets.tar",
		"testassets.tar.gz",
		"testassets.tar.bz2",
		"testassets.tar.xz",
		"testassets.tar.lz4",
		"testassets.7z",
		"single-testassets.zip",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fsys := mustNew(t, testArchivesDir+name)

			data, err := fs.ReadFile(fsys, "index.html")
			if err != nil {
				t.Fatalf("ReadFile(index.html) = %v", err)
			}
			if len(data) == 0 {
				t.Error("ReadFile(index.html) returned no data")
			}
			info, err := fsys.Stat("assets")
			if err != nil {
				t.Fatalf("Stat(assets) = %v", err)
			}
			if !info.IsDir() {
				t.Error("Stat(assets) is not a directory")
			}
			entries, err := fsys.ReadDir("assets")
			if err != nil {
				t.Fatalf("ReadDir(assets) = %v", err)
			}
			if len(entries) == 0 {
				t.Error("ReadDir(assets) returned no entries")
			}
			f, err := fsys.Open("index.html")
			if err != nil {
				t.Fatalf("Open(index.html) = %v", err)
			}
			got, err := io.ReadAll(f)
			if err != nil {
				t.Errorf("ReadAll(index.html) = %v", err)
			}
			if !bytes.Equal(got, data) {
				t.Errorf("Open(index.html) read %q, want %q", got, data)
			}
			if err := f.Close(); err != nil {
				t.Errorf("Close(index.html) = %v", err)
			}
		})
	}
}

func TestNewDirectory(t *testing.T) {
	t.Parallel()
	fsys := mustNew(t, testAssetsDir+"files")
	if _, err := fsys.Stat("index.html"); err != nil {
		t.Errorf("Stat(index.html) = %v", err)
	}
}

func TestNewErrors(t *testing.T) {
	t.Parallel()

	t.Run("missing file", func(t *testing.T) {
		t.Parallel()
		fsys, err := New(t.Context(), filepath.Join(t.TempDir(), "missing.tar.gz"))
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("New() = (%v, %v), want fs.ErrNotExist", fsys, err)
		}
	})

	t.Run("failed open releases the file", func(t *testing.T) {
		t.Parallel()
		// An xz header followed by garbage is identified as xz and then fails.
		path := filepath.Join(t.TempDir(), "corrupt.tar.xz")
		data := append([]byte{0xfd, 0x37, 0x7a, 0x58, 0x5a, 0x00}, bytes.Repeat([]byte{0xff}, 64)...)
		if err := os.WriteFile(path, data, osutil.DefaultFilePermissions); err != nil {
			t.Fatal(err)
		}
		fsys, err := New(t.Context(), path)
		if err == nil {
			if closeErr := fsys.Close(); closeErr != nil {
				t.Errorf("Close() = %v", closeErr)
			}
			t.Fatal("New() = nil, want an error for a corrupt archive")
		}
		// The file must not be held open, or Windows cannot remove it.
		if err := os.Remove(path); err != nil {
			t.Errorf("Remove() after a failed New = %v", err)
		}
	})
}

func TestNewFromFile(t *testing.T) {
	t.Parallel()
	file, err := osutil.Open(testTarGzArchive)
	if err != nil {
		t.Fatal(err)
	}
	fsys, err := NewFromFile(t.Context(), "testassets.tar.gz", file)
	if err != nil {
		if closeErr := file.Close(); closeErr != nil {
			t.Errorf("Close() = %v", closeErr)
		}
		t.Fatalf("NewFromFile() = %v", err)
	}
	if _, err := fs.ReadFile(fsys, "index.html"); err != nil {
		t.Errorf("ReadFile(index.html) = %v", err)
	}

	// Close closes the file it was given.
	if err := fsys.Close(); err != nil {
		t.Errorf("Close() = %v", err)
	}
	if err := file.Close(); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("file.Close() after FS.Close() = %v, want fs.ErrClosed", err)
	}
}

// streamOnlyFile is an fs.File without Seek or ReadAt.
type streamOnlyFile struct{ fs.File }

// TestNewFromFileBuffersStreamOnlyFile pins that a file without Seek and
// ReadAt is buffered into a temporary file rather than refused. The file it
// was given is closed once the copy is made, and FS.Close releases the copy.
func TestNewFromFileBuffersStreamOnlyFile(t *testing.T) {
	t.Parallel()
	file, err := osutil.Open(testTarGzArchive)
	if err != nil {
		t.Fatal(err)
	}
	fsys, err := NewFromFile(t.Context(), "testassets.tar.gz", streamOnlyFile{file})
	if err != nil {
		if closeErr := file.Close(); closeErr != nil {
			t.Errorf("Close() = %v", closeErr)
		}
		t.Fatalf("NewFromFile() = %v, want the file buffered to gain Seek and ReadAt", err)
	}
	if _, err := fs.ReadFile(fsys, "index.html"); err != nil {
		t.Errorf("ReadFile(index.html) = %v", err)
	}
	if err := file.Close(); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("file.Close() after buffering = %v, want fs.ErrClosed", err)
	}
	if err := fsys.Close(); err != nil {
		t.Errorf("Close() = %v", err)
	}
}

func TestOpenImplicitDirectory(t *testing.T) {
	t.Parallel()
	// The zip has no directory entries, so "onetwothree" exists only as a
	// prefix of its files and Open must build the index to resolve it.
	fsys := mustNew(t, testNoDirArchive)

	for range 2 {
		f, err := fsys.Open("onetwothree")
		if err != nil {
			t.Fatalf("Open(onetwothree) = %v", err)
		}
		info, err := f.Stat()
		if err != nil {
			t.Fatalf("Stat() = %v", err)
		}
		if !info.IsDir() || info.Name() != "onetwothree" {
			t.Errorf("Open(onetwothree) = %q (dir %t), want the directory onetwothree", info.Name(), info.IsDir())
		}
		if err := f.Close(); err != nil {
			t.Errorf("Close() = %v", err)
		}
	}
	if !fsys.(*archiveFS).isIndexed.Load() {
		t.Error("archive was not indexed after opening an implicit directory")
	}
}

// closerFunc adapts a bare function to io.Closer.
type closerFunc func() error

func (f closerFunc) Close() error { return f() }

func TestCloseClosesUnderlyingFile(t *testing.T) {
	t.Parallel()

	var closeCalled atomic.Int32
	afs := makeArchiveFS(ufsTesting.EmptyFS{}, "test.zip", closerFunc(func() error {
		closeCalled.Add(1)
		return nil
	}))

	if err := afs.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}
	if closeCalled.Load() != 1 {
		t.Error("underlying file closer was not called on Close()")
	}
}

func TestCloseWithoutCloserIsNoop(t *testing.T) {
	t.Parallel()

	afs := makeArchiveFS(ufsTesting.EmptyFS{}, "test.zip", nil)
	if err := afs.Close(); err != nil {
		t.Errorf("Close() = %v, want nil (no closer set)", err)
	}
}

func TestCloseReportsCloserError(t *testing.T) {
	t.Parallel()

	wantErr := errors.New("file close failed")
	afs := makeArchiveFS(ufsTesting.EmptyFS{}, "test.zip", closerFunc(func() error {
		return wantErr
	}))

	if err := afs.Close(); !errors.Is(err, wantErr) {
		t.Errorf("Close() = %v, want %v", err, wantErr)
	}
}

func TestCloseIdempotent(t *testing.T) {
	t.Parallel()

	var closeCalled atomic.Int32
	afs := makeArchiveFS(ufsTesting.EmptyFS{}, "test.zip", closerFunc(func() error {
		closeCalled.Add(1)
		return nil
	}))

	for range 3 {
		if err := afs.Close(); err != nil {
			t.Errorf("Close() = %v, want nil", err)
		}
	}
	if closeCalled.Load() != 1 {
		t.Errorf("closer called %d times, want exactly 1", closeCalled.Load())
	}
}

// TestReadDirMissingDirectory checks that listing a directory the archive does
// not store reports fs.ErrNotExist rather than an empty listing, which would
// make a typo look like an empty directory to fs.WalkDir, Glob, or a FUSE
// readdir. The library answers such a name from its own index with no entries.
func TestReadDirMissingDirectory(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name    string
		archive string
		dir     string
	}{
		{name: "root of an indexed archive", archive: testTarGzArchive, dir: "no/such/dir"},
		{name: "below a stored directory", archive: testTarGzArchive, dir: "assets/no/such/dir"},
		{name: "archive without directory entries", archive: testNoDirArchive, dir: "no/such/dir"},
		{name: "below an implicit directory", archive: testNoDirArchive, dir: "onetwothree/no/such/dir"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fsys := mustNew(t, tc.archive)

			// The first call traverses the archive and the second one reads the
			// index that the traversal left behind; both must report the miss.
			for range 2 {
				entries, err := fsys.ReadDir(tc.dir)
				if err == nil {
					t.Fatalf("ReadDir(%q) = %v, want fs.ErrNotExist", tc.dir, entries)
				}
				if !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("ReadDir(%q) = %v, want fs.ErrNotExist", tc.dir, err)
				}
				var pathErr *fs.PathError
				if !errors.As(err, &pathErr) {
					t.Fatalf("ReadDir(%q) = %v, want an *fs.PathError", tc.dir, err)
				}
				if pathErr.Op != "readdir" {
					t.Errorf("ReadDir(%q) reported op %q, want readdir", tc.dir, pathErr.Op)
				}
				if pathErr.Path != tc.dir {
					t.Errorf("ReadDir(%q) reported path %q, want %q", tc.dir, pathErr.Path, tc.dir)
				}
			}
		})
	}
}

// TestReadDirEmptyDirectory checks that the fs.ErrNotExist result is limited to
// a missing name: an empty directory that the archive does store must keep
// listing as empty, and a name below it must still report the miss.
func TestReadDirEmptyDirectory(t *testing.T) {
	t.Parallel()

	zipPath := filepath.Join(t.TempDir(), "empty-dir.zip")
	writeZipWithEmptyDir(t, zipPath)
	fsys := mustNew(t, zipPath)

	for range 2 {
		entries, err := fsys.ReadDir("empty")
		if err != nil {
			t.Errorf("ReadDir(empty) = %v, want an empty listing", err)
		}
		if len(entries) != 0 {
			t.Errorf("ReadDir(empty) = %v, want no entries", entries)
		}
	}
	if _, err := fsys.ReadDir("empty/missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadDir(empty/missing) = %v, want fs.ErrNotExist", err)
	}
}

// TestReadDirFileKeepsLibraryError checks that listing a name that the archive
// stores as a file keeps the library's own error rather than the missing
// directory error.
func TestReadDirFileKeepsLibraryError(t *testing.T) {
	t.Parallel()

	fsys := mustNew(t, testTarGzArchive)
	_, err := fsys.ReadDir("index.html")
	if err == nil {
		t.Fatal("ReadDir(index.html) = nil, want an error")
	}
	if errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadDir(index.html) = %v, want a not-a-directory error", err)
	}
	var pathErr *fs.PathError
	if !errors.As(err, &pathErr) {
		t.Fatalf("ReadDir(index.html) = %v, want an *fs.PathError", err)
	}
	if pathErr.Op != "readdir" || pathErr.Path != "index.html" {
		t.Errorf("ReadDir(index.html) reported %s %q, want readdir index.html", pathErr.Op, pathErr.Path)
	}
}

// writeZipWithEmptyDir writes a zip holding an explicit entry for an empty
// directory alongside a file, so that a directory listing can be empty without
// the directory being missing.
func writeZipWithEmptyDir(tb testing.TB, name string) {
	tb.Helper()

	file, err := osutil.Create(name)
	if err != nil {
		tb.Fatal(err)
	}
	zipWriter := zip.NewWriter(file)
	for _, entry := range []string{"empty/", "index.html"} {
		writer, err := zipWriter.Create(entry)
		if err != nil {
			tb.Fatal(err)
		}
		if entry != "empty/" {
			if _, err := writer.Write([]byte("<html></html>\n")); err != nil {
				tb.Fatal(err)
			}
		}
	}
	if err := zipWriter.Close(); err != nil {
		tb.Fatal(err)
	}
	if err := file.Close(); err != nil {
		tb.Fatal(err)
	}
}
