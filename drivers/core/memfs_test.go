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
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

func TestIsMemFSUri(t *testing.T) {
	testCases := []struct {
		name string
		want bool
	}{
		{
			name: "memory:",
			want: true,
		},
		{
			name: "memory://",
			want: true,
		},
		{
			name: "mem:",
			want: false,
		},
		{
			name: "mem://",
			want: false,
		},
		{
			name: "memfs://",
			want: false,
		},
		{
			name: pathutil.CwdPath,
			want: false,
		},
		{
			name: "null://",
			want: false,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := isMemFSUri(tc.name)
			if got != tc.want {
				t.Errorf("got: %t, want: %t", got, tc.want)
			}
		})
	}
}

func TestMemFileOperations(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}

	// Create and write
	f, err := fsys.Create("testops.txt")
	if err != nil {
		t.Fatal(err)
	}

	// Write
	n, err := f.Write([]byte("hello world"))
	if err != nil {
		t.Fatal(err)
	}
	if n != 11 {
		t.Errorf("Write() = %d, want 11", n)
	}

	// Seek to beginning
	pos, err := f.Seek(0, io.SeekStart)
	if err != nil {
		t.Fatal(err)
	}
	if pos != 0 {
		t.Errorf("Seek(0, Start) = %d, want 0", pos)
	}

	// Read
	buf := make([]byte, 11)
	n, err = f.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if n != 11 {
		t.Errorf("Read() = %d, want 11", n)
	}
	if string(buf) != "hello world" {
		t.Errorf("Read() = %q, want %q", string(buf), "hello world")
	}

	// Read after EOF
	n, err = f.Read(buf)
	if n != 0 {
		t.Errorf("Read() after EOF = %d, want 0", n)
	}
	if err != io.EOF {
		t.Errorf("Read() error after EOF = %v, want io.EOF", err)
	}

	// Close
	if err := f.Close(); err != nil {
		t.Errorf("Close() = %v, want nil", err)
	}

	// Stat
	info, err := f.Stat()
	if err != nil {
		t.Fatalf("Stat() failed: %v", err)
	}
	if info.Name() != "testops.txt" {
		t.Errorf("Name() = %q, want %q", info.Name(), "testops.txt")
	}
	if info.Size() != 11 {
		t.Errorf("Size() = %d, want 11", info.Size())
	}
	if info.IsDir() {
		t.Error("IsDir() = true, want false")
	}
	if info.Mode() != fs.ModePerm {
		t.Errorf("Mode() = %v, want %v", info.Mode(), fs.ModePerm)
	}
}

func TestMemFileSeek(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}

	f, err := fsys.Create("seek.txt")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := f.WriteString("abcdefghijklm"); err != nil {
		t.Fatal(err)
	} else if n != len("abcdefghijklm") {
		t.Fatalf("WriteString() = %d, want %d", n, len("abcdefghijklm"))
	}

	// Seek to middle
	pos, err := f.Seek(5, io.SeekStart)
	if err != nil {
		t.Fatal(err)
	}
	if pos != 5 {
		t.Errorf("Seek(5, Start) = %d, want 5", pos)
	}

	buf := make([]byte, 3)
	n, err := f.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Errorf("Read() = %d, want 3", n)
	}
	if string(buf) != "fgh" {
		t.Errorf("Read() = %q, want %q", string(buf), "fgh")
	}

	// SeekCurrent
	pos, err = f.Seek(2, io.SeekCurrent)
	if err != nil {
		t.Fatal(err)
	}
	if pos != 10 {
		t.Errorf("Seek(2, Current) = %d, want 10", pos)
	}

	// SeekEnd
	pos, err = f.Seek(0, io.SeekEnd)
	if err != nil {
		t.Fatal(err)
	}
	if pos != 13 {
		t.Errorf("Seek(0, End) = %d, want 13", pos)
	}

	// Invalid whence
	_, err = f.Seek(0, 99)
	if err == nil {
		t.Error("Seek(0, 99) succeeded, want error")
	}
}

func TestMemFileReadAt(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}

	f, err := fsys.Create("readat.txt")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := f.WriteString("hello world"); err != nil {
		t.Fatal(err)
	} else if n != len("hello world") {
		t.Fatalf("WriteString() = %d, want %d", n, len("hello world"))
	}

	// Read from middle (should not hit EOF)
	buf := make([]byte, 5)
	n, err := f.ReadAt(buf, 1)
	if err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Errorf("ReadAt() = %d, want 5", n)
	}
	if string(buf) != "ello " {
		t.Errorf("ReadAt() = %q, want %q", string(buf), "ello ")
	}

	// Read to end: filling the buffer exactly at the end reports nil, the
	// way os.File.ReadAt does.
	buf2 := make([]byte, 5)
	n, err = f.ReadAt(buf2, 6)
	if err != nil {
		t.Errorf("ReadAt() at end err = %v, want nil", err)
	}
	if n != 5 {
		t.Errorf("ReadAt() at end = %d, want 5", n)
	}
	if string(buf2) != "world" {
		t.Errorf("ReadAt() at end = %q, want %q", string(buf2), "world")
	}

	// Read beyond end
	buf3 := make([]byte, 5)
	n, err = f.ReadAt(buf3, 11)
	if err != io.EOF {
		t.Errorf("ReadAt() beyond end err = %v, want io.EOF", err)
	}
	if n != 0 {
		t.Errorf("ReadAt() beyond end = %d, want 0", n)
	}
}

