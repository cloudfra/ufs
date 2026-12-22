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

package ops_test

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/ops"
	"github.com/google/go-cmp/cmp"
)

// setupListFS creates a memFS with: a.txt, dir/b.txt, dir/c.txt.
func setupListFS(t *testing.T) types.WriteFS {
	t.Helper()
	fsys, err := newMemFS("memory://test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := fsys.Close(); err != nil {
			t.Errorf("Close() = %v", err)
		}
	})
	if err := fsys.MkdirAll("dir", fs.ModePerm); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "dir/b.txt", "dir/c.txt"} {
		f, err := fsys.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return fsys
}

// --- List ---

func TestList(t *testing.T) {
	fsys := setupListFS(t)

	got, err := ops.List(fsys, pathutil.CwdPath)
	if err != nil {
		t.Fatalf("List() = %v, want nil", err)
	}
	want := []string{"a.txt", "dir", "dir/b.txt", "dir/c.txt"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("List() mismatch (-want +got):\n%s", diff)
	}
}

func TestListSubdir(t *testing.T) {
	fsys := setupListFS(t)

	got, err := ops.List(fsys, "dir")
	if err != nil {
		t.Fatalf("List(dir) = %v, want nil", err)
	}
	want := []string{"dir", "dir/b.txt", "dir/c.txt"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("List(dir) mismatch (-want +got):\n%s", diff)
	}
}

// --- ListFiles ---

func TestListFiles(t *testing.T) {
	fsys := setupListFS(t)

	got, err := ops.ListFiles(fsys, pathutil.CwdPath)
	if err != nil {
		t.Fatalf("ListFiles() = %v, want nil", err)
	}
	want := []string{"a.txt", "dir/b.txt", "dir/c.txt"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ListFiles() mismatch (-want +got):\n%s", diff)
	}
}

// listFilenamesFS implements the optional ListFilenames interface.
type listFilenamesFS struct {
	types.WriteFS
	files []string
}

func (lf *listFilenamesFS) ListFilenames(_ string) ([]string, error) {
	return lf.files, nil
}

func TestListFilesInterface(t *testing.T) {
	inner, err := newMemFS("memory://test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := inner.Close(); err != nil {
			t.Errorf("failed to close inner FS: %v", err)
		}
	}()

	want := []string{"fast.txt", "path.txt"}
	fsys := &listFilenamesFS{WriteFS: inner, files: want}

	got, err := ops.ListFiles(fsys, pathutil.CwdPath)
	if err != nil {
		t.Fatalf("ListFiles() via interface = %v, want nil", err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ListFiles() via interface mismatch (-want +got):\n%s", diff)
	}
}

// TestListUnreadableRoot checks that a listing of a directory the file system
// cannot read is refused rather than answered with nothing in it, whether the
// walk fails at the Stat or at the ReadDir of that directory. The directory a
// listing is rooted at is the one entry it drops for being the root, which is
// where it used to drop the failure too.
func TestListUnreadableRoot(t *testing.T) {
	inner := setupRootTestFS(t)

	for _, broken := range []struct {
		what string
		fsys fs.FS
	}{
		{"cannot describe it", unreadableRootFS{inner}},
		{"cannot read it", unreadableDirFS{inner}},
	} {
		for _, list := range []struct {
			what string
			call func(fs.FS, string) ([]string, error)
		}{
			{"List", ops.List},
			{"ListFiles", ops.ListFiles},
		} {
			got, err := list.call(broken.fsys, pathutil.CwdPath)
			if !errors.Is(err, fs.ErrClosed) {
				t.Errorf("%s of a file system that %s = %q, %v, want %v",
					list.what, broken.what, got, err, fs.ErrClosed)
			}
			if len(got) != 0 {
				t.Errorf("%s of a file system that %s reported %q, want nothing",
					list.what, broken.what, got)
			}
			var pathErr *fs.PathError
			if errors.As(err, &pathErr) && pathErr.Path != pathutil.CwdPath {
				t.Errorf("%s of a file system that %s named %q, want %q",
					list.what, broken.what, pathErr.Path, pathutil.CwdPath)
			}
		}
	}
}
