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

package testing

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// writeFileTestFS is what the WriteFile cases need: the method under test,
// MkdirAll to lay out the directories they write into, and Stat and ReadFile
// to read back what was written.
// writeFileRefusedTestFS is what the read-only case needs.
type writeFileRefusedTestFS interface {
	types.SimpleFS
	types.WriteFileFS
}

type writeFileTestFS interface {
	types.SimpleFS
	types.WriteFileFS
	types.MkdirAllFS
	fs.StatFS
	fs.ReadFileFS
}

// writeFileFS runs the conformance suite for [types.WriteFileFS]. Its files
// are kept below "wf", apart from anything a test backend is seeded with.
//
// A read-only fixture ([Args.ReadOnly]) is only asked to refuse the write and
// leave nothing behind. A file system with no explicit directories
// ([Args.Bucket]) has no parent to be missing, so it is not asked to refuse a
// name under one.
func writeFileFS(t *testing.T, args Args, createFSFunc func(t *testing.T) types.SimpleFS) {
	t.Run("WriteFileFS", func(t *testing.T) {
		requireType[types.WriteFileFS](t, args)
		t.Parallel()
		if args.ReadOnly {
			writeFileRefused(t, requireFSTypeFunc[writeFileRefusedTestFS](t, createFSFunc))
			return
		}
		newFS := func(t *testing.T) writeFileTestFS {
			t.Helper()
			fsys := requireFSTypeFunc[writeFileTestFS](t, createFSFunc)(t)
			t.Cleanup(ufsTesting.ValidateClose(t, fsys))
			mkdirForTest(t, fsys, "wf")
			return fsys
		}

		t.Run("NewFile", func(t *testing.T) {
			t.Parallel()
			fsys := newFS(t)
			mustWriteFile(t, fsys, "wf/new.txt", "fresh")
			assertFileContent(t, fsys, "wf/new.txt", "fresh")
		})

		t.Run("Empty", func(t *testing.T) {
			t.Parallel()
			fsys := newFS(t)
			mustWriteFile(t, fsys, "wf/empty.txt", "")
			assertFileContent(t, fsys, "wf/empty.txt", "")
		})

		t.Run("ReplaceTruncates", func(t *testing.T) {
			t.Parallel()
			fsys := newFS(t)
			mustWriteFile(t, fsys, "wf/f.txt", "a longer first version")
			mustWriteFile(t, fsys, "wf/f.txt", "short")
			assertFileContent(t, fsys, "wf/f.txt", "short")
		})

		t.Run("DataIsCopied", func(t *testing.T) {
			t.Parallel()
			fsys := newFS(t)
			data := []byte("original")
			if err := fsys.WriteFile("wf/copied.txt", data, 0o644); err != nil {
				t.Fatalf("WriteFile(wf/copied.txt) = %v, want nil", err)
			}
			copy(data, "CHANGED!")
			assertFileContent(t, fsys, "wf/copied.txt", "original")
		})

		t.Run("Directory", func(t *testing.T) {
			t.Parallel()
			fsys := newFS(t)
			mkdirForTest(t, fsys, "wf/dir")
			if err := fsys.WriteFile("wf/dir", []byte("x"), 0o644); err == nil {
				t.Error("WriteFile over a directory = nil, want an error")
			}
			if info, err := fsys.Stat("wf/dir"); err != nil || !info.IsDir() {
				t.Errorf("Stat(wf/dir) after the refused write = %v, %v, want the directory still there", info, err)
			}
		})

		t.Run("MissingParent", func(t *testing.T) {
			if args.Bucket {
				t.Skip("a file system with no explicit directories has no parent to be missing")
			}
			t.Parallel()
			fsys := newFS(t)
			if err := fsys.WriteFile("wf/missing/x.txt", []byte("x"), 0o644); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("WriteFile under a missing directory = %v, want an error wrapping fs.ErrNotExist", err)
			}
			if _, err := fsys.Stat("wf/missing"); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("Stat(wf/missing) after the refused write = %v, want the parent still missing", err)
			}
		})

		t.Run("ParentIsFile", func(t *testing.T) {
			if args.Bucket {
				t.Skip("a file system with no explicit directories may hold a file and a directory of one name")
			}
			t.Parallel()
			fsys := newFS(t)
			mustWriteFile(t, fsys, "wf/file.txt", "a file")
			if err := fsys.WriteFile("wf/file.txt/x.txt", []byte("x"), 0o644); err == nil {
				t.Error("WriteFile under a regular file = nil, want an error")
			}
			assertFileContent(t, fsys, "wf/file.txt", "a file")
		})

		t.Run("InvalidPaths", func(t *testing.T) {
			t.Parallel()
			fsys := newFS(t)
			for _, name := range append(invalidPaths, ".") {
				err := fsys.WriteFile(name, []byte("x"), 0o644)
				if _, ok := errors.AsType[*fs.PathError](err); !ok || !errors.Is(err, fs.ErrInvalid) {
					t.Errorf("WriteFile(%q) = %v, want a *fs.PathError wrapping fs.ErrInvalid", name, err)
				}
			}
		})
	})
}

// writeFileRefused checks that a read-only file system refuses the write and
// leaves no file behind.
func writeFileRefused(t *testing.T, createFS func(*testing.T) writeFileRefusedTestFS) {
	fsys := createFS(t)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	if err := fsys.WriteFile("wf.txt", []byte("x"), 0o644); err == nil {
		t.Error("WriteFile on a read-only file system = nil, want an error")
	}
	if _, err := fs.Stat(fsys, "wf.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Stat(wf.txt) after a refused write = %v, want fs.ErrNotExist", err)
	}
}

func mustWriteFile(t *testing.T, fsys types.WriteFileFS, name, content string) {
	t.Helper()
	if err := fsys.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) = %v, want nil", name, err)
	}
}

func assertFileContent(t *testing.T, fsys fs.ReadFileFS, name, want string) {
	t.Helper()
	got, err := fsys.ReadFile(name)
	if err != nil || string(got) != want {
		t.Errorf("ReadFile(%q) = %q, %v, want %q, nil", name, got, err, want)
	}
}
