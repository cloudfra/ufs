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
	"slices"
	"strings"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// symlink makes a symbolic link on the host, or skips where that is not allowed.
func symlink(t *testing.T, dir, target, name string) {
	t.Helper()
	if err := os.Symlink(filepath.FromSlash(target), filepath.Join(dir, filepath.FromSlash(name))); err != nil {
		t.Skipf("cannot make symbolic links here: %v", err)
	}
}

// restrictedLinks are links by clean names that end at a restricted entry, or
// where that cannot be told, by the name each is made under.
var restrictedLinks = map[string]string{
	"sub/clean.txt":     "../keys/server.key",
	"sub/deep/far.txt":  "../../sub/clean.txt", // Through another link.
	"folder":            ".ssh",
	"sub/home":          "..",
	"dangling.txt":      "keys/new.key",
	"hop.pem":           "notes.txt", // Restricted by its own name.
	"through.txt":       "hop.pem",   // By the name of a link on the way.
	"climbs.txt":        "../outside.txt",
	"climbs-back.txt":   "sub/../../x/notes.txt",
	"absolute.txt":      "/etc/hostname",
	"cycle.txt":         "cycle-back.txt",
	"cycle-back.txt":    "cycle.txt",
	"itself.txt":        "itself.txt",
	"beyond-absent.txt": "absent/../keys/server.key",
}

func TestLinksToRestrictedEntries(t *testing.T) {
	dir, inner := newTree(t, treeFiles)
	for name, target := range restrictedLinks {
		symlink(t, dir, target, name)
	}
	fsys := restrict(t, inner, Options{})
	names := []string{"folder/config", "sub/home/keys/server.key", "sub/home/.ssh"}
	for name := range restrictedLinks {
		if name != "sub/home" { // Leads to the root, which is not restricted.
			names = append(names, name)
		}
	}
	for _, name := range names {
		for opName, op := range refusedOps {
			if opName == "Lchown" {
				continue // Changes the link itself, see below.
			}
			assertRefused(t, opName+" "+name, op.call(fsys, name))
		}
		assertRefused(t, "Rename from "+name, fsys.Rename(name, "moved.txt"))
		assertRefused(t, "Rename to "+name, fsys.Rename("notes.txt", name))
	}
	assertTreeUnchanged(t, dir)

	entries, err := fsys.ReadDir("sub")
	if err != nil {
		t.Fatal(err)
	}
	want, err := inner.Lstat("sub/clean.txt")
	if err != nil {
		t.Fatal(err)
	}
	info, err := fsys.Lstat("sub/clean.txt")
	if err != nil || info.Mode().Type() != fs.ModeSymlink {
		t.Fatalf("Lstat(sub/clean.txt) = %v, %v, want a link", info, err)
	}
	assertZeroValues(t, "Lstat", info, want)
	assertZeroValues(t, "ReadDir", infoOf(t, entries, "clean.txt"), want)
	if want, err = inner.Stat("sub/clean.txt"); err != nil {
		t.Fatal(err)
	}
	if info, err = fsys.Stat("sub/clean.txt"); err != nil {
		t.Fatalf("Stat(sub/clean.txt) = %v, want what it leads to described", err)
	}
	assertZeroValues(t, "Stat", info, want)

	// A folder reached through a link lists what is restricted where it leads.
	if entries, err = fsys.ReadDir("folder"); err != nil {
		t.Fatal(err)
	}
	if want, err = inner.Lstat(".ssh/config"); err != nil {
		t.Fatal(err)
	}
	assertZeroValues(t, "ReadDir through a link", infoOf(t, entries, "config"), want)
}

func TestLinksToPlainEntries(t *testing.T) {
	dir, inner := newTree(t, treeFiles)
	symlink(t, dir, "../notes.txt", "sub/link.txt")
	symlink(t, dir, "sub/deep", "shortcut")
	symlink(t, dir, "sub/../sub/./link.txt", "chain.txt")
	fsys := restrict(t, inner, Options{})
	for name, want := range map[string]string{
		"sub/link.txt": treeFiles["notes.txt"], "chain.txt": treeFiles["notes.txt"],
		"shortcut/two.txt": treeFiles["sub/deep/two.txt"],
	} {
		if got, err := fsys.ReadFile(name); err != nil || string(got) != want {
			t.Errorf("ReadFile(%q) = %q, %v, want %q", name, got, err, want)
		}
	}
	if target, err := fsys.ReadLink("sub/link.txt"); err != nil || filepath.ToSlash(target) != "../notes.txt" {
		t.Errorf("ReadLink(sub/link.txt) = %q, %v, want ../notes.txt", target, err)
	}
	info, err := fsys.Lstat("sub/link.txt")
	if err != nil || info.Sys() == nil {
		t.Errorf("Lstat(sub/link.txt) = %v, %v, want it described in full", info, err)
	}
	if err := fsys.RemoveAll("shortcut"); err != nil {
		t.Errorf("RemoveAll(shortcut) = %v, want the link removed", err)
	}
	assertTreeUnchanged(t, dir)
}

// TestWholePathPolicyThroughLinks restricts one path, which a folder reached by
// another name must not give away.
func TestWholePathPolicyThroughLinks(t *testing.T) {
	dir, inner := newTree(t, treeFiles)
	symlink(t, dir, "sub", "alias")
	fsys := restrict(t, inner, Options{Patterns: []string{"sub/deep/two.txt"}})
	assertRefused(t, "Open", closing(fsys.Open("alias/deep/two.txt")))
	assertRefused(t, "Rename", fsys.Rename("alias/deep", "public"))
	assertRefused(t, "RemoveAll", fsys.RemoveAll("alias/deep"))
	want, err := inner.Lstat("sub/deep/two.txt")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := fsys.ReadDir("alias/deep")
	if err != nil {
		t.Fatal(err)
	}
	assertZeroValues(t, "ReadDir", infoOf(t, entries, "two.txt"), want)
	assertTreeUnchanged(t, dir)
}

