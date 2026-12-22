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
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// The nest does not implement [types.ForEachFilenameIter] or
// [types.ForEachFileInfoIter]: every file it can report, it reports through
// ReadDir, including the mounts and the content directories of the archives it
// mounts, so the streaming fallback in [ops.ForEachFilename] and
// [ops.ForEachFileInfo] walks the same entries the nest already shows. What has
// to hold is that a walk keeps the nest's view: names stay paths of the nest
// with the mount point in front of them, a mount covers what the file system
// below keeps at the same name, and a walk of the nest's root reports an
// archive as a file and its content directory as a directory. These tests pin
// that view, and the errors a walk reports when it cannot start.

// walkedNames returns what a walk of dir reported, in the order it reported
// them. It goes through [ops.ForEachFilename], which is how a caller walks a
// nest.
func walkedNames(tb testing.TB, fsys fs.FS, dir string) []string {
	tb.Helper()
	var names []string
	err := ops.ForEachFilename(fsys, dir, func(name string) error {
		names = append(names, name)
		return nil
	})
	if err != nil {
		tb.Fatalf("ForEachFilename(%q) = %v, want nil", dir, err)
	}
	return names
}

// assertWalked checks the whole list a walk reported. The walk is lexical
// because it is a [fs.WalkDir] of the nest, not a listing of the mounts in the
// order they were mounted.
func assertWalked(tb testing.TB, fsys fs.FS, dir string, want []string) {
	tb.Helper()
	if got := walkedNames(tb, fsys, dir); !slices.Equal(got, want) {
		tb.Errorf("ForEachFilename(%q) = %q, want %q", dir, got, want)
	}
}

// failingListFS cannot list anything, the way a mount whose store went away
// cannot: the walk must report that rather than treat the mount as empty.
type failingListFS struct {
	types.WriteFS
}

func (failingListFS) ReadDir(string) ([]fs.DirEntry, error) {
	return nil, &fs.PathError{Op: string(types.OpReadDir), Path: pathutil.CwdPath, Err: fs.ErrClosed}
}

// TestNestFSForEachFilename walks a nest with no mount: only files are reported,
// the directory walked is not reported itself, and the names are the nest's own.
func TestNestFSForEachFilename(t *testing.T) {
	t.Parallel()
	fsys := mustNestFS(t, "memory://")
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	ufsTesting.Must(t, fsys.MkdirAll("here/deep", fs.ModePerm))
	writeTestFile(t, fsys, "top.txt", []byte("top"))
	writeTestFile(t, fsys, "here/other.txt", []byte("other"))
	writeTestFile(t, fsys, "here/deep/file.txt", []byte("deep"))

	assertWalked(t, fsys, ".", []string{"here/deep/file.txt", "here/other.txt", "top.txt"})
	assertWalked(t, fsys, "here", []string{"here/deep/file.txt", "here/other.txt"})
}

// TestNestFSForEachFilenameThroughMount walks a nest whose mount holds the
// deeper levels: the names come back under the mount point, because they are
// paths in this nest, and the mount point is walked as the root of the mounted
// file system.
func TestNestFSForEachFilenameThroughMount(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "m/here/file.txt", []byte("mounted"))
	writeTestFile(t, fsys, "m/top.txt", []byte("mounted top"))
	writeTestFile(t, fsys, "base.txt", []byte("base"))

	assertWalked(t, fsys, ".", []string{"base.txt", "m/here/file.txt", "m/top.txt"})
	assertWalked(t, fsys, "m", []string{"m/here/file.txt", "m/top.txt"})
	assertWalked(t, fsys, "m/here", []string{"m/here/file.txt"})
}

// TestNestFSForEachFilenameMountHidesBase asks about a name that the file system
// below the nest also holds: the mount covers it, so what the base keeps below
// the mount point is not part of this nest and must not be reported, once or
// twice.
func TestNestFSForEachFilenameMountHidesBase(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ufsTesting.Must(t, osutil.MkdirAll(filepath.Join(dir, "m")))
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "m", "hidden.txt"), []byte("below the mount")))
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "kept.txt"), []byte("base")))

	fsys, err := NewFSBuilder(dir).MountFS("m", mustBaseFS(t, "memory://")).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "m/shown.txt", []byte("mounted"))

	assertWalked(t, fsys, ".", []string{"kept.txt", "m/shown.txt"})
	assertWalked(t, fsys, "m", []string{"m/shown.txt"})
}

