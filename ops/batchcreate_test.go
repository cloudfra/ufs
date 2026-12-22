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
	"runtime"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// batchRecorderFS answers BatchCreate itself and records the batches it is
// given, so a test can tell that answer from the emulation.
type batchRecorderFS struct {
	types.WriteFS
	batches [][]types.BatchFile
}

// BatchCreate records the batch instead of writing it.
func (fsys *batchRecorderFS) BatchCreate(files []types.BatchFile) error {
	fsys.batches = append(fsys.batches, files)
	return nil
}

// openFileOnlyFS is a file system whose only way to write is to open a file,
// and which has nothing to make a directory with: the inner file system is a
// named field so that none of its other methods are promoted. It is an
// [fs.FS] rather than a [types.WriteFS], which is what the [ops.BatchCreate]
// signature lets through.
type openFileOnlyFS struct{ inner types.OpenFileFS }

func (f openFileOnlyFS) Open(name string) (fs.File, error) { return f.inner.Open(name) }

func (f openFileOnlyFS) OpenFile(name string, flag int, perm fs.FileMode) (types.File, error) {
	return f.inner.OpenFile(name, flag, perm)
}

func (f openFileOnlyFS) Close() error { return f.inner.Close() }

// readOnlyFS is a file system that cannot write anything at all, so the
// emulation has nothing to fall back to.
type readOnlyFS struct{ inner types.WriteFS }

func (f readOnlyFS) Open(name string) (fs.File, error) { return f.inner.Open(name) }

func (f readOnlyFS) Stat(name string) (fs.FileInfo, error) { return f.inner.Stat(name) }

// TestBatchCreateUsesTheFileSystemsOwn checks that a file system that writes a
// batch itself is asked to, and is not written to file by file.
func TestBatchCreateUsesTheFileSystemsOwn(t *testing.T) {
	fsys := &batchRecorderFS{WriteFS: newTestMemFS(t)}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	files := []types.BatchFile{
		{Name: "a.txt", Data: []byte("alpha")},
		{Name: "b.txt", Data: []byte("bravo")},
	}

	if err := ops.BatchCreate(fsys, files...); err != nil {
		t.Fatalf("BatchCreate() = %v, want nil", err)
	}
	if len(fsys.batches) != 1 {
		t.Fatalf("BatchCreate() wrote %d batches, want 1", len(fsys.batches))
	}
	if got := fsys.batches[0]; len(got) != 2 || got[0].Name != "a.txt" || got[1].Name != "b.txt" {
		t.Errorf("BatchCreate() batch = %v, want the two files in order", got)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if _, err := fsys.Stat(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Stat(%q) = %v, want %v: the file system writes the batch, not the emulation", name, err, fs.ErrNotExist)
		}
	}
}

// TestBatchCreateWritesFiles checks that the emulated path writes every file of
// a batch, makes the directories they need, and replaces what is already there.
func TestBatchCreateWritesFiles(t *testing.T) {
	for _, tc := range []struct {
		name  string
		newFS func(testing.TB) types.WriteFS
	}{
		{name: "localFS", newFS: newTestLocalFS},
		{name: "memFS", newFS: newTestMemFS},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fsys := tc.newFS(t)
			t.Cleanup(ufsTesting.ValidateClose(t, fsys))
			if err := fsys.MkdirAll("here", fs.ModePerm); err != nil {
				t.Fatalf("MkdirAll(here) = %v", err)
			}
			seedBatchFile(t, fsys, "here/old.txt", "content longer than the new data")

			err := ops.BatchCreate(fsys,
				types.BatchFile{Name: "a.txt", Data: []byte("alpha")},
				types.BatchFile{Name: "deep/deeper/b.txt", Data: []byte("bravo")},
				types.BatchFile{Name: "here/old.txt", Data: []byte("new")},
				types.BatchFile{Name: "empty.txt"},
			)
			if err != nil {
				t.Fatalf("BatchCreate() = %v, want nil", err)
			}
			assertBatchContent(t, fsys, map[string]string{
				"a.txt":             "alpha",
				"deep/deeper/b.txt": "bravo",
				"here/old.txt":      "new",
				"empty.txt":         "",
			})
			for _, dir := range []string{"deep", "deep/deeper"} {
				if info, err := fsys.Stat(dir); err != nil || !info.IsDir() {
					t.Errorf("Stat(%q) = %v, %v, want a directory", dir, info, err)
				}
			}
		})
	}
}