// TestMemFileWriteAtOffset exercises the io.ReadWriteSeeker contract that
// File embeds: Write must write at the current offset (overwriting existing
// bytes or extending the file), not always append to the end.
func TestMemFileWriteAtOffset(t *testing.T) {
	newFile := func(t *testing.T, name, initial string) types.File {
		t.Helper()
		fsys, err := newMemFS(t.Context(), "memory://test")
		if err != nil {
			t.Fatal(err)
		}
		f, err := fsys.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(initial); err != nil {
			t.Fatal(err)
		}
		return f
	}

	readAll := func(t *testing.T, f types.File) string {
		t.Helper()
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	t.Run("write_overwrites_in_place_after_seek", func(t *testing.T) {
		f := newFile(t, "overwrite.txt", "hello world")
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		n, err := f.Write([]byte("HI"))
		if err != nil {
			t.Fatal(err)
		}
		if n != 2 {
			t.Errorf("Write() = %d, want 2", n)
		}
		if got := readAll(t, f); got != "HIllo world" {
			t.Errorf("content = %q, want %q", got, "HIllo world")
		}
	})

	t.Run("write_string_overwrites_in_place_after_seek", func(t *testing.T) {
		f := newFile(t, "overwrite2.txt", "hello world")
		if _, err := f.Seek(6, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		n, err := f.WriteString("THERE")
		if err != nil {
			t.Fatal(err)
		}
		if n != len("THERE") {
			t.Errorf("WriteString() = %d, want %d", n, len("THERE"))
		}
		if got := readAll(t, f); got != "hello THERE" {
			t.Errorf("content = %q, want %q", got, "hello THERE")
		}
	})

	t.Run("write_past_end_extends_and_zero_pads_gap", func(t *testing.T) {
		f := newFile(t, "sparse.txt", "abc")
		if _, err := f.Seek(5, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		n, err := f.Write([]byte("XY"))
		if err != nil {
			t.Fatal(err)
		}
		if n != 2 {
			t.Errorf("Write() = %d, want 2", n)
		}
		want := "abc\x00\x00XY"
		if got := readAll(t, f); got != want {
			t.Errorf("content = %q, want %q", got, want)
		}
	})

	t.Run("write_advances_offset_so_sequential_writes_still_append", func(t *testing.T) {
		fsys, err := newMemFS(t.Context(), "memory://test")
		if err != nil {
			t.Fatal(err)
		}
		f, err := fsys.Create("sequential.txt")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte("abc")); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte("def")); err != nil {
			t.Fatal(err)
		}
		if got := readAll(t, f); got != "abcdef" {
			t.Errorf("content = %q, want %q", got, "abcdef")
		}
	})

	t.Run("overwrite_persists_to_reopened_file", func(t *testing.T) {
		fsys, err := newMemFS(t.Context(), "memory://test")
		if err != nil {
			t.Fatal(err)
		}
		f, err := fsys.Create("persist-overwrite.txt")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString("hello world"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString("HELLO"); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}

		f2, err := fsys.Open("persist-overwrite.txt")
		if err != nil {
			t.Fatal(err)
		}
		defer ufsTesting.ValidateClose(t, f2)()
		data, err := io.ReadAll(f2)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "HELLO world" {
			t.Errorf("reopened content = %q, want %q", data, "HELLO world")
		}
	})
}

func TestMemFSDirectory(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}

	// Create directory
	err = fsys.MkdirAll("subdir", fs.ModePerm)
	if err != nil {
		t.Fatal(err)
	}

	// Open directory
	dir, err := fsys.Open("subdir")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := dir.Close(); err != nil {
			t.Errorf("failed to close directory: %v", err)
		}
	}()

	// Stat directory
	info, err := dir.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() {
		t.Error("IsDir() = false, want true")
	}

	// Regular files must not implement fs.ReadDirFile.
	f, err := fsys.Create("subdir/file.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, f)()

	if _, ok := f.(fs.ReadDirFile); ok {
		t.Error("regular file implements fs.ReadDirFile, want it not to")
	}
}

func TestMemFSReadFile(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}

	rfs := fsys.(fs.ReadFileFS)

	t.Run("not_found", func(t *testing.T) {
		if _, err := rfs.ReadFile("missing.txt"); err == nil {
			t.Error("ReadFile(missing) succeeded, want error")
		}
	})

	t.Run("directory", func(t *testing.T) {
		if err := fsys.MkdirAll("dir", fs.ModePerm); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"dir", pathutil.CwdPath} {
			got, err := rfs.ReadFile(name)
			if !errors.Is(err, fs.ErrInvalid) {
				t.Errorf("ReadFile(%q) = (%q, %v), want fs.ErrInvalid", name, got, err)
			}
			var pe *fs.PathError
			if !errors.As(err, &pe) || pe.Op != "readfile" || pe.Path != name {
				t.Errorf("ReadFile(%q) error = %#v, want *fs.PathError{Op: readfile, Path: %q}", name, err, name)
			}
		}
	})
}

func TestMemFSReadLink(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	lfs := fsys.(fs.ReadLinkFS)

	t.Run("not_found", func(t *testing.T) {
		if _, err := lfs.ReadLink("missing.txt"); err == nil {
			t.Error("ReadLink(missing) succeeded, want error")
		}
	})
}

