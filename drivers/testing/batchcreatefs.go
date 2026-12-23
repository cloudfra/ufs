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
	"fmt"
	"io/fs"
	"runtime"
	"sync"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// BatchCreate verifies [ops.BatchCreate], which uses the file system's own
// BatchCreate when it has one: files are written with their parent
// directories, replace existing files, and a name that is invalid or repeated
// fails before anything is written. A batch stopped by a failing write is
// best effort and may have left part of it written, in an order a caller
// cannot predict, so a file system that writes one file at a time is never
// asked what a failure left behind. One that writes the whole batch itself is
// asked to write nothing when it refuses the batch, which is what a file
// system with one operation for a whole batch does. Its files are kept below
// "bc", apart from anything a test backend is seeded with.
func BatchCreate(t *testing.T, args Args, createFS func(*testing.T) types.WriteFS) {
	t.Run("BatchCreate", func(t *testing.T) {
		t.Parallel()

		t.Run("NewFiles", func(t *testing.T) {
			t.Parallel()
			fsys := newBatchFS(t, createFS)
			err := ops.BatchCreate(fsys,
				types.BatchFile{Name: "bc/a.txt", Data: []byte("a")},
				types.BatchFile{Name: "bc/new/dir/b.txt", Data: []byte("b")},
				types.BatchFile{Name: "bc/new/empty.txt"},
			)
			if err != nil {
				t.Fatalf("BatchCreate() = %v, want nil", err)
			}
			assertBatchFiles(t, fsys, map[string]string{"bc/a.txt": "a", "bc/new/dir/b.txt": "b", "bc/new/empty.txt": ""})
			for _, dir := range []string{"bc/new", "bc/new/dir"} {
				if info, err := fsys.Stat(dir); err != nil || !info.IsDir() {
					t.Errorf("Stat(%q) = %v, %v, want a directory", dir, info, err)
				}
			}
		})

		t.Run("Replace", func(t *testing.T) {
			t.Parallel()
			fsys := newBatchFS(t, createFS)
			WriteFile(t, fsys, "bc/x.txt", "old content")
			if err := ops.BatchCreate(fsys, types.BatchFile{Name: "bc/x.txt", Data: []byte("new")}); err != nil {
				t.Fatalf("BatchCreate() = %v, want nil", err)
			}
			assertBatchFiles(t, fsys, map[string]string{"bc/x.txt": "new"})
		})

		t.Run("DuplicateName", func(t *testing.T) {
			t.Parallel()
			fsys := newBatchFS(t, createFS)
			err := ops.BatchCreate(fsys,
				types.BatchFile{Name: "bc/x.txt", Data: []byte("first")},
				types.BatchFile{Name: "bc/new/a.txt", Data: []byte("a")},
				types.BatchFile{Name: "bc/x.txt", Data: []byte("second")},
			)
			var pathErr *fs.PathError
			if !errors.Is(err, fs.ErrInvalid) || !errors.As(err, &pathErr) || pathErr.Path != "bc/x.txt" {
				t.Fatalf("BatchCreate() = %v, want an *fs.PathError for bc/x.txt wrapping %v", err, fs.ErrInvalid)
			}
			// The names are checked before the first write.
			for _, name := range []string{"bc/x.txt", "bc/new", "bc/new/a.txt"} {
				if info, err := fsys.Stat(name); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("Stat(%q) = %v, %v, want %v: a rejected batch writes nothing",
						name, info, err, fs.ErrNotExist)
				}
			}
		})

		t.Run("Empty", func(t *testing.T) {
			t.Parallel()
			fsys := newBatchFS(t, createFS)
			if err := ops.BatchCreate(fsys); err != nil {
				t.Errorf("BatchCreate() = %v, want nil", err)
			}
		})

		t.Run("DataNotKept", func(t *testing.T) {
			t.Parallel()
			fsys := newBatchFS(t, createFS)
			data := []byte("kept")
			if err := ops.BatchCreate(fsys, types.BatchFile{Name: "bc/x.txt", Data: data}); err != nil {
				t.Fatalf("BatchCreate() = %v, want nil", err)
			}
			copy(data, "XXXX")
			assertBatchFiles(t, fsys, map[string]string{"bc/x.txt": "kept"})
		})

		t.Run("Concurrent", func(t *testing.T) {
			t.Parallel()
			fsys := newBatchFS(t, createFS)
			const writers = 8
			want := map[string]string{}
			var wg sync.WaitGroup
			errs := make([]error, writers)
			for i := range writers {
				name := fmt.Sprintf("bc/w%d/f.txt", i)
				want[name] = name
				wg.Go(func() {
					errs[i] = ops.BatchCreate(fsys, types.BatchFile{Name: name, Data: []byte(name)})
				})
			}
			wg.Wait()
			if err := errors.Join(errs...); err != nil {
				t.Fatalf("BatchCreate() = %v, want nil", err)
			}
			assertBatchFiles(t, fsys, want)
		})

		for _, invalidName := range append(invalidPaths, ".") {
			t.Run(pathLabel(invalidName), func(t *testing.T) {
				t.Parallel()
				fsys := newBatchFS(t, createFS)
				err := ops.BatchCreate(fsys,
					types.BatchFile{Name: "bc/ok.txt", Data: []byte("ok")},
					types.BatchFile{Name: invalidName, Data: []byte("bad")},
				)
				var pathErr *fs.PathError
				if !errors.Is(err, fs.ErrInvalid) || !errors.As(err, &pathErr) || pathErr.Path != invalidName {
					t.Fatalf("BatchCreate(%q) = %v, want an *fs.PathError for it wrapping %v", invalidName, err, fs.ErrInvalid)
				}
				if _, err := fsys.Stat("bc/ok.txt"); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("Stat(bc/ok.txt) = %v, want %v: nothing is written before an invalid name", err, fs.ErrNotExist)
				}
			})
		}

		t.Run("Perm", func(t *testing.T) {
			t.Parallel()
			fsys := newBatchFS(t, createFS)
			// A file that names no Perm asks for 0o600. A file system
			// takes a mode where it has one to take it, and otherwise
			// the file keeps the mode its Create chose, so the exact
			// bits are only demanded of a file system that can say
			// what it set. What no file system may do is write a file
			// that cannot be read again.
			err := ops.BatchCreate(fsys,
				types.BatchFile{Name: "bc/default.txt", Data: []byte("default")},
				types.BatchFile{Name: "bc/mode.txt", Data: []byte("mode"), Perm: 0o600},
			)
			if err != nil {
				t.Fatalf("BatchCreate() = %v, want nil", err)
			}
			assertBatchFiles(t, fsys, map[string]string{"bc/default.txt": "default", "bc/mode.txt": "mode"})
			chmodFS, canChmod := fsys.(types.ChmodFS)
			if !canChmod {
				return
			}
			// The exact bits are asked only of a file system that
			// answers Chmod for the very file BatchCreate wrote: a
			// nest may implement Chmod while the file system holding
			// the name cannot, and there the file keeps the mode
			// Create chose, as allowed above. Setting mode.txt to
			// the mode the batch already asked for changes nothing.
			if err := chmodFS.Chmod("bc/mode.txt", 0o600); err != nil {
				return
			}
			// Windows keeps only the read-only bit of a mode, so there
			// writability is all that may be asked of the mode.
			windows := runtime.GOOS == "windows"
			for _, name := range []string{"bc/default.txt", "bc/mode.txt"} {
				info, err := fsys.Stat(name)
				if err != nil {
					t.Fatalf("Stat(%q) = %v", name, err)
				}
				if windows {
					if info.Mode().Perm()&0o200 == 0 {
						t.Errorf("mode of %q = %v, want it writable by its owner", name, info.Mode().Perm())
					}
					continue
				}
				if info.Mode().Perm() != 0o600 {
					t.Errorf("mode of %q = %v, want 0600: a file system that can take a mode takes the named Perm and the zero default alike", name, info.Mode().Perm())
				}
			}
		})

		if args.Bucket {
			return
		}
		conflicts := []struct {
			name     string
			conflict string
		}{
			{name: "DirectoryAtName", conflict: "bc/dir"},
			{name: "DirectoryWithDataAtName", conflict: "bc/full"},
			{name: "FileAtParent", conflict: "bc/file.txt/x.txt"},
		}
		for _, tc := range conflicts {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				fsys := newBatchFS(t, createFS)
				mkdirForTest(t, fsys, "bc/dir")
				mkdirForTest(t, fsys, "bc/full")
				WriteFile(t, fsys, "bc/full/inside.txt", "inside")
				WriteFile(t, fsys, "bc/file.txt", "file")
				err := ops.BatchCreate(fsys,
					types.BatchFile{Name: "bc/first.txt", Data: []byte("first")},
					types.BatchFile{Name: tc.conflict, Data: []byte("conflict")},
				)
				if err == nil {
					t.Fatalf("BatchCreate(%q) = nil, want an error", tc.conflict)
				}
				if info, err := fsys.Stat("bc/dir"); err != nil || !info.IsDir() {
					t.Errorf("Stat(bc/dir) = %v, %v, want a directory", info, err)
				}
				assertBatchFiles(t, fsys, map[string]string{"bc/file.txt": "file", "bc/full/inside.txt": "inside"})
				if _, ok := fsys.(types.BatchCreateFS); !ok {
					return
				}
				if _, err := fsys.Stat("bc/first.txt"); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("Stat(bc/first.txt) = %v, want %v: a failed batch writes nothing", err, fs.ErrNotExist)
				}
			})
		}

		// One batch cannot hold both a file and a file below that name, in
		// either order.
		nested := []struct {
			name  string
			files []types.BatchFile
		}{
			{
				name: "FileThenBelowIt",
				files: []types.BatchFile{
					{Name: "bc/first.txt", Data: []byte("first")},
					{Name: "bc/x.txt", Data: []byte("file")},
					{Name: "bc/x.txt/a.txt", Data: []byte("below")},
				},
			},
			{
				name: "BelowItThenFile",
				files: []types.BatchFile{
					{Name: "bc/first.txt", Data: []byte("first")},
					{Name: "bc/x.txt/a.txt", Data: []byte("below")},
					{Name: "bc/x.txt", Data: []byte("file")},
				},
			},
		}
		for _, tc := range nested {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				fsys := newBatchFS(t, createFS)
				err := ops.BatchCreate(fsys, tc.files...)
				if err == nil {
					t.Fatalf("BatchCreate(%q, %q) = nil, want an error", tc.files[1].Name, tc.files[2].Name)
				}
				if info, err := fsys.Stat("bc"); err != nil || !info.IsDir() {
					t.Errorf("Stat(bc) = %v, %v, want a directory", info, err)
				}
				if _, ok := fsys.(types.BatchCreateFS); !ok {
					return
				}
				for _, name := range []string{"bc/first.txt", "bc/x.txt", "bc/x.txt/a.txt"} {
					if info, err := fsys.Stat(name); !errors.Is(err, fs.ErrNotExist) {
						t.Errorf("Stat(%q) = %v, %v, want %v: a failed batch writes nothing",
							name, info, err, fs.ErrNotExist)
					}
				}
			})
		}
	})
}

// newBatchFS returns a file system from createFS with the directory "bc".
func newBatchFS(t *testing.T, createFS func(*testing.T) types.WriteFS) types.WriteFS {
	t.Helper()
	fsys := createFS(t)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	mkdirForTest(t, fsys, "bc")
	return fsys
}

// assertBatchFiles checks that each file in want has its content.
func assertBatchFiles(t *testing.T, fsys types.WriteFS, want map[string]string) {
	t.Helper()
	for name, content := range want {
		data, err := fsys.ReadFile(name)
		if err != nil {
			t.Errorf("ReadFile(%q) = %v, want nil", name, err)
			continue
		}
		if string(data) != content {
			t.Errorf("ReadFile(%q) = %q, want %q", name, data, content)
		}
	}
}