// TestNestFSForEachFilenameArchive walks a nest holding an archive: the archive
// is a file of the host and is reported as one, and the content directory the
// nest mounts for it is walked as a directory, which is what Stat and ReadDir
// already say about it.
func TestNestFSForEachFilenameArchive(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "data.zip"), makeTestZip(t, "inside")))
	fsys := mustNestFS(t, dir)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	assertWalked(t, fsys, ".", []string{"data.zip", "data.zip.d/in.txt"})
	assertWalked(t, fsys, "data.zip.d", []string{"data.zip.d/in.txt"})
}

// TestNestFSForEachFilenameNestedNest walks a nest mounted in a nest: a file
// below two mounts is named by the mount points of both, in order from the nest
// being walked.
func TestNestFSForEachFilenameNestedNest(t *testing.T) {
	t.Parallel()
	inner, err := New(t.Context(), "memory://?deep=memory://")
	ufsTesting.Must(t, err)
	outer, err := NewFSBuilder("memory://").MountFS("m", inner).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, outer))
	writeTestFile(t, outer, "m/deep/file.txt", []byte("two mounts down"))

	assertWalked(t, outer, ".", []string{"m/deep/file.txt"})
	assertWalked(t, outer, "m", []string{"m/deep/file.txt"})
	assertWalked(t, outer, "m/deep", []string{"m/deep/file.txt"})
}

// TestNestFSForEachFilenameOfNameIsFile walks a name that is a file: the walk
// reports that file alone, whether it is held by the nest or below a mount.
func TestNestFSForEachFilenameOfNameIsFile(t *testing.T) {
	t.Parallel()
	fsys := mustNestFS(t, "memory://")
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "top.txt", []byte("top"))

	fsysMounted, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsysMounted))
	writeTestFile(t, fsysMounted, "m/under.txt", []byte("under"))

	assertWalked(t, fsys, "top.txt", []string{"top.txt"})
	assertWalked(t, fsysMounted, "m/under.txt", []string{"m/under.txt"})
}

// TestNestFSForEachFilenameStops checks that an error from f ends the walk and
// is reported as it is, so a caller that stops early does not walk a whole file
// system it no longer needs.
func TestNestFSForEachFilenameStops(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "m/one.txt", []byte("one"))
	writeTestFile(t, fsys, "m/two.txt", []byte("two"))
	writeTestFile(t, fsys, "m/three.txt", []byte("three"))

	wantErr := errors.New("no more")
	var seen []string
	err = ops.ForEachFilename(fsys, "m", func(name string) error {
		seen = append(seen, name)
		if len(seen) == 2 {
			return wantErr
		}
		return nil
	})
	if !errors.Is(err, wantErr) {
		t.Errorf("ForEachFilename(m) = %v, want %v", err, wantErr)
	}
	if want := []string{"m/one.txt", "m/three.txt"}; !slices.Equal(seen, want) {
		t.Errorf("the walk reported %q, want it to stop after %q", seen, want)
	}
}

// TestNestFSForEachFilenameFailingMount checks that a mount that cannot list
// stops the walk with its error, rather than looking like a directory with no
// files in it.
func TestNestFSForEachFilenameFailingMount(t *testing.T) {
	t.Parallel()
	fsys, err := NewFSBuilder("memory://").
		MountFS("m", failingListFS{mustBaseFS(t, "memory://")}).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	err = ops.ForEachFilename(fsys, "m", func(string) error { return nil })
	if !errors.Is(err, fs.ErrClosed) {
		t.Fatalf("ForEachFilename(m) = %v, want fs.ErrClosed", err)
	}
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) && pathErr.Path != "m" {
		t.Errorf("ForEachFilename(m) reported the path %q, want the name the caller used", pathErr.Path)
	}
}

// TestNestFSForEachFilenameMissing reports a directory that is not there rather
// than an empty walk, so a caller can tell the two apart.
func TestNestFSForEachFilenameMissing(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	if err := ops.ForEachFilename(fsys, "missing", func(string) error { return nil }); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ForEachFilename(missing) = %v, want fs.ErrNotExist", err)
	}
	if err := ops.ForEachFilename(fsys, "m/missing", func(string) error { return nil }); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ForEachFilename(m/missing) = %v, want fs.ErrNotExist", err)
	}
}