func TestMemFSLstat(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	if err := fsys.MkdirAll("mydir", fs.ModePerm); err != nil {
		t.Fatalf("failed to create directory: %v", err)
	}
	f, err := fsys.Create("mydir/file.txt")
	if err != nil {
		t.Fatalf("failed to create file: %v", err)
	}
	if n, err := f.WriteString("data"); err != nil {
		t.Fatalf("failed to write file: %v", err)
	} else if n != len("data") {
		t.Fatalf("WriteString() = %d, want %d", n, len("data"))
	}
	if err := f.Close(); err != nil {
		t.Errorf("failed to close file: %v", err)
	}

	lfs := fsys.(fs.ReadLinkFS)

	t.Run("regular_file", func(t *testing.T) {
		info, err := lfs.Lstat("mydir/file.txt")
		if err != nil {
			t.Fatalf("Lstat() = %v, want nil", err)
		}
		if info.Name() != "file.txt" {
			t.Errorf("Name() = %q, want %q", info.Name(), "file.txt")
		}
		if info.Size() != 4 {
			t.Errorf("Size() = %d, want 4", info.Size())
		}
		if info.IsDir() {
			t.Error("IsDir() = true, want false")
		}
	})

	t.Run("directory", func(t *testing.T) {
		info, err := lfs.Lstat("mydir")
		if err != nil {
			t.Fatalf("Lstat() = %v, want nil", err)
		}
		if !info.IsDir() {
			t.Error("IsDir() = false, want true for directory")
		}
		if info.Mode()&fs.ModeDir == 0 {
			t.Errorf("Mode() missing ModeDir: %v", info.Mode())
		}
	})

	t.Run("root", func(t *testing.T) {
		info, err := lfs.Lstat(pathutil.CwdPath)
		if err != nil {
			t.Fatalf("Lstat(.) = %v, want nil", err)
		}
		if !info.IsDir() {
			t.Error("IsDir() = false, want true for root")
		}
	})

	t.Run("not_found", func(t *testing.T) {
		if _, err := lfs.Lstat("missing.txt"); err == nil {
			t.Error("Lstat(missing) succeeded, want error")
		}
	})
}

func TestMemFSReadDir(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	if err := fsys.MkdirAll("docs", fs.ModePerm); err != nil {
		t.Fatalf("failed to create directory: %v", err)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		f, err := fsys.Create("docs/" + name)
		if err != nil {
			t.Errorf("fsys.Create(docs/%s) returned an error, %s", name, err)
		}
		if err := f.Close(); err != nil {
			t.Fatalf("failed to close file: %v", err)
		}
	}

	dfs := fsys.(fs.ReadDirFS)

	t.Run("populated_dir", func(t *testing.T) {
		entries, err := dfs.ReadDir("docs")
		if err != nil {
			t.Fatalf("ReadDir() = %v, want nil", err)
		}
		if len(entries) != 2 {
			t.Errorf("ReadDir() = %d entries, want 2", len(entries))
		}
	})

	t.Run("on_file", func(t *testing.T) {
		f, err := fsys.Create("plain.txt")
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := dfs.ReadDir("plain.txt"); err == nil {
			t.Error("ReadDir on a file succeeded, want error")
		}
	})

	t.Run("not_found", func(t *testing.T) {
		if _, err := dfs.ReadDir("missing"); err == nil {
			t.Error("ReadDir(missing) succeeded, want error")
		}
	})
}

func TestMemFSGlob(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	if err := fsys.MkdirAll("src", fs.ModePerm); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"src/foo.go", "src/bar.go", "src/README.md"} {
		f, err := fsys.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}

	gfs := fsys.(fs.GlobFS)

	t.Run("match_go_files", func(t *testing.T) {
		matches, err := gfs.Glob("src/*.go")
		if err != nil {
			t.Fatalf("Glob() = %v, want nil", err)
		}
		if len(matches) != 2 {
			t.Errorf("Glob(src/*.go) = %v, want 2 matches", matches)
		}
	})

	t.Run("match_all_in_src", func(t *testing.T) {
		matches, err := gfs.Glob("src/*")
		if err != nil {
			t.Fatalf("Glob() = %v, want nil", err)
		}
		if len(matches) != 3 {
			t.Errorf("Glob(src/*) = %v, want 3 matches", matches)
		}
	})

	t.Run("no_match", func(t *testing.T) {
		matches, err := gfs.Glob("src/*.xyz")
		if err != nil {
			t.Fatalf("Glob() = %v, want nil", err)
		}
		if len(matches) != 0 {
			t.Errorf("Glob(src/*.xyz) = %v, want 0 matches", matches)
		}
	})

	t.Run("invalid_pattern", func(t *testing.T) {
		if _, err := gfs.Glob("[invalid"); err == nil {
			t.Error("Glob([invalid) succeeded, want error")
		}
	})
}

func TestMemFSReaddirAll(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	if err := fsys.MkdirAll("parent", fs.ModePerm); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		f, err := fsys.Create("parent/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}

	dir, err := fsys.Open("parent")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := dir.Close(); err != nil {
			t.Errorf("failed to close directory: %v", err)
		}
	}()

	rdf, ok := dir.(fs.ReadDirFile)
	if !ok {
		t.Fatal("Open(dir) did not return a fs.ReadDirFile")
	}
	entries, err := rdf.ReadDir(-1)
	if err != nil {
		t.Fatalf("ReadDir(-1) = %v, want nil", err)
	}
	if len(entries) != 2 {
		t.Errorf("ReadDir(-1) = %d entries, want 2", len(entries))
	}
}

func TestMemFSReaddirPaginated(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	if err := fsys.MkdirAll("paged", fs.ModePerm); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		f, err := fsys.Create("paged/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}

	dir, err := fsys.Open("paged")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := dir.Close(); err != nil {
			t.Errorf("failed to close directory: %v", err)
		}
	}()

	rdf, ok := dir.(fs.ReadDirFile)
	if !ok {
		t.Fatal("Open(dir) did not return a fs.ReadDirFile")
	}
	for i := range 3 {
		e, err := rdf.ReadDir(1)
		if err != nil || len(e) != 1 {
			t.Fatalf("ReadDir(1) call %d: got %d entries, err=%v", i+1, len(e), err)
		}
	}
	// Exhausted: next call with n>0 must return io.EOF
	if _, err := rdf.ReadDir(1); err != io.EOF {
		t.Errorf("ReadDir(1) after exhaustion = %v, want io.EOF", err)
	}
}

