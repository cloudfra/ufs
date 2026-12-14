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

package ufs

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// The nest does not implement [types.ListFilenames]: the files it can report it
// reports through ReadDir, mounts and archive content directories included, so
// [ops.List] and [ops.ListFiles] walk the same listings the nest shows, in the
// lexical order they promise. These tests pin that view, and the names a listing
// refuses instead of answering with nothing.

// assertListed checks a listing of dir against what the nest shows there.
func assertListed(tb testing.TB, list func(fs.FS, string) ([]string, error), fsys fs.FS, dir string, want []string) {
	tb.Helper()
	got, err := list(fsys, dir)
	if err != nil {
		tb.Fatalf("listing %q = %v, want nil", dir, err)
	}
	if !slices.Equal(got, want) {
		tb.Errorf("listing %q = %q, want %q", dir, got, want)
	}
}

// TestNestFSListThroughMount lists a nest whose mount holds the deeper levels:
// the mount point and the directories below it are listed as directories of this
// nest, with the mount point in front of every name.
func TestNestFSListThroughMount(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "m/here/file.txt", []byte("mounted"))
	writeTestFile(t, fsys, "m/top.txt", []byte("mounted top"))
	writeTestFile(t, fsys, "base.txt", []byte("base"))

	assertListed(t, ops.List, fsys, ".", []string{"base.txt", "m", "m/here", "m/here/file.txt", "m/top.txt"})
	assertListed(t, ops.ListFiles, fsys, ".", []string{"base.txt", "m/here/file.txt", "m/top.txt"})
	assertListed(t, ops.ListFiles, fsys, "m/here", []string{"m/here/file.txt"})
}

// TestNestFSListMountHidesBase lists a name the file system below the nest also
// holds: the mount covers it, so what the base keeps below the mount point is
// neither listed once nor listed twice.
func TestNestFSListMountHidesBase(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ufsTesting.Must(t, osutil.MkdirAll(filepath.Join(dir, "m")))
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "m", "hidden.txt"), []byte("below the mount")))
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "kept.txt"), []byte("base")))

	fsys, err := NewFSBuilder(dir).MountFS("m", mustBaseFS(t, "memory://")).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "m/shown.txt", []byte("mounted"))

	assertListed(t, ops.List, fsys, ".", []string{"kept.txt", "m", "m/shown.txt"})
	assertListed(t, ops.ListFiles, fsys, ".", []string{"kept.txt", "m/shown.txt"})
}

// TestNestFSListArchive lists a nest holding an archive: the archive is a file
// and the content directory the nest mounts for it is a directory, so List
// shows both and ListFiles shows the archive and the file inside the content
// directory but not the content directory itself.
func TestNestFSListArchive(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "data.zip"), makeTestZip(t, "inside")))
	fsys := mustNestFS(t, dir)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	assertListed(t, ops.List, fsys, ".", []string{"data.zip", "data.zip.d", "data.zip.d/in.txt"})
	assertListed(t, ops.ListFiles, fsys, ".", []string{"data.zip", "data.zip.d/in.txt"})
	assertListed(t, ops.ListFiles, fsys, "data.zip.d", []string{"data.zip.d/in.txt"})
}

// TestNestFSListNestedNest lists a nest mounted in a nest: a file below two
// mounts carries both mount points, and the inner mount point is a directory of
// the outer listing.
func TestNestFSListNestedNest(t *testing.T) {
	t.Parallel()
	inner, err := New(t.Context(), "memory://?deep=memory://")
	ufsTesting.Must(t, err)
	outer, err := NewFSBuilder("memory://").MountFS("m", inner).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, outer))
	writeTestFile(t, outer, "m/deep/file.txt", []byte("two mounts down"))

	assertListed(t, ops.List, outer, ".", []string{"m", "m/deep", "m/deep/file.txt"})
	assertListed(t, ops.ListFiles, outer, ".", []string{"m/deep/file.txt"})
	assertListed(t, ops.ListFiles, outer, "m/deep", []string{"m/deep/file.txt"})
}

// TestNestFSListInvalidName asks for a listing of a name that is not a place in
// the file system. An empty name names no file system at all, and the listing
// used to answer it with nothing and no error because the entry it could not
// read was the one it was rooted at; a listing of the nest's root keeps working.
func TestNestFSListInvalidName(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	for _, list := range []func(fs.FS, string) ([]string, error){ops.List, ops.ListFiles} {
		for _, name := range []string{"", "/", "/abs", "..", "../outside", "m/../here", "m/./here"} {
			got, err := list(fsys, name)
			if !errors.Is(err, fs.ErrInvalid) {
				t.Errorf("listing %q = %q, %v, want fs.ErrInvalid", name, got, err)
				continue
			}
			var pathErr *fs.PathError
			if errors.As(err, &pathErr) {
				if pathErr.Path != name {
					t.Errorf("listing %q reported the path %q, want the name the caller used", name, pathErr.Path)
				}
				if pathErr.Op != string(types.OpReadDir) {
					t.Errorf("listing %q reported %q, want %q", name, pathErr.Op, types.OpReadDir)
				}
			}
		}
	}
	assertListed(t, ops.ListFiles, fsys, ".", nil)
}

// TestNestFSListMissing reports a directory that is not there rather than an
// empty listing, whether it is asked of the nest or below a mount.
func TestNestFSListMissing(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	for _, name := range []string{"missing", "m/missing"} {
		if _, err := ops.ListFiles(fsys, name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("listing %q = %v, want fs.ErrNotExist", name, err)
		}
	}
}

// TestNestFSListClosedNest checks the state that is refused before any file
// system is asked, at the nest and below a mount. The root is asked for as well:
// it is the one name a listing does not report, and that used to be why a
// listing of a nest that cannot be read answered a nest with nothing in it.
func TestNestFSListClosedNest(t *testing.T) {
	t.Parallel()
	for _, dir := range []string{"here", "."} {
		refusedWhenClosed(t, func(fsys FS) error {
			_, err := ops.ListFiles(fsys, dir)
			return err
		})
		refusedWhenClosed(t, func(fsys FS) error {
			_, err := ops.List(fsys, dir)
			return err
		})
	}

	fsys, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	ufsTesting.Must(t, fsys.Close())
	if _, err := ops.ListFiles(fsys, "m/here"); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("listing m/here of a closed nest = %v, want fs.ErrClosed", err)
	}
}
