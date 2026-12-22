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
	"archive/zip"
	"errors"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/decorators/readonlyfs"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/drivers/wrappers/readwrapfs"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/ops"
	"github.com/google/go-cmp/cmp"
)

func TestWalk(t *testing.T) {
	fsys := setupListFS(t)

	var got []string
	err := ops.Walk(fsys, pathutil.CwdPath, ops.WalkArgs{}, func(name string) error {
		got = append(got, name)
		return nil
	})
	if err != nil {
		t.Fatalf("Walk() = %v, want nil", err)
	}
	want := []string{"a.txt", "dir/b.txt", "dir/c.txt"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Walk() mismatch (-want +got):\n%s", diff)
	}
}

func TestWalkExcludeDirectoryNil(t *testing.T) {
	fsys := setupListFS(t)

	var got []string
	err := ops.Walk(fsys, pathutil.CwdPath, ops.WalkArgs{ExcludeDirectory: nil}, func(name string) error {
		got = append(got, name)
		return nil
	})
	if err != nil {
		t.Fatalf("Walk() = %v, want nil", err)
	}
	want := []string{"a.txt", "dir/b.txt", "dir/c.txt"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Walk() nil ExcludeDirectory mismatch (-want +got):\n%s", diff)
	}
}

func TestWalkExcludeDirectoryExact(t *testing.T) {
	fsys := setupListFS(t)

	var got []string
	err := ops.Walk(fsys, pathutil.CwdPath, ops.WalkArgs{ExcludeDirectory: []string{"dir"}}, func(name string) error {
		got = append(got, name)
		return nil
	})
	if err != nil {
		t.Fatalf("Walk() = %v, want nil", err)
	}
	want := []string{"a.txt"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Walk() ExcludeDirectory exact mismatch (-want +got):\n%s", diff)
	}
}

func TestWalkExcludeDirectoryGlob(t *testing.T) {
	fsys := setupListFS(t)

	var got []string
	err := ops.Walk(fsys, pathutil.CwdPath, ops.WalkArgs{ExcludeDirectory: []string{"d*"}}, func(name string) error {
		got = append(got, name)
		return nil
	})
	if err != nil {
		t.Fatalf("Walk() = %v, want nil", err)
	}
	want := []string{"a.txt"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Walk() ExcludeDirectory glob mismatch (-want +got):\n%s", diff)
	}
}

func TestWalkExcludeDirectoryBadPattern(t *testing.T) {
	fsys := setupListFS(t)

	err := ops.Walk(fsys, pathutil.CwdPath, ops.WalkArgs{ExcludeDirectory: []string{"["}}, func(string) error {
		return nil
	})
	if !errors.Is(err, path.ErrBadPattern) {
		t.Fatalf("Walk() = %v, want an error wrapping %v", err, path.ErrBadPattern)
	}
	// ExcludeDirectory patterns are [path.Match] globs, not regular expressions,
	// so the error must not call one.
	if !strings.Contains(err.Error(), "glob pattern") {
		t.Errorf("Walk() error = %q, want it to name the pattern a glob", err)
	}
}

func TestWalkIncludeMountedArchiveDefault(t *testing.T) {
	nfs := setupNestFSWithArchive(t)

	var got []string
	err := ops.Walk(nfs, pathutil.CwdPath, ops.WalkArgs{}, func(name string) error {
		got = append(got, name)
		return nil
	})
	if err != nil {
		t.Fatalf("Walk() = %v, want nil", err)
	}
	// data.zip.d is a virtual archive-mount dir and must be skipped by default.
	want := []string{"data.zip", "readme.txt"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Walk() default (no archives) mismatch (-want +got):\n%s", diff)
	}
}

