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

//go:build windows

package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	ufsTesting "github.com/cloudfra/ufs/testing"
)

// openTrashLocalFS opens dir with ufs.localfs.trash=true. What it throws away
// goes to the Recycle Bin of the volume that holds it, which a test cannot
// point somewhere else, so these cases only check what the file system reports
// and leaves behind.
func openTrashLocalFS(t *testing.T, dir string) *localFS {
	t.Helper()
	fsys, err := makeLocalFS(dir + "?" + trashParam + "=true")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	return fsys
}

func TestLocalFSTrashRemove(t *testing.T) {
	dir := t.TempDir()
	fsys := openTrashLocalFS(t, dir)

	if err := fsys.WriteFile("gone.txt", []byte("gone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.Remove("gone.txt"); err != nil {
		t.Fatalf(`Remove("gone.txt") = %v, want nil`, err)
	}
	if _, err := fsys.Stat("gone.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Stat("gone.txt") after Remove = %v, want an error matching fs.ErrNotExist`, err)
	}
	if err := fsys.Remove("gone.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Remove("gone.txt") the second time = %v, want an error matching fs.ErrNotExist`, err)
	}
}

func TestLocalFSTrashRemoveAll(t *testing.T) {
	dir := t.TempDir()
	fsys := openTrashLocalFS(t, dir)

	if err := fsys.MkdirAll("a/b", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := fsys.WriteFile("a/b/c.txt", []byte("c"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.RemoveAll("a"); err != nil {
		t.Fatalf(`RemoveAll("a") = %v, want nil`, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the tree is still under the root: %v", err)
	}
	if err := fsys.RemoveAll("a"); err != nil {
		t.Errorf(`RemoveAll("a") the second time = %v, want nil`, err)
	}
}

func TestLocalFSTrashRoot(t *testing.T) {
	dir := t.TempDir()
	fsys := openTrashLocalFS(t, dir)

	if err := fsys.Remove("."); err == nil {
		t.Error(`Remove(".") = nil, want an error: the root is not an entry that can be thrown away`)
	} else if errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Remove(".") = %v, want an error that is not fs.ErrNotExist`, err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("the root is gone after a refused delete: %v", err)
	}
}
