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

	"github.com/cloudfra/ufs/drivers/types"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

func TestLocalFSSymlink(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("target", dir+"/probe"); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	fsys, err := newLocalFS(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	sfs := fsys.(types.SymlinkFS)

	for name, target := range map[string]string{"dangling": "missing", "outside": "../secret"} {
		if err := sfs.Symlink(target, name); err != nil {
			t.Errorf("Symlink(%q, %q) = %v, want nil", target, name, err)
		}
		if got, err := fsys.ReadLink(name); err != nil || filepath.ToSlash(got) != target {
			t.Errorf("ReadLink(%q) = %q, %v, want %q", name, got, err, target)
		}
	}
	if err := os.WriteFile(dir+"/../secret", []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := fsys.ReadFile("outside"); err == nil {
		t.Error("ReadFile() through a link out of the root = nil, want an error")
	}
	if err := sfs.Symlink("target", "dangling"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("Symlink() over a name that is there = %v, want ErrExist", err)
	}
	if err := sfs.Symlink("target", "missing/link"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Symlink() below a missing directory = %v, want ErrNotExist", err)
	}
	for _, name := range linkInvalidNames {
		if err := sfs.Symlink("target", name); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("Symlink(target, %q) = %v, want ErrInvalid", name, err)
		}
	}
}