// TestNestFSForEachFilenameInvalidName and TestNestFSForEachFilenameClosedNest
// check the two states that are refused before any file system is asked, whether
// the walk starts at the nest or below a mount. A name that is not a path used
// to end the walk where the walk itself starts: an empty name names no file
// system, and a walk of it reports no file rather than the mistake, because the
// entry it cannot read is the one it is rooted at.
func TestNestFSForEachFilenameInvalidName(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	for _, name := range []string{"", "/", "/abs", "..", "../outside", "m/../here", "m/./here"} {
		err := ops.ForEachFilename(fsys, name, func(string) error { return nil })
		if !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("ForEachFilename(%q) = %v, want fs.ErrInvalid", name, err)
			continue
		}
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			if pathErr.Op != string(types.OpForEachFilename) {
				t.Errorf("ForEachFilename(%q) reported %q, want %q", name, pathErr.Op, types.OpForEachFilename)
			}
			if pathErr.Path != name {
				t.Errorf("ForEachFilename(%q) reported the path %q, want the name the caller used", name, pathErr.Path)
			}
		}
	}
}

func TestNestFSForEachFilenameClosedNest(t *testing.T) {
	t.Parallel()
	for _, dir := range []string{"here", "."} {
		refusedWhenClosed(t, func(fsys FS) error {
			return ops.ForEachFilename(fsys, dir, func(string) error { return nil })
		})
		refusedWhenClosed(t, func(fsys FS) error {
			return ops.ForEachFileInfo(fsys, dir, func(fs.FileInfo) error { return nil })
		})
	}

	fsys, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	ufsTesting.Must(t, fsys.Close())
	if err := ops.ForEachFilename(fsys, "m/here", func(string) error { return nil }); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("ForEachFilename(m/here) of a closed nest = %v, want fs.ErrClosed", err)
	}
}

// TestNestFSForEachFileInfo walks the same nest view handing [fs.FileInfo] to f
// instead of names: the information is the one Stat gives for the name in this
// nest, so a file below a mount and a file inside an archive are described by
// their own file systems, and the directories of the walk are not reported.
func TestNestFSForEachFileInfo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	archive := makeTestZip(t, "inside")
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "data.zip"), archive))
	fsys, err := NewFSBuilder(dir).MountFS("m", mustBaseFS(t, "memory://")).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "m/here/file.txt", []byte("mounted"))

	type seenFile struct {
		name string
		size int64
	}
	var seen []seenFile
	err = ops.ForEachFileInfo(fsys, ".", func(info fs.FileInfo) error {
		if info.IsDir() {
			return errors.New("the walk reported the directory " + info.Name())
		}
		seen = append(seen, seenFile{name: info.Name(), size: info.Size()})
		return nil
	})
	ufsTesting.Must(t, err)
	// Lexical over the nest, with the mounted file and the file inside the
	// archive described by the file systems that hold them.
	want := []seenFile{
		{name: "data.zip", size: int64(len(archive))},
		{name: "in.txt", size: int64(len("inside"))},
		{name: "file.txt", size: int64(len("mounted"))},
	}
	if !slices.Equal(seen, want) {
		t.Errorf("ForEachFileInfo(.) reported %v, want %v", seen, want)
	}
}

// TestNestFSForEachFileInfoInvalidName checks that the walk of FileInfo refuses
// the names that name no place in the file system, under its own operation and
// naming the name the caller used, as [ops.ForEachFilename] does.
func TestNestFSForEachFileInfoInvalidName(t *testing.T) {
	t.Parallel()
	fsys := mustNestFS(t, "memory://")
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	for _, name := range []string{"", "/", "/abs", "..", "../outside", "m/../here", "m/./here"} {
		err := ops.ForEachFileInfo(fsys, name, func(fs.FileInfo) error { return nil })
		if !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("ForEachFileInfo(%q) = %v, want fs.ErrInvalid", name, err)
			continue
		}
		var pathErr *fs.PathError
		if !errors.As(err, &pathErr) {
			t.Errorf("ForEachFileInfo(%q) reported %v, want an *fs.PathError", name, err)
			continue
		}
		if pathErr.Op != string(types.OpForEachFileInfo) {
			t.Errorf("ForEachFileInfo(%q) reported %q, want %q", name, pathErr.Op, types.OpForEachFileInfo)
		}
		if pathErr.Path != name {
			t.Errorf("ForEachFileInfo(%q) reported the path %q, want the name the caller used", name, pathErr.Path)
		}
	}
}