func TestMemFileReadDirOnFile(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	f, err := fsys.Create("regular.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, f)()

	// Regular files must not expose ReadDir; ReadDirFS.ReadDir should error.
	if _, ok := f.(fs.ReadDirFile); ok {
		t.Error("regular file implements fs.ReadDirFile, want it not to")
	}
	if _, err := fsys.ReadDir("regular.txt"); err == nil {
		t.Error("ReadDir on a regular file succeeded, want error")
	}
}

func TestMemFileSeekNegative(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	f, err := fsys.Create("neg.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, f)()

	if _, err := f.Seek(-1, io.SeekStart); err == nil {
		t.Error("Seek(-1, SeekStart) succeeded, want error")
	}
}

func TestMemFileDirRead(t *testing.T) {
	// Read() on a directory must return a non-EOF error.
	// Returning io.EOF is wrong: io.ReadAll would silently succeed with empty
	// content instead of propagating an error to the caller.
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	if err := fsys.MkdirAll("emptydir", fs.ModePerm); err != nil {
		t.Fatal(err)
	}

	for _, dirPath := range []string{".", "emptydir"} {
		t.Run(dirPath, func(t *testing.T) {
			f, err := fsys.Open(dirPath)
			if err != nil {
				t.Fatalf("Open(%q) = %v", dirPath, err)
			}
			defer ufsTesting.ValidateClose(t, f)()

			n, err := f.Read(make([]byte, 1))
			if err == nil || err == io.EOF {
				t.Errorf("Read() on directory %q = (%d, %v), want a non-EOF error", dirPath, n, err)
			}
			if n != 0 {
				t.Errorf("Read() on directory %q returned %d bytes, want 0", dirPath, n)
			}
		})
	}
}

func TestMemFileClosedHandle(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}

	f, err := fsys.Create("kept.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("kept"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}

	// memFS keeps a handle's writes in the node as they land, so a handle the
	// caller already closed must stop taking new ones.
	testCases := []struct {
		name string
		call func(f types.File) (int, error)
	}{
		{name: "Read", call: func(f types.File) (int, error) { return f.Read(make([]byte, 8)) }},
		{name: "ReadAt", call: func(f types.File) (int, error) { return f.ReadAt(make([]byte, 8), 0) }},
		{name: "Write", call: func(f types.File) (int, error) { return f.Write([]byte("mutated")) }},
		{name: "WriteString", call: func(f types.File) (int, error) { return f.WriteString("mutated") }},
		{name: "WriteEmpty", call: func(f types.File) (int, error) { return f.Write(nil) }},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			n, err := tc.call(f)
			if n != 0 {
				t.Errorf("%s() = %d, want 0", tc.name, n)
			}
			if !errors.Is(err, fs.ErrClosed) {
				t.Errorf("%s() on a closed handle = %v, want fs.ErrClosed", tc.name, err)
			}
		})
	}

	t.Run("second_close", func(t *testing.T) {
		if err := f.Close(); err != nil {
			t.Errorf("second Close() = %v, want nil", err)
		}
	})

	content, err := fsys.ReadFile("kept.txt")
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "kept" {
		t.Errorf("stored content = %q, want %q", content, "kept")
	}
}

func TestMemFSClosedOperations(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	if err := fsys.Close(); err != nil {
		t.Fatal(err)
	}

	t.Run("Stat", func(t *testing.T) {
		if _, err := fsys.Stat("file.txt"); !errors.Is(err, fs.ErrClosed) {
			t.Errorf("Stat() on closed memFS = %v, want fs.ErrClosed", err)
		}
	})
	t.Run("ReadFile", func(t *testing.T) {
		if _, err := fsys.ReadFile("file.txt"); !errors.Is(err, fs.ErrClosed) {
			t.Errorf("ReadFile() on closed memFS = %v, want fs.ErrClosed", err)
		}
	})
	t.Run("ReadLink", func(t *testing.T) {
		if _, err := fsys.ReadLink("file.txt"); !errors.Is(err, fs.ErrClosed) {
			t.Errorf("ReadLink() on closed memFS = %v, want fs.ErrClosed", err)
		}
	})
	t.Run("Lstat", func(t *testing.T) {
		if _, err := fsys.Lstat("file.txt"); !errors.Is(err, fs.ErrClosed) {
			t.Errorf("Lstat() on closed memFS = %v, want fs.ErrClosed", err)
		}
	})
}

func TestMemFSRemove(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := fsys.Close(); err != nil {
			t.Errorf("failed to close memFS: %v", err)
		}
	}()

	f, err := fsys.Create("hello.txt")
	if err != nil {
		t.Fatalf("failed to create file: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Errorf("failed to close file: %v", err)
	}

	t.Run("file_exists", func(t *testing.T) {
		if err := fsys.Remove("hello.txt"); err != nil {
			t.Fatalf("Remove('hello.txt') = %v, want nil", err)
		}
		if _, err := fsys.Stat("hello.txt"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("after Remove, Stat returned %v, want ErrNotExist", err)
		}
	})

	t.Run("not_exist", func(t *testing.T) {
		if err := fsys.Remove("ghost.txt"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Remove(nonexistent) = %v, want ErrNotExist", err)
		}
	})

	t.Run("root_denied", func(t *testing.T) {
		if err := fsys.Remove(pathutil.CwdPath); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("Remove('.') = %v, want ErrPermission", err)
		}
	})

	t.Run("empty_dir_ok", func(t *testing.T) {
		if err := fsys.MkdirAll("emptydir", fs.ModePerm); err != nil {
			t.Errorf("failed to create directory: %v", err)
		}
		if err := fsys.Remove("emptydir"); err != nil {
			t.Errorf("Remove(empty dir) = %v, want nil", err)
		}
	})

	t.Run("non_empty_dir_fails", func(t *testing.T) {
		if err := fsys.MkdirAll("nonempty", fs.ModePerm); err != nil {
			t.Errorf("failed to create directory: %v", err)
		}
		g, err := fsys.Create("nonempty/child.txt")
		if err != nil {
			t.Errorf("failed to create file in non-empty dir: %v", err)
		}
		if err := g.Close(); err != nil {
			t.Errorf("failed to close file: %v", err)
		}
		if err := fsys.Remove("nonempty"); err == nil {
			t.Error("Remove(non-empty dir) succeeded, want error")
		}
	})
}

