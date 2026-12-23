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
	"github.com/google/go-cmp/cmp"
)

// createStagedTestFS is what the CreateStaged cases need: the method under
// test, MkdirAll and Create to lay out the directory they write into, and
// ReadDir and ReadFile to see what is left of it.
type createStagedTestFS interface {
	types.SimpleFS
	types.CreateStagedFS
	types.CreateFileFS
	types.MkdirAllFS
	fs.ReadDirFS
	fs.ReadFileFS
}

// createStagedFS runs the conformance suite for [types.CreateStagedFS]. Its
// files are kept below "staged", apart from anything a test backend is seeded
// with. A nest answers for whatever it holds, so one that reports
// [errors.ErrUnsupported] is skipped.
func createStagedFS(t *testing.T, args Args, createFSFunc func(t *testing.T) types.SimpleFS) {
	t.Run("CreateStagedFS", func(t *testing.T) {
		requireType[types.CreateStagedFS](t, args)
		t.Parallel()
		if args.ReadOnly {
			t.Skip("a read-only file system has nothing to replace")
		}
		newFS := func(t *testing.T) createStagedTestFS {
			t.Helper()
			fsys := requireFSTypeFunc[createStagedTestFS](t, createFSFunc)(t)
			t.Cleanup(ufsTesting.ValidateClose(t, fsys))
			mkdirForTest(t, fsys, "staged")
			f, err := fsys.CreateStaged("staged/probe", 0o644)
			if errors.Is(err, errors.ErrUnsupported) {
				t.Skipf("%T cannot stage a file: %v", fsys, err)
			}
			if err != nil {
				t.Fatalf("CreateStaged(staged/probe) = %v, want nil", err)
			}
			if err := f.Abort(); err != nil {
				t.Fatalf("Abort() = %v, want nil", err)
			}
			return fsys
		}

		t.Run("Create", func(t *testing.T) {
			t.Parallel()
			fsys := newFS(t)
			f := stageForTest(t, fsys, "staged/f.txt", "new")
			if _, err := fsys.ReadFile("staged/f.txt"); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("ReadFile() before Close = %v, want ErrNotExist", err)
			}
			if err := f.Sync(); err != nil && !errors.Is(err, errors.ErrUnsupported) {
				t.Errorf("Sync() = %v, want nil or ErrUnsupported", err)
			}
			if err := f.Close(); err != nil {
				t.Fatalf("Close() = %v, want nil", err)
			}
			if err := f.Abort(); err != nil {
				t.Errorf("Abort() after Close = %v, want nil", err)
			}
			assertFileContent(t, fsys, "staged/f.txt", "new")
			assertStagedNames(t, fsys, "f.txt")
		})

		t.Run("Replace", func(t *testing.T) {
			t.Parallel()
			fsys := newFS(t)
			WriteFile(t, fsys, "staged/f.txt", "the longer old content")
			f := stageForTest(t, fsys, "staged/f.txt", "new")
			assertFileContent(t, fsys, "staged/f.txt", "the longer old content")
			if err := f.Close(); err != nil {
				t.Fatalf("Close() = %v, want nil", err)
			}
			assertFileContent(t, fsys, "staged/f.txt", "new")
			assertStagedNames(t, fsys, "f.txt")
		})

		t.Run("Abort", func(t *testing.T) {
			t.Parallel()
			fsys := newFS(t)
			WriteFile(t, fsys, "staged/old.txt", "old")
			for _, name := range []string{"staged/old.txt", "staged/new.txt"} {
				f := stageForTest(t, fsys, name, "half")
				if err := f.Abort(); err != nil {
					t.Errorf("Abort() of %q = %v, want nil", name, err)
				}
				if err := f.Close(); !errors.Is(err, fs.ErrClosed) {
					t.Errorf("Close() of %q after Abort = %v, want ErrClosed", name, err)
				}
			}
			assertFileContent(t, fsys, "staged/old.txt", "old")
			assertStagedNames(t, fsys, "old.txt")
		})

		t.Run("Directory", func(t *testing.T) {
			t.Parallel()
			if args.Bucket {
				t.Skip("a file system with no explicit directories may hold a file and a directory of one name")
			}
			fsys := newFS(t)
			mkdirForTest(t, fsys, "staged/dir")
			if _, err := fsys.CreateStaged("staged/dir", 0o644); err == nil {
				t.Error("CreateStaged over a directory = nil, want an error")
			}
			assertStagedNames(t, fsys, "dir")
		})

		t.Run("MissingParent", func(t *testing.T) {
			t.Parallel()
			if args.Bucket {
				t.Skip("a file system with no explicit directories has no parent to be missing")
			}
			fsys := newFS(t)
			if _, err := fsys.CreateStaged("staged/missing/f.txt", 0o644); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("CreateStaged under a missing directory = %v, want ErrNotExist", err)
			}
		})

		t.Run("InvalidPaths", func(t *testing.T) {
			t.Parallel()
			fsys := newFS(t)
			for _, name := range append([]string{"."}, invalidPaths...) {
				_, err := fsys.CreateStaged(name, 0o644)
				if _, ok := errors.AsType[*fs.PathError](err); !ok || !errors.Is(err, fs.ErrInvalid) {
					t.Errorf("CreateStaged(%q) = %v, want an *fs.PathError wrapping ErrInvalid", name, err)
				}
			}
		})
	})
}

// stageForTest stages content for name without closing the file.
func stageForTest(t *testing.T, fsys types.CreateStagedFS, name, content string) types.StagedFile {
	t.Helper()
	f, err := fsys.CreateStaged(name, 0o644)
	if err != nil {
		t.Fatalf("CreateStaged(%q) = %v, want nil", name, err)
	}
	if _, err := f.WriteString(content); err != nil {
		t.Fatalf("WriteString() to %q = %v, want nil", name, err)
	}
	return f
}

// assertStagedNames checks that the directory the cases write into holds want
// and nothing that staging left behind.
func assertStagedNames(t *testing.T, fsys fs.ReadDirFS, want ...string) {
	t.Helper()
	entries, err := fsys.ReadDir("staged")
	if err != nil {
		t.Fatalf("ReadDir(staged) = %v, want nil", err)
	}
	got := make([]string, 0, len(entries))
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the directory after staging differs (-want +got):\n%s", diff)
	}
}