// TestWalkSkipsMountedArchiveThroughWrapper verifies that a file system
// wrapped around the nested file system still lets Walk skip archive
// directories.
func TestWalkSkipsMountedArchiveThroughWrapper(t *testing.T) {
	testCases := []struct {
		name string
		wrap func(t *testing.T, fsys types.WriteFS) fs.FS
	}{
		{name: "readOnly", wrap: func(_ *testing.T, fsys types.WriteFS) fs.FS { return readonlyfs.New(fsys) }},
		{name: "readWrap", wrap: func(_ *testing.T, fsys types.WriteFS) fs.FS { return readwrapfs.FromFS(fsys) }},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fsys := tc.wrap(t, setupNestFSWithArchive(t))

			var got []string
			err := ops.Walk(fsys, pathutil.CwdPath, ops.WalkArgs{}, func(name string) error {
				got = append(got, name)
				return nil
			})
			if err != nil {
				t.Fatalf("Walk() = %v, want nil", err)
			}
			want := []string{"data.zip", "readme.txt"}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("Walk() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestWalkIncludeMountedArchive(t *testing.T) {
	nfs := setupNestFSWithArchive(t)

	var got []string
	err := ops.Walk(nfs, pathutil.CwdPath, ops.WalkArgs{IncludeMountedArchive: true}, func(name string) error {
		got = append(got, name)
		return nil
	})
	if err != nil {
		t.Fatalf("Walk() = %v, want nil", err)
	}
	// With IncludeMountedArchive the walk descends into data.zip.d.
	want := []string{"data.zip", "data.zip.d/inside.txt", "readme.txt"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Walk() IncludeMountedArchive mismatch (-want +got):\n%s", diff)
	}
}

func TestWalkCallbackError(t *testing.T) {
	fsys := setupListFS(t)
	sentinel := errors.New("stop")

	count := 0
	err := ops.Walk(fsys, pathutil.CwdPath, ops.WalkArgs{}, func(_ string) error {
		count++
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Errorf("Walk() = %v, want sentinel error", err)
	}
	if count != 1 {
		t.Errorf("callback called %d times, want 1", count)
	}
}

// TestWalkNestFSRegularSubdirNotSkipped verifies that a real subdirectory inside
// a nestFS is descended into even when IncludeMountedArchive is false.
func TestWalkNestFSRegularSubdirNotSkipped(t *testing.T) {
	dir := t.TempDir()

	if err := osutil.MkdirAll(filepath.Join(dir, "subdir")); err != nil {
		t.Fatal(err)
	}
	if err := osutil.WriteFile(filepath.Join(dir, "subdir", "nested.txt"), []byte("nested")); err != nil {
		t.Fatal(err)
	}

	zipPath := filepath.Join(dir, "data.zip")
	zf, err := osutil.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, err := zw.Create("inside.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, "content"); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zf.Close(); err != nil {
		t.Fatal(err)
	}

	nfs, err := ufs.New(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := nfs.Close(); err != nil {
			t.Errorf("nfs.Close() = %v", err)
		}
	})

	var got []string
	err = ops.Walk(nfs, pathutil.CwdPath, ops.WalkArgs{}, func(name string) error {
		got = append(got, name)
		return nil
	})
	if err != nil {
		t.Fatalf("Walk() = %v, want nil", err)
	}
	// Real subdir must be descended; archive-mount dir must be skipped.
	want := []string{"data.zip", "subdir/nested.txt"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Walk() regular subdir mismatch (-want +got):\n%s", diff)
	}
}

// TestWalkUnreadableRoot checks that Walk reports a directory it cannot read
// instead of walking nothing, the way List and ForEachFilename do. This is the
// entry point that never checked the name it was given, so a file system that
// cannot read the directory Walk starts at used to answer a walk of no file and
// no error for any name at all.
func TestWalkUnreadableRoot(t *testing.T) {
	inner := setupRootTestFS(t)

	for _, broken := range []struct {
		what string
		fsys fs.FS
	}{
		{"cannot describe it", unreadableRootFS{inner}},
		{"cannot read it", unreadableDirFS{inner}},
	} {
		called := false
		err := ops.Walk(broken.fsys, pathutil.CwdPath, ops.WalkArgs{}, func(string) error {
			called = true
			return nil
		})
		if !errors.Is(err, fs.ErrClosed) {
			t.Errorf("Walk of a file system that %s = %v, want %v", broken.what, err, fs.ErrClosed)
		}
		if called {
			t.Errorf("Walk of a file system that %s called f", broken.what)
		}
	}
}