func TestArchivesThroughLinks(t *testing.T) {
	dir, inner := newTree(t, treeFiles)
	writeZip(t, filepath.Join(dir, ".ssh", "keys.zip"), map[string]string{"readme.txt": "read me"})
	writeZip(t, filepath.Join(dir, "plain.zip"), map[string]string{"readme.txt": "read me"})
	symlink(t, dir, ".ssh/keys.zip", "public.zip")
	symlink(t, dir, "plain.zip", "other.zip")
	fsys := restrict(t, inner, Options{Patterns: []string{".ssh", "plain.zip.d/secret.txt"}})
	assertRefused(t, "Open", closing(fsys.Open("other.zip.d/secret.txt")))
	assertRefused(t, "Open", closing(fsys.Open("public.zip.d/readme.txt")))
	assertRefused(t, "Open", closing(fsys.Open("public.zip.d")))
	if got, err := fsys.ReadFile("other.zip.d/readme.txt"); err != nil || string(got) != "read me" {
		t.Errorf("ReadFile(other.zip.d/readme.txt) = %q, %v, want its body", got, err)
	}
}

// linkingFS records the links it is asked for and changes no tree. No driver
// makes symbolic links yet.
type linkingFS struct {
	types.FS
	made []string
}

func (l *linkingFS) Symlink(oldname string, newname string) error {
	l.made = append(l.made, newname+" -> "+oldname)
	return nil
}

func (l *linkingFS) Lchown(name string, _ int, _ int) error {
	l.made = append(l.made, "lchown "+name)
	return nil
}

func TestMakingLinks(t *testing.T) {
	dir, tree := newTree(t, treeFiles)
	symlink(t, dir, "../keys/server.key", "sub/clean.txt")
	inner := &linkingFS{FS: tree}
	fsys := restrict(t, inner, Options{})
	symlinks := fsys.(types.SymlinkFS)
	for _, link := range [][2]string{
		{"../keys/server.key", "sub/a.txt"},
		{"clean.txt", "sub/a.txt"},
		{"../keys/absent.key", "sub/a.txt"},
		{"notes.txt", "a.key"},
		{"/etc/hostname", "a.txt"},
		{"../outside.txt", "a.txt"},
	} {
		assertRefused(t, "Symlink "+link[1]+" to "+link[0], symlinks.Symlink(link[0], link[1]))
	}
	if err := symlinks.Symlink("../notes.txt", "sub/a.txt"); err != nil {
		t.Errorf("Symlink to a plain file = %v, want nil", err)
	}
	if err := symlinks.Symlink("notes.txt", "a/../b"); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("Symlink at an invalid name = %v, want fs.ErrInvalid", err)
	}
	lchowner := fsys.(types.LchownFS)
	if err := lchowner.Lchown("sub/clean.txt", 1, 1); err != nil {
		t.Errorf("Lchown of a clean link = %v, want nil", err)
	}
	assertRefused(t, "Lchown", lchowner.Lchown("keys/server.key", 1, 1))
	if want := []string{"sub/a.txt -> ../notes.txt", "lchown sub/clean.txt"}; !slices.Equal(inner.made, want) {
		t.Errorf("the inner file system was asked for %q, want %q", inner.made, want)
	}

	links := fsys.(types.LinkFS)
	for _, link := range [][2]string{
		{"keys/server.key", "hard.txt"}, {"sub/clean.txt", "hard.txt"}, {"notes.txt", "keys/hard.key"},
	} {
		err := links.Link(link[0], link[1])
		assertRefused(t, "Link "+link[0]+" as "+link[1], err)
		if _, ok := errors.AsType[*os.LinkError](err); !ok {
			t.Errorf("Link(%q, %q) = %T, want an *os.LinkError", link[0], link[1], err)
		}
	}
	if err := restrict(t, openTree(t, dir), Options{}).(types.LinkFS).Link("notes.txt", "hard.txt"); err != nil {
		t.Errorf("Link of a plain file = %v, want nil", err)
	}
}

// TestNestedArchives resolves deep into archives inside archives, whose cost
// must not double with each level.
func TestNestedArchives(t *testing.T) {
	const levels = 24
	lstats := &countingFS{}
	_, tree := newTree(t, nil)
	lstats.FS = tree
	fsys, err := New(lstats, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	if _, err := fsys.Stat(strings.TrimSuffix(strings.Repeat("a.zip.d/", levels), "/")); err != nil {
		t.Fatal(err)
	}
	if lstats.lstats > 3*levels {
		t.Errorf("a path of %d nested archives took %d lookups", levels, lstats.lstats)
	}
}

// countingFS claims that every path is an archive's folder, and counts how often
// it is asked.
type countingFS struct {
	types.FS
	lstats int
}

func (c *countingFS) IsMountedArchiveDir(name string) bool { return strings.HasSuffix(name, ".zip.d") }

func (c *countingFS) Lstat(name string) (fs.FileInfo, error) {
	c.lstats++
	return types.NewDirEntry(name), nil
}

func (c *countingFS) Stat(name string) (fs.FileInfo, error) { return types.NewDirEntry(name), nil }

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
