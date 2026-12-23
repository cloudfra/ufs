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
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/types"
)

// ownTree is a tree with an application's own key and configuration in it, by
// names the policy does not know, and the options that name them.
func ownTree(t *testing.T) (string, types.FS, Options) {
	t.Helper()
	dir, inner := newTree(t, map[string]string{
		"app/identity.bin": "the key of the application",
		"settings.yaml":    "password: example",
		"notes.txt":        "a note",
		"settings.txt":     "not the settings",
	})

	return dir, inner, Options{Files: []string{
		filepath.Join(dir, "app", "identity.bin"),
		filepath.Join(dir, "settings.yaml"),
		filepath.Join(dir, "app", "later.yaml"), // Not written yet.
	}}
}

func TestOwnFilesAreRestricted(t *testing.T) {
	dir, inner, opts := ownTree(t)
	symlink(t, dir, "../settings.yaml", "app/link.txt")
	if err := os.Link(filepath.Join(dir, "app", "identity.bin"), filepath.Join(dir, "hard.txt")); err != nil {
		t.Fatal(err)
	}
	fsys := restrict(t, inner, opts)
	for _, name := range []string{"app/identity.bin", "settings.yaml", "app/link.txt", "hard.txt", "app/later.yaml"} {
		for opName, op := range refusedOps {
			if opName == "CopyFile/to" || opName == "CopyFile/from" || opName == "Lchown" && path.Base(name) == "link.txt" {
				continue // Copies are below, and Lchown is for the link alone.
			}
			assertRefused(t, opName+" "+name, op.call(fsys, name))
		}
		assertRefused(t, "CopyFile from "+name, fsys.(types.CopyFileFS).CopyFile(name, "new.txt"))
		assertRefused(t, "CopyFile to "+name, fsys.(types.CopyFileFS).CopyFile("notes.txt", name))
		assertRefused(t, "Rename to "+name, fsys.Rename("notes.txt", name))
	}
	assertRefused(t, "Rename of the folder", fsys.Rename("app", "public"))
	assertRefused(t, "RemoveAll of the folder", fsys.RemoveAll("app"))
	assertRefused(t, "MkdirAll below a file to come", fsys.MkdirAll("app/later.yaml/x", 0o750))

	for _, name := range []string{"app/identity.bin", "settings.yaml", "hard.txt"} {
		want, err := inner.Lstat(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := fsys.Lstat(name)
		if err != nil {
			t.Fatal(err)
		}
		assertZeroValues(t, "Lstat "+name, got, want)
		entries, err := fsys.ReadDir(path.Dir(name))
		if err != nil {
			t.Fatal(err)
		}
		assertZeroValues(t, "ReadDir "+name, infoOf(t, entries, path.Base(name)), want)
	}
	for name, want := range map[string]string{"notes.txt": "a note", "settings.txt": "not the settings"} {
		if got, err := fsys.ReadFile(name); err != nil || string(got) != want {
			t.Errorf("ReadFile(%q) = %q, %v, want %q", name, got, err, want)
		}
	}
	if err := closing(fsys.Create("later.yaml")); err != nil {
		t.Errorf("Create(later.yaml) = %v, want nil: the file to come is in another folder", err)
	}
	entries, err := fsys.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	if info := infoOf(t, entries, "notes.txt"); info.Size() == 0 {
		t.Error("the listing holds back the size of notes.txt")
	}
}

// TestRenewedFileStaysRestricted replaces a file with a new one, as renewing a
// key does: it is the path that belongs to the application.
func TestRenewedFileStaysRestricted(t *testing.T) {
	dir, inner, opts := ownTree(t)
	fsys := restrict(t, inner, opts)
	writeHost(t, filepath.Join(dir, "new.tmp"), "the next key")
	if err := os.Rename(filepath.Join(dir, "new.tmp"), filepath.Join(dir, "app", "identity.bin")); err != nil {
		t.Fatal(err)
	}
	assertRefused(t, "Open", closing(fsys.Open("app/identity.bin")))
}

// TestFilesReachedThroughALinkedFolder names the files by a path that leads
// through a link outside of the tree.
func TestFilesReachedThroughALinkedFolder(t *testing.T) {
	dir, inner, _ := ownTree(t)
	outside := t.TempDir()
	symlink(t, outside, dir, "etc")
	fsys := restrict(t, inner, Options{Files: []string{
		filepath.Join(outside, "etc", "settings.yaml"),
		filepath.Join(outside, "etc", "Later.yaml"),
	}})
	assertRefused(t, "Open", closing(fsys.Open("settings.yaml")))
	assertRefused(t, "Create", closing(fsys.Create("later.yaml")))
}

// plainInfoFS describes files without the identity of the host, as a decorator
// that wraps their information does.
type plainInfoFS struct{ types.FS }

func (p plainInfoFS) Lstat(name string) (fs.FileInfo, error) {
	info, err := p.FS.Lstat(name)
	if err != nil {
		return nil, err
	}

	return types.NewFileInfo(info.Name(), info.Size(), info.Mode(), info.ModTime()), nil
}

func (p plainInfoFS) ExternalPath(name string) (string, error) {
	return p.FS.(types.ExternalPathGetFS).ExternalPath(name)
}

func TestOwnFilesBehindADecorator(t *testing.T) {
	_, inner, opts := ownTree(t)
	fsys := restrict(t, plainInfoFS{inner}, opts)
	assertRefused(t, "Open", closing(fsys.Open("settings.yaml")))
	if err := closing(fsys.Open("notes.txt")); err != nil {
		t.Errorf("Open(notes.txt) = %v, want nil", err)
	}
}

func TestFilesOnly(t *testing.T) {
	_, inner, opts := ownTree(t)
	opts.Policy = FilesOnly
	fsys := restrict(t, inner, opts)
	assertRefused(t, "Open", closing(fsys.Open("settings.yaml")))
	if err := closing(fsys.Create("server.key")); err != nil {
		t.Errorf("Create(server.key) = %v, want the names left alone", err)
	}
}

// TestFilesInAMount finds the files in a folder mounted below another one, and
// in one mounted inside that.
func TestFilesInAMount(t *testing.T) {
	dir, _, opts := ownTree(t)
	root, middle := t.TempDir(), t.TempDir()
	inside, err := ufs.NewFSBuilder(middle).Mount("own", dir).Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	tree, err := ufs.NewFSBuilder(root).Mount("docs", dir).MountFS("deep", inside).Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	fsys := restrict(t, tree, opts)
	for _, mount := range []string{"docs", "deep/own"} {
		assertRefused(t, "Open", closing(fsys.Open(mount+"/settings.yaml")))
		assertRefused(t, "Create", closing(fsys.Create(mount+"/app/later.yaml")))
		if got, err := fsys.ReadFile(mount + "/notes.txt"); err != nil || string(got) != "a note" {
			t.Errorf("ReadFile(%s/notes.txt) = %q, %v, want its body", mount, got, err)
		}
	}
}

func TestNewRejectsBadFiles(t *testing.T) {
	dir, inner, _ := ownTree(t)
	for _, file := range []string{"", dir} {
		if _, err := New(inner, Options{Files: []string{file}}); err == nil {
			t.Errorf("New() with the file %q = nil, want an error", file)
		}
	}
}
