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

package wholefs_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/core"
	"github.com/cloudfra/ufs/drivers/polyfills"
	ufsdriversTesting "github.com/cloudfra/ufs/drivers/testing"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/drivers/wrappers/wholefs"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
	"github.com/google/go-cmp/cmp"
)

var errBroken = errors.New("the stream broke")

// brokenFS serves files whose content breaks off after three bytes.
type brokenFS struct{ fs.FS }

func (fsys brokenFS) Open(name string) (fs.File, error) {
	f, err := fsys.FS.Open(name)
	return &brokenFile{f: f}, err
}

// brokenFile hides every other method of its file, so that io.Copy has to go
// through Read.
type brokenFile struct {
	f    fs.File
	done bool
}

func (f *brokenFile) Stat() (fs.FileInfo, error) { return f.f.Stat() }
func (f *brokenFile) Close() error               { return f.f.Close() }

func (f *brokenFile) Read(p []byte) (int, error) {
	if f.done {
		return 0, errBroken
	}
	f.done = true
	return f.f.Read(p[:min(len(p), 3)])
}

// fullFS stands for a disk that is full after the first three bytes of a file.
type fullFS struct{ types.WriteFS }

func (fsys fullFS) Create(name string) (types.File, error) {
	f, err := fsys.WriteFS.Create(name)
	return &fullFile{File: f}, err
}

type fullFile struct{ types.File }

func (f *fullFile) Write(p []byte) (int, error) {
	n, err := f.File.Write(p[:min(len(p), 3)])
	return n, errors.Join(errBroken, err)
}

