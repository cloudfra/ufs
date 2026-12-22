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

package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	ufsTesting "github.com/cloudfra/ufs/testing"
)

// newStagedLocalFS returns a local file system over a new directory, and that
// directory.
func newStagedLocalFS(t *testing.T) (*localFS, string) {
	t.Helper()
	dir := t.TempDir()
	fsys, err := makeLocalFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	return fsys, dir
}

func stageLocal(t *testing.T, fsys *localFS, name, content string, perm fs.FileMode) {
	t.Helper()
	f, err := fsys.CreateStaged(name, perm)
	if err != nil {
		t.Fatalf("CreateStaged(%q) = %v, want nil", name, err)
	}
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if info, err := f.Stat(); err != nil || info.Name() != name || info.Size() != int64(len(content)) {
		t.Errorf("Stat() = %v, %v, want %q with %d bytes", info, err, name, len(content))
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() of %q = %v, want nil", name, err)
	}
}

func TestLocalFSCreateStagedReplacesSymlink(t *testing.T) {
	fsys, dir := newStagedLocalFS(t)
	target := filepath.Join(dir, "target.txt")
	link := filepath.Join(dir, "link.txt")
	if err := os.WriteFile(target, []byte("target"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target.txt", link); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	stageLocal(t, fsys, "link.txt", "new", 0o600)
	if got, err := fsys.ReadFile("target.txt"); err != nil || string(got) != "target" {
		t.Errorf("the target of the link = %q, %v, want it unchanged", got, err)
	}
	if info, err := os.Lstat(link); err != nil || !info.Mode().IsRegular() {
		t.Errorf("Lstat(link.txt) = %v, %v, want a regular file", info, err)
	}
}

func TestLocalFSCreateStagedFailedReplace(t *testing.T) {
	fsys, dir := newStagedLocalFS(t)
	f, err := fsys.CreateStaged("f", 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "f", "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	err = f.Close()
	if pathErr, ok := errors.AsType[*fs.PathError](err); !ok || pathErr.Path != "f" {
		t.Errorf("Close() over a directory made in the meantime = %v, want an *fs.PathError on f", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("the directory holds %v, %v, want only f", entries, err)
	}
}