func TestMemFSRemoveAll(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	if err := fsys.MkdirAll("a/b", fs.ModePerm); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a/b/x.txt", "a/y.txt", "z.txt"} {
		g, err := fsys.Create(name)
		if err != nil {
			t.Fatalf("failed to create file %q: %v", name, err)
		}
		if err := g.Close(); err != nil {
			t.Errorf("failed to close file: %v", err)
		}
	}

	t.Run("subtree", func(t *testing.T) {
		if err := fsys.RemoveAll("a"); err != nil {
			t.Fatalf("RemoveAll('a') = %v, want nil", err)
		}
		if _, err := fsys.Stat("a"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("after RemoveAll('a'), Stat returned %v, want ErrNotExist", err)
		}
		if _, err := fsys.Stat("z.txt"); err != nil {
			t.Errorf("RemoveAll('a') unexpectedly removed z.txt: %v", err)
		}
	})

	t.Run("not_exist_is_noop", func(t *testing.T) {
		if err := fsys.RemoveAll("ghost"); err != nil {
			t.Errorf("RemoveAll(nonexistent) = %v, want nil", err)
		}
	})

	t.Run("root_clears_content", func(t *testing.T) {
		fsys2 := makeMemFS(memFSPrefix)
		defer func() {
			if err := fsys2.Close(); err != nil {
				t.Errorf("failed to close memFS: %v", err)
			}
		}()

		if err := fsys2.MkdirAll("dir", fs.ModePerm); err != nil {
			t.Fatalf("failed to create directory: %v", err)
		}
		h, err := fsys2.Create("file.txt")
		if err != nil {
			t.Errorf("Create() returned an error, %s", err)
		}
		if err := h.Close(); err != nil {
			t.Errorf("failed to close file: %v", err)
		}

		if err := fsys2.RemoveAll(pathutil.CwdPath); err != nil {
			t.Fatalf("RemoveAll('.') = %v, want nil", err)
		}
		entries, err := fsys2.ReadDir(pathutil.CwdPath)
		if err != nil {
			t.Errorf("failed to read directory: %v", err)
		}
		if len(entries) != 0 {
			t.Errorf("after RemoveAll('.'), FS still has %d entries", len(entries))
		}
	})
}

// dirFileConflictCases are Create and MkdirAll calls that conflict with the
// tree built by newDirFileConflictFS: each replaces a directory with a file
// or treats a regular file as a directory. wantErr and wantOp are the values
// memFS returns; other backends may report the conflict differently (for
// example localFS surfaces the OS's ENOTDIR/EISDIR).
var dirFileConflictCases = []struct {
	name    string
	op      func(fsys types.WriteFS) error
	wantErr error
	wantOp  string
}{
	{name: "create_on_dir", op: func(fsys types.WriteFS) error { _, err := fsys.Create("dir/sub"); return err }, wantErr: fs.ErrInvalid, wantOp: "create"},
	{name: "create_on_root", op: func(fsys types.WriteFS) error { _, err := fsys.Create(pathutil.CwdPath); return err }, wantErr: fs.ErrInvalid, wantOp: "create"},
	{name: "create_under_file", op: func(fsys types.WriteFS) error { _, err := fsys.Create("dir/file/x"); return err }, wantErr: fs.ErrExist, wantOp: "create"},
	{name: "create_deep_under_file", op: func(fsys types.WriteFS) error { _, err := fsys.Create("dir/file/x/y"); return err }, wantErr: fs.ErrExist, wantOp: "create"},
	{name: "mkdirall_on_file", op: func(fsys types.WriteFS) error { return fsys.MkdirAll("dir/file", fs.ModePerm) }, wantErr: fs.ErrExist, wantOp: "mkdir"},
	{name: "mkdirall_under_file", op: func(fsys types.WriteFS) error { return fsys.MkdirAll("dir/file/x/y", fs.ModePerm) }, wantErr: fs.ErrExist, wantOp: "mkdir"},
}

// newDirFileConflictFS returns a file system from createFS containing the
// directories dir and dir/sub and the regular file dir/file.
func newDirFileConflictFS(t *testing.T, createFS func(testing.TB) types.WriteFS) types.WriteFS {
	t.Helper()
	fsys := createFS(t)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	if err := fsys.MkdirAll("dir/sub", fs.ModePerm); err != nil {
		t.Fatal(err)
	}
	f, err := fsys.Create("dir/file")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("content"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return fsys
}

// TestMemFSDirFileConflictErrors checks the exact errors memFS returns for
// the conflicts the shared driver suite covers, in drivers/testing's
// DirFileConflicts.
func TestMemFSDirFileConflictErrors(t *testing.T) {
	for _, tc := range dirFileConflictCases {
		t.Run(tc.name, func(t *testing.T) {
			fsys := newDirFileConflictFS(t, func(testing.TB) types.WriteFS { return makeMemFS("memory:") })
			err := tc.op(fsys)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("err = %v, want %v", err, tc.wantErr)
			}
			var pe *fs.PathError
			if !errors.As(err, &pe) || pe.Op != tc.wantOp {
				t.Errorf("err = %#v, want *fs.PathError with Op %q", err, tc.wantOp)
			}
		})
	}
}

