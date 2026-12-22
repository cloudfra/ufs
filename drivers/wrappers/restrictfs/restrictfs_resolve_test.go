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

package restrictfs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
)

// symlink makes a symbolic link on the host, or skips where that is not allowed.
func symlink(t *testing.T, dir, target, name string) {
	t.Helper()
	if err := os.Symlink(filepath.FromSlash(target), filepath.Join(dir, filepath.FromSlash(name))); err != nil {
		t.Skipf("cannot make symbolic links here: %v", err)
	}
}

func TestLinksAreRestricted(t *testing.T) {
	dir, inner := newTree(t, treeFiles)
	symlink(t, dir, "../keys/server.key", "sub/clean.txt")
	symlink(t, dir, ".ssh", "folder")
	symlink(t, dir, "keys/new.key", "dangling.txt")
	fsys := restrict(t, inner, Options{})
	for _, name := range []string{"sub/clean.txt", "folder", "folder/config", "dangling.txt"} {
		for opName, op := range refusedOps {
			assertRefused(t, opName+" "+name, op.call(fsys, name))
		}
	}
	info, err := fsys.Lstat("sub/clean.txt")
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Type() != fs.ModeSymlink || info.Size() != 0 || info.Sys() != nil {
		t.Errorf("Lstat of a link = %v size %d, want a link with zero values", info.Mode(), info.Size())
	}
	assertTreeUnchanged(t, dir)
}

// shortNameFS answers for a file by a second name that no listing has, as
// Windows does with ID_ED2~1 for id_ed25519.
type shortNameFS struct {
	types.FS
	short, long string
}

func (s shortNameFS) real(name string) string {
	return strings.Replace(name, s.short, s.long, 1)
}

func (s shortNameFS) Lstat(name string) (fs.FileInfo, error) { return s.FS.Lstat(s.real(name)) }
func (s shortNameFS) Open(name string) (fs.File, error)      { return s.FS.Open(s.real(name)) }
func (s shortNameFS) ReadFile(name string) ([]byte, error)   { return s.FS.ReadFile(s.real(name)) }
func (s shortNameFS) ReadLink(name string) (string, error)   { return s.FS.ReadLink(s.real(name)) }
func (s shortNameFS) Remove(name string) error               { return s.FS.Remove(s.real(name)) }

func TestUnlistedSpellingsAreRestricted(t *testing.T) {
	_, inner := newTree(t, map[string]string{"home/id_ed25519": "a key", "home/draft~1.txt": "a draft"})
	fsys := restrict(t, shortNameFS{FS: inner, short: "ID_ED2~1", long: "id_ed25519"}, Options{})
	assertRefused(t, "Open", closing(fsys.Open("home/ID_ED2~1")))
	_, err := fsys.ReadFile("home/ID_ED2~1")
	assertRefused(t, "ReadFile", err)
	assertRefused(t, "Remove", fsys.Remove("home/ID_ED2~1"))
	if got, err := fsys.ReadFile("home/draft~1.txt"); err != nil || string(got) != "a draft" {
		t.Errorf("ReadFile(draft~1.txt) = %q, %v, want its body", got, err)
	}
	if err := closing(fsys.Create("home/new~1.txt")); err != nil {
		t.Errorf("Create(new~1.txt) = %v, want it created", err)
	}
}

// failingLstatFS cannot describe one name.
type failingLstatFS struct {
	types.FS
	name string
	err  error
}

func (f failingLstatFS) Lstat(name string) (fs.FileInfo, error) {
	if name == f.name {
		return nil, &fs.PathError{Op: "lstat", Path: name, Err: f.err}
	}

	return f.FS.Lstat(name)
}

// TestUnknownPathsAreRefused checks that a path that cannot be looked at is not
// taken for a harmless one.
func TestUnknownPathsAreRefused(t *testing.T) {
	broken := errors.New("broken")
	dir, inner := newTree(t, treeFiles)
	fsys := restrict(t, failingLstatFS{inner, "sub", broken}, Options{})
	for opName, op := range refusedOps {
		if opName == "Watch" {
			continue // The failing file system does not offer it.
		}
		if err := op.call(fsys, "sub/plain.txt"); !errors.Is(err, broken) {
			t.Errorf("%s below a folder that cannot be looked at = %v, want its error", opName, err)
		}
	}
	assertTreeUnchanged(t, dir)
}
