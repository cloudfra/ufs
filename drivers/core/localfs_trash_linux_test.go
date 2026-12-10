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

//go:build linux

package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ufsTesting "github.com/cloudfra/ufs/testing"
)

// openTrashLocalFS opens the directory dir with ufs.localfs.trash=true and the
// freedesktop trash can that dataHome names, so that what a test throws away is
// not the can of whoever runs it. An empty dataHome gives the test a can of its
// own; either way the second result names the can that holds the entries.
func openTrashLocalFS(t *testing.T, dir, dataHome string) (*localFS, string) {
	t.Helper()
	if dataHome == "" {
		dataHome = t.TempDir()
	}
	t.Setenv("XDG_DATA_HOME", dataHome)
	fsys, err := makeLocalFS(dir + "?" + trashParam + "=true")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	return fsys, filepath.Join(dataHome, "Trash")
}

func TestLocalFSTrashRemove(t *testing.T) {
	dir := t.TempDir()
	fsys, can := openTrashLocalFS(t, dir, "")

	if err := fsys.WriteFile("gone.txt", []byte("gone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.Remove("gone.txt"); err != nil {
		t.Fatalf(`Remove("gone.txt") = %v, want nil`, err)
	}
	if _, err := fsys.Stat("gone.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Stat("gone.txt") after Remove = %v, want an error matching fs.ErrNotExist`, err)
	}

	content, err := os.ReadFile(filepath.Join(can, trashFilesDir, "gone.txt")) //nolint:gosec // a path this test built from its own temp dir
	if err != nil {
		t.Fatalf("the trash can does not hold the entry that was removed: %v", err)
	}
	if string(content) != "gone" {
		t.Errorf("the trash can holds %q, want %q", content, "gone")
	}
	record, err := os.ReadFile(filepath.Join(can, trashInfoDir, "gone.txt"+trashInfoSuffix)) //nolint:gosec // a path this test built from its own temp dir
	if err != nil {
		t.Fatalf("the trash can holds no record of where the entry came from: %v", err)
	}
	if want := filepath.Join(dir, "gone.txt"); !strings.Contains(string(record), want) {
		t.Errorf("the record %q should name the path it came from, %q", record, want)
	}
	if err := fsys.Remove("gone.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Remove("gone.txt") the second time = %v, want an error matching fs.ErrNotExist`, err)
	}
}

func TestLocalFSTrashRemoveAll(t *testing.T) {
	dir := t.TempDir()
	fsys, can := openTrashLocalFS(t, dir, "")

	if err := fsys.MkdirAll("a/b", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := fsys.WriteFile("a/b/c.txt", []byte("c"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.WriteFile("a/d.txt", []byte("d"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.RemoveAll("a"); err != nil {
		t.Fatalf(`RemoveAll("a") = %v, want nil`, err)
	}
	for _, name := range []string{"a/b/c.txt", "a/d.txt"} {
		if _, err := os.Stat(filepath.Join(can, trashFilesDir, name)); err != nil {
			t.Errorf("the trash can does not hold %q: %v", name, err)
		}
	}
	if _, err := fsys.Stat("a"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Stat("a") after RemoveAll = %v, want an error matching fs.ErrNotExist`, err)
	}
	// A recursive delete of a name that is not there takes nothing with it,
	// which is what it does when the trash can is not in use either.
	if err := fsys.RemoveAll("a"); err != nil {
		t.Errorf(`RemoveAll("a") the second time = %v, want nil`, err)
	}
}

func TestLocalFSTrashNameTaken(t *testing.T) {
	dataHome := t.TempDir()
	// Two file systems, each holding one entry of the same name, so that the
	// second delete cannot move over the entry the can already holds.
	for _, dir := range []string{t.TempDir(), t.TempDir()} {
		fsys, _ := openTrashLocalFS(t, dir, dataHome)
		if err := fsys.WriteFile("same.txt", []byte(dir), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := fsys.Remove("same.txt"); err != nil {
			t.Fatalf(`Remove("same.txt") = %v, want nil`, err)
		}
	}
	files := filepath.Join(dataHome, "Trash", trashFilesDir)
	held, err := os.ReadDir(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(held) != 2 {
		t.Fatalf("the trash can holds %d entries, want 2: %v", len(held), held)
	}
	if _, err := os.Stat(filepath.Join(files, "same.txt.2")); err != nil {
		t.Errorf("the second entry of a name the can already holds is not numbered: %v", err)
	}
}

func TestLocalFSTrashRoot(t *testing.T) {
	dir := t.TempDir()
	fsys, can := openTrashLocalFS(t, dir, "")

	if err := fsys.Remove("."); err == nil {
		t.Error(`Remove(".") = nil, want an error: the root is not an entry that can be thrown away`)
	} else if errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Remove(".") = %v, want an error that is not fs.ErrNotExist`, err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("the root is gone after a refused delete: %v", err)
	}
	if held, err := os.ReadDir(filepath.Join(can, trashFilesDir)); err == nil && len(held) != 0 {
		t.Errorf("a refused delete left %d entries in the trash can, want none", len(held))
	}
}