// TestMemFSIsSame checks that a memFS is the same as only itself: two memFS
// opened with one URI hold separate nodes, so their URI cannot answer the
// question of whether an operation between them stays inside one store.
func TestMemFSIsSame(t *testing.T) {
	t.Parallel()

	first := makeMemFS("memory://store")
	if !types.SameFS(first, first) {
		t.Error("SameFS(memFS, the same memFS) = false, want true")
	}

	second := makeMemFS("memory://store")
	if types.SameFS(first, second) {
		t.Error("SameFS(two memFS opened with one URI) = true, want false, because each holds its own nodes")
	}

	if !types.Equals(first, second) {
		t.Fatal("Equals(two memFS opened with one URI) = false, want true")
	}
}

// TestMemFSOpenFile covers the opens that the shared drivers/testing.OpenFile
// suite deliberately leaves unasserted, plus the flag combinations memFS states.
func TestMemFSOpenFile(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	ofs, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatal("memFS does not implement types.OpenFileFS")
	}

	writeAndClose := func(t *testing.T, f types.File, data string) {
		t.Helper()
		if _, err := f.WriteString(data); err != nil {
			t.Fatalf("WriteString failed: %v", err)
		}
		if err := f.Close(); err != nil {
			t.Fatalf("Close failed: %v", err)
		}
	}
	seed := func(t *testing.T, name, data string) {
		t.Helper()
		f, err := fsys.Create(name)
		if err != nil {
			t.Fatalf("Create(%q) failed: %v", name, err)
		}
		writeAndClose(t, f, data)
	}
	stored := func(t *testing.T, name string) string {
		t.Helper()
		got, err := fsys.ReadFile(name)
		if err != nil {
			t.Fatalf("ReadFile(%q) failed: %v", name, err)
		}
		return string(got)
	}

	t.Run("permission_bits", func(t *testing.T) {
		f, err := ofs.OpenFile("narrow.txt", os.O_WRONLY|os.O_CREATE, 0o600)
		if err != nil {
			t.Fatalf("OpenFile failed: %v", err)
		}
		writeAndClose(t, f, "narrow")
		info, err := fsys.Stat("narrow.txt")
		if err != nil {
			t.Fatalf("Stat failed: %v", err)
		}
		// memFS has no umask, so the requested bits reach the node unchanged.
		if info.Mode() != 0o600 {
			t.Errorf("Mode() = %v, want %v", info.Mode(), fs.FileMode(0o600))
		}

		// Create takes no permission argument and uses every bit set, the only
		// way its mode can differ from an OpenFile of the same name.
		seed(t, "seeded.txt", "through Create")
		info, err = fsys.Stat("seeded.txt")
		if err != nil {
			t.Fatalf("Stat failed: %v", err)
		}
		if info.Mode() != fs.ModePerm {
			t.Errorf("Mode() after Create = %v, want %v", info.Mode(), fs.ModePerm)
		}
	})

	t.Run("create_in_missing_subdir", func(t *testing.T) {
		f, err := ofs.OpenFile("sub/deep/child.txt", os.O_WRONLY|os.O_CREATE, 0o644)
		if err != nil {
			t.Fatalf("OpenFile failed: %v", err)
		}
		writeAndClose(t, f, "child")
		if got := stored(t, "sub/deep/child.txt"); got != "child" {
			t.Errorf("content = %q, want %q", got, "child")
		}
		info, err := fsys.Stat("sub/deep")
		if err != nil {
			t.Fatalf("Stat of the parent failed: %v", err)
		}
		if !info.IsDir() {
			t.Error("the parent is not a directory")
		}
	})

	t.Run("read_only_truncate", func(t *testing.T) {
		seed(t, "rotrunc.txt", "kept")
		f, err := ofs.OpenFile("rotrunc.txt", os.O_RDONLY|os.O_TRUNC, 0)
		if err != nil {
			t.Fatalf("OpenFile failed: %v", err)
		}
		defer ufsTesting.ValidateClose(t, f)()
		// Linux applies os.O_TRUNC whatever the access bits say, so a read-only
		// open empties the name and its own handle reads back nothing. Package os
		// refuses this open on Windows, and the polyfill standing in for a file
		// system without OpenFile keeps the content, which is why the shared suite
		// states nothing here while memFS follows Linux.
		if _, rerr := f.Read(make([]byte, 4)); !errors.Is(rerr, io.EOF) {
			t.Errorf("Read on the truncating read-only handle = %v, want %v", rerr, io.EOF)
		}
		if got := stored(t, "rotrunc.txt"); got != "" {
			t.Errorf("content = %q, want none", got)
		}
		if _, werr := f.WriteString("x"); !errors.Is(werr, fs.ErrPermission) {
			t.Errorf("WriteString on a read-only handle = %v, want ErrPermission", werr)
		}
	})

	t.Run("write_only_refuses_reads", func(t *testing.T) {
		seed(t, "wo.txt", "abcdef")
		f, err := ofs.OpenFile("wo.txt", os.O_WRONLY, 0)
		if err != nil {
			t.Fatalf("OpenFile failed: %v", err)
		}
		defer ufsTesting.ValidateClose(t, f)()
		_, readErr := f.Read(make([]byte, 4))
		_, readAtErr := f.ReadAt(make([]byte, 4), 1)
		for _, tc := range []struct {
			method string
			err    error
		}{
			{"Read", readErr},
			{"ReadAt", readAtErr},
		} {
			if !errors.Is(tc.err, fs.ErrPermission) {
				t.Errorf("%s on O_WRONLY = %v, want ErrPermission", tc.method, tc.err)
			}
			// Package os names a failed read through an open file "read" whichever
			// method asked for it, so the two guards must not disagree.
			var pathErr *fs.PathError
			if !errors.As(tc.err, &pathErr) {
				t.Errorf("%s on O_WRONLY = %T, want an *fs.PathError", tc.method, tc.err)
			} else if pathErr.Op != "read" {
				t.Errorf("%s on O_WRONLY Op = %q, want read", tc.method, pathErr.Op)
			}
		}
	})

	t.Run("access_mode_bits", func(t *testing.T) {
		// Only the low two bits of flag choose an access mode, so the create,
		// truncate and append bits cannot reach the guards. os.O_WRONLY together
		// with os.O_RDWR is the fourth value those bits hold; it names no mode, and
		// a local handle for it refuses every read and every write with a descriptor
		// error, so memFS refuses both directions too.
		for _, tc := range []struct {
			name        string
			flag        int
			refuseRead  bool
			refuseWrite bool
		}{
			{"read_only", os.O_RDONLY, false, true},
			{"write_only", os.O_WRONLY, true, false},
			{"read_write", os.O_RDWR, false, false},
			{"both_write_bits", os.O_WRONLY | os.O_RDWR, true, true},
			{"read_only_with_other_flags", os.O_RDONLY | os.O_CREATE | os.O_TRUNC | os.O_APPEND, false, true},
			{"write_only_with_other_flags", os.O_WRONLY | os.O_CREATE | os.O_TRUNC | os.O_APPEND, true, false},
			{"both_write_bits_with_other_flags", os.O_WRONLY | os.O_RDWR | os.O_CREATE | os.O_TRUNC | os.O_APPEND, true, true},
		} {
			seed(t, "bits.txt", "abcdef")
			f, err := ofs.OpenFile("bits.txt", tc.flag, 0)
			if err != nil {
				t.Fatalf("%s: OpenFile failed: %v", tc.name, err)
			}
			_, readErr := f.Read(make([]byte, 4))
			_, writeErr := f.WriteString("Z")
			if err := f.Close(); err != nil {
				t.Fatalf("%s: Close failed: %v", tc.name, err)
			}
			if refused := errors.Is(readErr, fs.ErrPermission); refused != tc.refuseRead {
				t.Errorf("%s: Read refused = %t, want %t: %v", tc.name, refused, tc.refuseRead, readErr)
			}
			if refused := errors.Is(writeErr, fs.ErrPermission); refused != tc.refuseWrite {
				t.Errorf("%s: WriteString refused = %t, want %t: %v", tc.name, refused, tc.refuseWrite, writeErr)
			}
		}
	})

	t.Run("no_mode_flag_still_truncates", func(t *testing.T) {
		// The truncate bit is decided on its own, apart from the access bits: Linux
		// empties the name for a flag whose access mode names nothing, and then
		// refuses every read and write through the handle it hands back.
		seed(t, "nomode.txt", "abcdef")
		f, err := ofs.OpenFile("nomode.txt", os.O_WRONLY|os.O_RDWR|os.O_TRUNC, 0)
		if err != nil {
			t.Fatalf("OpenFile failed: %v", err)
		}
		defer ufsTesting.ValidateClose(t, f)()
		if got := stored(t, "nomode.txt"); got != "" {
			t.Errorf("content = %q, want none", got)
		}
		_, readErr := f.Read(make([]byte, 4))
		_, readAtErr := f.ReadAt(make([]byte, 4), 0)
		_, writeErr := f.WriteString("x")
		for _, tc := range []struct {
			method string
			err    error
		}{
			{"Read", readErr},
			{"ReadAt", readAtErr},
			{"WriteString", writeErr},
		} {
			if !errors.Is(tc.err, fs.ErrPermission) {
				t.Errorf("%s on the no-mode handle = %v, want ErrPermission", tc.method, tc.err)
			}
		}
	})

	t.Run("second_close", func(t *testing.T) {
		f, err := ofs.OpenFile("twice.txt", os.O_RDWR|os.O_CREATE, 0)
		if err != nil {
			t.Fatalf("OpenFile failed: %v", err)
		}
		writeAndClose(t, f, "after")
		// A closed os.File reports a descriptor error for a second Close, so this
		// handle reports fs.ErrClosed, which is the io/fs sentinel for it. The shared
		// suite leaves the second Close unasserted because a handle that keeps its
		// content in memory has no state to refuse, and the Open and Create handles
		// of this file keep Close idempotent.
		err = f.Close()
		if !errors.Is(err, fs.ErrClosed) {
			t.Errorf("second Close = %v, want ErrClosed", err)
		}
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) && pathErr.Op != "close" {
			t.Errorf("second Close Op = %q, want close", pathErr.Op)
		}
		if got := stored(t, "twice.txt"); got != "after" {
			t.Errorf("content after the second Close = %q, want after", got)
		}
	})

	t.Run("root", func(t *testing.T) {
		seed(t, "top.txt", "top")
		f, err := ofs.OpenFile(pathutil.CwdPath, os.O_RDONLY, 0)
		if err != nil {
			t.Fatalf("OpenFile(.) failed: %v", err)
		}
		defer ufsTesting.ValidateClose(t, f)()
		info, err := f.Stat()
		if err != nil {
			t.Fatalf("Stat failed: %v", err)
		}
		if !info.IsDir() {
			t.Error("IsDir() = false, want true")
		}
		rdf, ok := f.(fs.ReadDirFile)
		if !ok {
			t.Fatal("the root handle cannot be listed")
		}
		if _, err := rdf.ReadDir(-1); err != nil {
			t.Errorf("ReadDir failed: %v", err)
		}
		// memFS takes the root as a name that happens to be a directory, exactly as
		// Linux takes the root of a tree, so a writable open of it is refused as a
		// directory and an exclusive create of it is refused as an existing name.
		// The polyfill refuses the root outright because it can only emulate a file.
		for _, flag := range []int{os.O_WRONLY, os.O_RDWR | os.O_TRUNC, os.O_RDONLY | os.O_TRUNC, os.O_WRONLY | os.O_CREATE | os.O_EXCL} {
			_, err := ofs.OpenFile(pathutil.CwdPath, flag, 0o644)
			if flag&os.O_EXCL != 0 {
				if !errors.Is(err, fs.ErrExist) {
					t.Errorf("OpenFile(., %v) = %v, want ErrExist", flag, err)
				}
				continue
			}
			if !errors.Is(err, fs.ErrInvalid) {
				t.Errorf("OpenFile(., %v) = %v, want ErrInvalid", flag, err)
			}
		}
	})

	t.Run("directory", func(t *testing.T) {
		if err := fsys.MkdirAll("dir", 0o755); err != nil {
			t.Fatal(err)
		}
		// A read-only open of a directory without a truncate is the one open
		// Linux grants it: a handle that can be listed.
		f, err := ofs.OpenFile("dir", os.O_RDONLY, 0)
		if err != nil {
			t.Fatalf("OpenFile(dir, O_RDONLY) failed: %v", err)
		}
		defer ufsTesting.ValidateClose(t, f)()
		if _, ok := f.(fs.ReadDirFile); !ok {
			t.Error("OpenFile(dir, O_RDONLY) = a handle that cannot be listed")
		}
		// The shared suite checks only that a writable open of a directory comes
		// back as a path error naming it, because a plain os.File carries the bare
		// EISDIR. memFS states which sentinel its refusal carries. The refusals
		// are measured against Linux, which answers EISDIR for a writable open and
		// EEXIST for os.O_CREATE|os.O_EXCL; it answers EISDIR for the value that
		// names no access mode too, and for a read-only open carrying
		// os.O_TRUNC, since the truncate counts as a write to the name.
		for _, flag := range []int{os.O_WRONLY, os.O_RDWR | os.O_TRUNC, os.O_WRONLY | os.O_RDWR, os.O_RDONLY | os.O_TRUNC, os.O_WRONLY | os.O_CREATE | os.O_EXCL} {
			_, err := ofs.OpenFile("dir", flag, 0o644)
			if flag&os.O_EXCL != 0 {
				if !errors.Is(err, fs.ErrExist) {
					t.Errorf("OpenFile(dir, %v) = %v, want ErrExist", flag, err)
				}
				continue
			}
			if !errors.Is(err, fs.ErrInvalid) {
				t.Errorf("OpenFile(dir, %v) = %v, want ErrInvalid", flag, err)
			}
		}
	})
}