// TestBatchCreateChecksNamesFirst checks that a batch naming a name that cannot
// be used, or the same name twice, fails before any of it is written.
func TestBatchCreateChecksNamesFirst(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files []types.BatchFile
		bad   string
	}{
		{
			name:  "invalid",
			files: []types.BatchFile{{Name: "ok.txt", Data: []byte("ok")}, {Name: "../out.txt", Data: []byte("out")}},
			bad:   "../out.txt",
		},
		{
			name: "repeated",
			files: []types.BatchFile{
				{Name: "a.txt", Data: []byte("first")},
				{Name: "b.txt", Data: []byte("second")},
				{Name: "a.txt", Data: []byte("third")},
			},
			bad: "a.txt",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fsys := newTestMemFS(t)
			t.Cleanup(ufsTesting.ValidateClose(t, fsys))

			err := ops.BatchCreate(fsys, tc.files...)
			var pathErr *fs.PathError
			if !errors.Is(err, fs.ErrInvalid) || !errors.As(err, &pathErr) || pathErr.Path != tc.bad {
				t.Fatalf("BatchCreate() = %v, want an *fs.PathError for %q wrapping %v", err, tc.bad, fs.ErrInvalid)
			}
			for _, file := range tc.files {
				if !fs.ValidPath(file.Name) {
					continue
				}
				if _, err := fsys.Stat(file.Name); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("Stat(%q) = %v, want %v: a rejected batch writes nothing", file.Name, err, fs.ErrNotExist)
				}
			}
		})
	}
}

// TestBatchCreatePerm checks the mode a batch file ends up with on a file
// system that can take one. The asked mode survives the process umask, which
// only trims the mode a create or an open asks for: the emulation asks for the
// mode again when the write reports a different one, so these modes do not
// depend on the umask of the machine running the test.
func TestBatchCreatePerm(t *testing.T) {
	fsys := newTestLocalFS(t)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	seedBatchFile(t, fsys, "old.txt", "content longer than the new data")
	setBatchPerm(t, fsys, "old.txt", 0o640)

	err := ops.BatchCreate(fsys,
		types.BatchFile{Name: "default.txt", Data: []byte("default")},
		types.BatchFile{Name: "tight.txt", Data: []byte("tight"), Perm: 0o600},
		types.BatchFile{Name: "wide.txt", Data: []byte("wide"), Perm: 0o666},
		types.BatchFile{Name: "old.txt", Data: []byte("new"), Perm: 0o600},
	)
	if err != nil {
		t.Fatalf("BatchCreate() = %v, want nil", err)
	}

	want := map[string]fs.FileMode{"default.txt": 0o600, "tight.txt": 0o600, "wide.txt": 0o666, "old.txt": 0o600}
	for name, perm := range want {
		info, err := fsys.Stat(name)
		if err != nil {
			t.Fatalf("Stat(%q) = %v", name, err)
		}
		if runtime.GOOS == "windows" {
			// Windows keeps only the read-only bit of a mode.
			if info.Mode().Perm()&0o200 == 0 {
				t.Errorf("mode of %q = %v, want it writable by its owner", name, info.Mode().Perm())
			}
			continue
		}
		if info.Mode().Perm() != perm {
			t.Errorf("mode of %q = %v, want %04o", name, info.Mode().Perm(), perm)
		}
	}
}