// inners are a file system that stages files itself and one that does not.
var inners = map[string]func(t *testing.T) types.WriteFS{
	"native": func(t *testing.T) types.WriteFS {
		fsys, err := ufs.New(t.Context(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return fsys
	},
	"beside": func(*testing.T) types.WriteFS { return core.MakeMemFS("memory://test") },
}

func forEachInner(t *testing.T, run func(t *testing.T, inner types.WriteFS)) {
	for name, newInner := range inners {
		t.Run(name, func(t *testing.T) {
			inner := newInner(t)
			t.Cleanup(ufsTesting.ValidateClose(t, inner))
			run(t, inner)
		})
	}
}

// assertFiles checks that the root of fsys holds exactly the files in want.
func assertFiles(t *testing.T, fsys types.ReadFS, want map[string]string) {
	t.Helper()
	entries, err := fsys.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, entry := range entries {
		data, err := fsys.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		got[entry.Name()] = string(data)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the files differ (-want +got):\n%s", diff)
	}
}

func TestCopyThatBreaksOff(t *testing.T) {
	src := core.MakeMemFS("memory://src")
	t.Cleanup(ufsTesting.ValidateClose(t, src))
	ufsdriversTesting.WriteFile(t, src, "f", "new content")

	forEachInner(t, func(t *testing.T, inner types.WriteFS) {
		ufsdriversTesting.WriteFile(t, inner, "old", "old content")
		fsys := wholefs.New(inner, wholefs.Options{})
		for _, name := range []string{"old", "new"} {
			if err := ops.Copy(brokenFS{src}, "f", fsys, name); !errors.Is(err, errBroken) {
				t.Errorf("Copy() to %s = %v, want %v", name, err, errBroken)
			}
		}
		assertFiles(t, inner, map[string]string{"old": "old content"})
	})
}

func TestFailedWriteIsDropped(t *testing.T) {
	inner := core.MakeMemFS("memory://test")
	t.Cleanup(ufsTesting.ValidateClose(t, inner))
	ufsdriversTesting.WriteFile(t, inner, "f", "old")
	fsys := wholefs.New(fullFS{inner}, wholefs.Options{})

	f, err := fsys.Create("f")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("new content")); !errors.Is(err, errBroken) {
		t.Errorf("Write() = %v, want %v", err, errBroken)
	}
	if err := f.Close(); !errors.Is(err, errBroken) {
		t.Errorf("Close() = %v, want %v", err, errBroken)
	}
	if err := fsys.(types.WriteFileFS).WriteFile("f", []byte("new content"), 0o600); !errors.Is(err, errBroken) {
		t.Errorf("WriteFile() = %v, want %v", err, errBroken)
	}
	assertFiles(t, inner, map[string]string{"f": "old"})
}

func TestOpenFile(t *testing.T) {
	const create = os.O_WRONLY | os.O_CREATE
	for _, tc := range []struct {
		name string
		flag int
		file string
		want error
	}{
		{name: "truncates", flag: create | os.O_TRUNC, file: "old"},
		{name: "creates", flag: create, file: "new"},
		{name: "exclusive and new", flag: create | os.O_EXCL, file: "new"},
		{name: "exclusive and there", flag: create | os.O_EXCL | os.O_TRUNC, file: "old", want: fs.ErrExist},
		{name: "missing", flag: os.O_WRONLY | os.O_TRUNC, file: "new", want: fs.ErrNotExist},
	} {
		t.Run(tc.name, func(t *testing.T) {
			forEachInner(t, func(t *testing.T, inner types.WriteFS) {
				files := map[string]string{"old": "old"}
				ufsdriversTesting.WriteFile(t, inner, "old", "old")
				f, err := wholefs.New(inner, wholefs.Options{}).(types.OpenFileFS).OpenFile(tc.file, tc.flag, 0o600)
				if !errors.Is(err, tc.want) {
					t.Fatalf("OpenFile() = %v, want %v", err, tc.want)
				}
				if err != nil {
					assertFiles(t, inner, files)
					return
				}
				if _, err := f.WriteString("new"); err != nil {
					t.Fatal(err)
				}
				if _, err := f.Read(make([]byte, 1)); !errors.Is(err, fs.ErrPermission) {
					t.Errorf("Read() of a write-only handle = %v, want ErrPermission", err)
				}
				if data, err := inner.ReadFile(tc.file); string(data) != files[tc.file] {
					t.Errorf("%s before Close = %q, %v, want %q", tc.file, data, err, files[tc.file])
				}
				if err := f.Close(); err != nil {
					t.Fatal(err)
				}
				files[tc.file] = "new"
				assertFiles(t, inner, files)
			})
		})
	}
}

func TestSync(t *testing.T) {
	forEachInner(t, func(t *testing.T, inner types.WriteFS) {
		_, native := inner.(types.CreateStagedFS)
		err := wholefs.New(inner, wholefs.Options{Sync: true}).(types.WriteFileFS).WriteFile("f", []byte("x"), 0o600)
		if native && err != nil || !native && !errors.Is(err, errors.ErrUnsupported) {
			t.Errorf("WriteFile() = %v, want nil or, where nothing can be synced, ErrUnsupported", err)
		}
	})
}

func TestReplacesALink(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("target", filepath.Join(dir, "link")); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	inner, err := ufs.New(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, inner))
	ufsdriversTesting.WriteFile(t, inner, "target", "target")
	ufsdriversTesting.WriteFile(t, wholefs.New(inner, wholefs.Options{}), "link", "new")
	assertFiles(t, inner, map[string]string{"target": "target", "link": "new"})
}

// noRenameToFS refuses to give a file the name f.
type noRenameToFS struct{ types.WriteFS }

func (fsys noRenameToFS) Rename(oldPath, newPath string) error {
	if newPath == "f" && !strings.HasPrefix(oldPath, ".ufs-replaced-") {
		if _, err := fsys.Stat(newPath); err == nil {
			return fs.ErrExist
		}
		return errBroken
	}
	return polyfills.Rename(fsys.WriteFS, oldPath, newPath)
}

func TestFailedRenameKeepsTheOldFile(t *testing.T) {
	inner := core.MakeMemFS("memory://test")
	t.Cleanup(ufsTesting.ValidateClose(t, inner))
	ufsdriversTesting.WriteFile(t, inner, "f", "old")
	err := wholefs.New(noRenameToFS{inner}, wholefs.Options{}).(types.WriteFileFS).WriteFile("f", []byte("new"), 0o600)
	if !errors.Is(err, errBroken) {
		t.Errorf("WriteFile() = %v, want %v", err, errBroken)
	}
	assertFiles(t, inner, map[string]string{"f": "old"})
}