func TestMemFSOpenFileClosed(t *testing.T) {
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	if err := fsys.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := fsys.(types.OpenFileFS).OpenFile("file.txt", os.O_RDONLY, 0); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("OpenFile on closed memFS = %v, want fs.ErrClosed", err)
	}
}

// TestMemFSConcurrentOpenAndTruncate reads and rewrites one name from
// goroutines at the same time, which is what a server that answers reads and
// writes for one file system does whenever two callers work on one name.
//
// Open used to fetch the node under the lock and copy what it holds only after
// giving the lock back, so a rewrite that reset that same node in place — the
// truncate of OpenFile, and the push a write handle makes to the node — raced
// with the copy. What is checked here is what a reader is allowed to see: one
// whole version, or the empty file a truncate leaves before the write that
// follows it lands. Anything else means a read crossed a rewrite.
func TestMemFSConcurrentOpenAndTruncate(t *testing.T) {
	t.Parallel()
	fsys, err := newMemFS(t.Context(), "memory://test")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	ofs, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatal("memFS does not implement types.OpenFileFS")
	}

	const name = "shared.txt"
	versions := make([]string, 4)
	for i := range versions {
		versions[i] = strings.Repeat(fmt.Sprintf("writer %d; ", i), 60)
	}
	// A read that arrives between the truncate and the write that follows it
	// finds the name emptied, which is a state the driver is entitled to show.
	visible := slices.Concat(versions, []string{""})

	f, err := fsys.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(versions[0]); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	const (
		writers = 4
		writes  = 40
		readers = 4
		reads   = 200
	)

	var running sync.WaitGroup
	for w := range writers {
		running.Go(func() {
			for range writes {
				f, err := ofs.OpenFile(name, os.O_WRONLY|os.O_TRUNC, fs.ModePerm)
				if err != nil {
					t.Errorf("OpenFile(%q, truncate): %v", name, err)
					return
				}
				if _, err := f.WriteString(versions[w]); err != nil {
					t.Errorf("WriteString(%q): %v", name, err)
				}
				if err := f.Close(); err != nil {
					t.Errorf("Close(%q): %v", name, err)
				}
			}
		})
	}
	for range readers {
		running.Go(func() {
			for range reads {
				f, err := fsys.Open(name)
				if err != nil {
					t.Errorf("Open(%q): %v", name, err)
					return
				}
				content, err := io.ReadAll(f)
				if err != nil {
					t.Errorf("reading %q: %v", name, err)
				}
				if err := f.Close(); err != nil {
					t.Errorf("Close of the handle Open gave for %q: %v", name, err)
				}
				if err == nil && !slices.Contains(visible, string(content)) {
					t.Errorf("Open(%q) read %d bytes that are none of the %d versions written to it nor the empty file a truncate leaves: %q",
						name, len(content), len(versions), string(content))
					return
				}
			}
		})
	}
	running.Wait()
}