// TestBatchCreatePermWithoutChmod checks the mode of a batch file on a file
// system that reports a mode but cannot be asked for one, which memFS is. A
// file the batch creates takes the mode the batch asked for, because the open
// that creates it takes a mode; a file that was already there keeps the mode it
// has, since there is nothing left to ask.
func TestBatchCreatePermWithoutChmod(t *testing.T) {
	fsys := newTestMemFS(t)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	seedBatchFile(t, fsys, "old.txt", "content longer than the new data")

	err := ops.BatchCreate(fsys,
		types.BatchFile{Name: "new.txt", Data: []byte("new"), Perm: 0o600},
		types.BatchFile{Name: "old.txt", Data: []byte("new"), Perm: 0o600},
	)
	if err != nil {
		t.Fatalf("BatchCreate() = %v, want nil", err)
	}
	got, err := fsys.Stat("new.txt")
	if err != nil {
		t.Fatalf("Stat(new.txt) = %v", err)
	}
	if got.Mode().Perm() != 0o600 {
		t.Errorf("mode of new.txt = %v, want 0600: the open that creates the file takes the asked mode", got.Mode().Perm())
	}
	got, err = fsys.Stat("old.txt")
	if err != nil {
		t.Fatalf("Stat(old.txt) = %v", err)
	}
	if got.Mode().Perm() != 0o777 {
		t.Errorf("mode of old.txt = %v, want 0777, the mode memFS's create chose: this file system cannot be asked to change a mode", got.Mode().Perm())
	}
}

// TestBatchCreateOnAPlainFS checks that the entry point reaches a file system
// that is only an [fs.FS] to its caller. Its one file sits in a directory that
// is already there, since a file system that cannot make directories cannot
// have a parent made for it.
func TestBatchCreateOnAPlainFS(t *testing.T) {
	inner := newTestMemFS(t)
	t.Cleanup(ufsTesting.ValidateClose(t, inner))
	canOpen, ok := inner.(types.OpenFileFS)
	if !ok {
		t.Fatalf("%T has no OpenFile, so the test cannot hide its other methods", inner)
	}
	fsys := openFileOnlyFS{inner: canOpen}

	if err := ops.BatchCreate(fsys, types.BatchFile{Name: "a.txt", Data: []byte("alpha"), Perm: 0o600}); err != nil {
		t.Fatalf("BatchCreate() = %v, want nil", err)
	}
	assertBatchContent(t, inner, map[string]string{"a.txt": "alpha"})
}

// TestBatchCreateUnwritableFS checks that a file system with nothing to write a
// file with is reported as not supporting the operation, rather than being
// written with something it cannot answer.
func TestBatchCreateUnwritableFS(t *testing.T) {
	inner := newTestMemFS(t)
	t.Cleanup(ufsTesting.ValidateClose(t, inner))
	fsys := readOnlyFS{inner: inner}

	err := ops.BatchCreate(fsys, types.BatchFile{Name: "a.txt", Data: []byte("alpha")})
	if !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("BatchCreate() = %v, want %v", err, errors.ErrUnsupported)
	}
	if _, err := fsys.Stat("a.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Stat(a.txt) = %v, want %v", err, fs.ErrNotExist)
	}
}

// seedBatchFile writes content to name, which a later batch replaces.
func seedBatchFile(t *testing.T, fsys types.WriteFS, name, content string) {
	t.Helper()
	f, err := fsys.Create(name)
	if err != nil {
		t.Fatalf("Create(%q) = %v", name, err)
	}
	if _, err := f.Write([]byte(content)); err != nil {
		t.Fatalf("Write(%q) = %v", name, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close(%q) = %v", name, err)
	}
}

// setBatchPerm sets the mode of name, which is how a test starts a file off
// with a mode the batch will ask to change.
func setBatchPerm(t *testing.T, fsys types.WriteFS, name string, perm fs.FileMode) {
	t.Helper()
	chmodFS, ok := fsys.(types.ChmodFS)
	if !ok {
		t.Fatalf("%T cannot change a mode, so the test cannot set up its starting mode", fsys)
	}
	if err := chmodFS.Chmod(name, perm); err != nil {
		t.Fatalf("Chmod(%q) = %v", name, err)
	}
}

// assertBatchContent checks what each named file holds.
func assertBatchContent(t *testing.T, fsys fs.FS, want map[string]string) {
	t.Helper()
	for name, content := range want {
		got, err := fs.ReadFile(fsys, name)
		if err != nil {
			t.Errorf("ReadFile(%q) = %v, want %q", name, err, content)
			continue
		}
		if string(got) != content {
			t.Errorf("ReadFile(%q) = %q, want %q", name, got, content)
		}
	}
}
