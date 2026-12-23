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
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/cloudfra/ufs"
	_ "github.com/cloudfra/ufs/drivers/core" // Registers the file and memory drivers.
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// treeFiles is the fixture: restricted names at three depths beside the files
// the default policy leaves alone.
var treeFiles = map[string]string{
	"keys/server.key":  "the body of a restricted key\n",
	"deploy/prod/.env": "APP_MODE=production\n",
	".ssh/config":      "Host example\n",
	"notes.txt":        "a note\n",
	"sub/plain.txt":    "nothing restricted\n",
	"sub/deep/two.txt": "nothing restricted here either\n",
}

// restrictedNames are the names of [treeFiles] and their folders that the
// default policy restricts, with one that is not there.
var restrictedNames = []string{"keys/server.key", "deploy/prod/.env", ".ssh/config", ".ssh", "keys/missing.key"}

// invalidNames are spellings every file system refuses as invalid.
var invalidNames = []string{"/absolute", "../up", "a/../b", "", "a//b", "a/", "./a"}

// newTree writes files below a new directory and opens it with [ufs.New].
func newTree(tb testing.TB, files map[string]string) (string, types.FS) {
	tb.Helper()
	dir := tb.TempDir()
	for name, body := range files {
		writeHost(tb, filepath.Join(dir, filepath.FromSlash(name)), body)
	}

	return dir, openTree(tb, dir)
}

// openTree opens dir with [ufs.New] as the [types.FS] a wrapper takes. It is
// closed with the test even if nothing wraps it, because Windows removes no
// folder that is open.
func openTree(tb testing.TB, dir string) types.FS {
	tb.Helper()
	fsys, err := ufs.New(tb.Context(), dir)
	if err != nil {
		tb.Fatalf("ufs.New(%q) = %v", dir, err)
	}

	tb.Cleanup(ufsTesting.ValidateClose(tb, fsys))

	return fsys.(types.FS)
}

// writeHost writes body to a file of the host, with its folders.
func writeHost(tb testing.TB, name, body string) {
	tb.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
		tb.Fatal(err)
	}
}

// restrict wraps inner and closes the wrapper with the test.
func restrict(tb testing.TB, inner types.FS, opts Options) types.FS {
	tb.Helper()
	fsys, err := New(inner, opts)
	if err != nil {
		tb.Fatalf("New() = %v, want nil", err)
	}
	tb.Cleanup(ufsTesting.ValidateClose(tb, fsys))

	return fsys
}

// assertRefused checks that err is a refusal by policy, told as a permission
// failure and never as a missing file.
func assertRefused(tb testing.TB, what string, err error) {
	tb.Helper()
	if !errors.Is(err, ErrProtected) || !errors.Is(err, fs.ErrPermission) {
		tb.Errorf("%s = %v, want an error matching ErrProtected and fs.ErrPermission", what, err)
	}
	if errors.Is(err, fs.ErrNotExist) {
		tb.Errorf("%s = %v, want no claim that the entry is missing", what, err)
	}
}

// nameOp is an operation on one name.
type nameOp struct {
	op   types.OpType
	call func(fsys types.FS, name string) error
}

// refusedOps are the operations on one name that a restricted name refuses.
var refusedOps = map[string]nameOp{
	"Open": {types.OpOpen, func(fsys types.FS, name string) error { return closing(fsys.Open(name)) }},
	"OpenFile/read": {types.OpOpen, func(fsys types.FS, name string) error {
		return closing(fsys.OpenFile(name, os.O_RDONLY, 0))
	}},
	"OpenFile/create": {types.OpOpen, func(fsys types.FS, name string) error {
		return closing(fsys.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600))
	}},
	"ReadFile":  {types.OpReadFile, func(fsys types.FS, name string) error { _, err := fsys.ReadFile(name); return err }},
	"ReadLink":  {types.OpReadLink, func(fsys types.FS, name string) error { _, err := fsys.ReadLink(name); return err }},
	"Create":    {types.OpCreate, func(fsys types.FS, name string) error { return closing(fsys.Create(name)) }},
	"MkdirAll":  {types.OpMkdir, func(fsys types.FS, name string) error { return fsys.MkdirAll(name, 0o750) }},
	"Remove":    {types.OpRemove, func(fsys types.FS, name string) error { return fsys.Remove(name) }},
	"RemoveAll": {types.OpRemoveAll, func(fsys types.FS, name string) error { return fsys.RemoveAll(name) }},
	"Mkdir": {types.OpMkdir, func(fsys types.FS, name string) error {
		return fsys.(types.MkdirFS).Mkdir(name, 0o750)
	}},
	"WriteFile": {types.OpWriteFile, func(fsys types.FS, name string) error {
		return fsys.(types.WriteFileFS).WriteFile(name, []byte("replaced"), 0o600)
	}},
	"BatchCreate": {types.OpBatchCreate, func(fsys types.FS, name string) error {
		return ops.BatchCreate(fsys, types.BatchFile{Name: name, Data: []byte("replaced")})
	}},
	"Chmod": {types.OpChmod, func(fsys types.FS, name string) error { return fsys.(types.ChmodFS).Chmod(name, 0o644) }},
	"Chown": {types.OpChown, func(fsys types.FS, name string) error { return fsys.(types.ChownFS).Chown(name, -1, -1) }},
	"Lchown": {types.OpLchown, func(fsys types.FS, name string) error {
		return fsys.(types.LchownFS).Lchown(name, -1, -1)
	}},
	"Chtimes": {types.OpChtimes, func(fsys types.FS, name string) error {
		return fsys.(types.ChtimesFS).Chtimes(name, time.Now(), time.Now())
	}},
	"CopyFile/from": {types.OpCopy, func(fsys types.FS, name string) error {
		return fsys.(types.CopyFileFS).CopyFile(name, "copied.txt")
	}},
	"CopyFile/to": {types.OpCopy, func(fsys types.FS, name string) error {
		return fsys.(types.CopyFileFS).CopyFile("notes.txt", name)
	}},
	"ExternalPath": {types.OpExternalPath, func(fsys types.FS, name string) error {
		hostPath, err := fsys.(types.ExternalPathGetFS).ExternalPath(name)
		if hostPath != "" {
			return errors.New("ExternalPath told where the file is: " + hostPath)
		}

		return err
	}},
	"Watch": {types.OpWatch, func(fsys types.FS, name string) error {
		_, err := fsys.(types.Watcher).Watch(context.Background(), name, func(types.NotifyOp, string) {})

		return err
	}},
}

// closing closes a handle that an operation returned, for its error alone.
func closing[F fs.File](f F, err error) error {
	if err != nil {
		return err
	}

	return f.Close()
}

func TestRestrictedNamesAreRefused(t *testing.T) {
	for opName, op := range refusedOps {
		t.Run(opName, func(t *testing.T) {
			dir, inner := newTree(t, treeFiles)
			fsys := restrict(t, inner, Options{})
			for _, name := range restrictedNames {
				err := op.call(fsys, name)
				assertRefused(t, opName+" "+name, err)
				if pathErr, ok := errors.AsType[*fs.PathError](err); !ok || pathErr.Path != name || pathErr.Op != string(op.op) {
					t.Errorf("%s(%q) = %#v, want an *fs.PathError for %q", opName, name, err, op.op)
				}
			}
			assertTreeUnchanged(t, dir)
		})
	}
}

// assertTreeUnchanged checks that dir still holds treeFiles.
func assertTreeUnchanged(t *testing.T, dir string) {
	t.Helper()
	for name, want := range treeFiles {
		got, err := fs.ReadFile(os.DirFS(dir), name)
		if err != nil || string(got) != want {
			t.Errorf("%s holds %q, %v, want it untouched", name, got, err)
		}
	}
}

func TestInvalidNamesStayInvalid(t *testing.T) {
	_, inner := newTree(t, treeFiles)
	fsys := restrict(t, inner, Options{Patterns: []string{"*"}})
	for opName, op := range refusedOps {
		for _, name := range invalidNames {
			if err := op.call(fsys, name); !errors.Is(err, fs.ErrInvalid) {
				t.Errorf("%s(%q) = %v, want fs.ErrInvalid", opName, name, err)
			}
		}
	}
	for _, name := range invalidNames {
		if err := fsys.Rename("notes.txt", name); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("Rename to %q = %v, want fs.ErrInvalid", name, err)
		}
		if _, err := fsys.Stat(name); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("Stat(%q) = %v, want fs.ErrInvalid", name, err)
		}
		if _, err := fsys.ReadDir(name); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("ReadDir(%q) = %v, want fs.ErrInvalid", name, err)
		}
	}
}

func TestPlainNamesPassThrough(t *testing.T) {
	_, inner := newTree(t, treeFiles)
	fsys := restrict(t, inner, Options{})
	for _, name := range []string{"notes.txt", "sub/plain.txt", "sub/deep/two.txt"} {
		if got, err := fsys.ReadFile(name); err != nil || string(got) != treeFiles[name] {
			t.Errorf("ReadFile(%q) = %q, %v, want its body", name, got, err)
		}
		want, err := inner.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := fsys.Stat(name); err != nil || got.Size() != want.Size() || !got.ModTime().Equal(want.ModTime()) {
			t.Errorf("Stat(%q) = %v, %v, want what the inner file system reports", name, got, err)
		}
	}
	for _, step := range []struct {
		what string
		call func() error
	}{
		{"MkdirAll", func() error { return fsys.MkdirAll("made/below", 0o750) }},
		{"Create", func() error { return closing(fsys.Create("made/new.txt")) }},
		{"Rename", func() error { return fsys.Rename("made/new.txt", "made/moved.txt") }},
		{"Rename of a folder", func() error { return fsys.Rename("sub", "moved") }},
		{"Remove", func() error { return fsys.Remove("made/moved.txt") }},
		{"RemoveAll", func() error { return fsys.RemoveAll("made") }},
		{"RemoveAll of nothing", func() error { return fsys.RemoveAll("absent") }},
		{"Release", fsys.Release},
	} {
		if err := step.call(); err != nil {
			t.Errorf("%s = %v, want nil", step.what, err)
		}
	}
	if _, err := fsys.Stat("absent.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Stat(absent.txt) = %v, want fs.ErrNotExist", err)
	}
}

// assertZeroValues checks what a restricted entry reports: the name and mode of
// want, and nothing else about it.
func assertZeroValues(t *testing.T, what string, got, want fs.FileInfo) {
	t.Helper()
	if got.Name() != want.Name() || got.Mode() != want.Mode() || got.IsDir() != want.IsDir() {
		t.Errorf("%s = %q %v, want %q %v", what, got.Name(), got.Mode(), want.Name(), want.Mode())
	}
	if got.Size() != 0 || !got.ModTime().Equal(time.Time{}) || got.Sys() != nil {
		t.Errorf("%s has size %d, time %v, Sys %v, want zero values", what, got.Size(), got.ModTime(), got.Sys())
	}
}

func TestRestrictedEntriesReportZeroValues(t *testing.T) {
	_, inner := newTree(t, treeFiles)
	fsys := restrict(t, inner, Options{})
	for _, name := range []string{"keys/server.key", "deploy/prod/.env", ".ssh", ".ssh/config"} {
		want, err := inner.Lstat(name)
		if err != nil {
			t.Fatal(err)
		}
		stat, err := fsys.Stat(name)
		if err != nil {
			t.Fatalf("Stat(%q) = %v, want the entry described", name, err)
		}
		assertZeroValues(t, "Stat "+name, stat, want)
		lstat, err := fsys.Lstat(name)
		if err != nil {
			t.Fatalf("Lstat(%q) = %v, want the entry described", name, err)
		}
		assertZeroValues(t, "Lstat "+name, lstat, want)

		entries, err := fsys.ReadDir(path.Dir(name))
		if err != nil {
			t.Fatalf("ReadDir(%q) = %v", path.Dir(name), err)
		}
		assertZeroValues(t, "ReadDir "+name, infoOf(t, entries, path.Base(name)), want)

		if path.Dir(name) == ".ssh" {
			continue // The handle of a restricted folder is refused.
		}
		dir, err := fsys.Open(path.Dir(name))
		if err != nil {
			t.Fatalf("Open(%q) = %v", path.Dir(name), err)
		}
		entries, err = dir.(fs.ReadDirFile).ReadDir(-1)
		if err != nil {
			t.Fatalf("ReadDir on the handle of %q = %v", path.Dir(name), err)
		}
		assertZeroValues(t, "handle "+name, infoOf(t, entries, path.Base(name)), want)
		if err := dir.Close(); err != nil {
			t.Error(err)
		}
	}
}

// infoOf is the Info of the entry called name, which has to be listed.
func infoOf(t *testing.T, entries []fs.DirEntry, name string) fs.FileInfo {
	t.Helper()
	for _, entry := range entries {
		if entry.Name() != name {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			t.Fatalf("Info() of %q = %v", name, err)
		}
		if entry.IsDir() != info.IsDir() || entry.Type() != info.Mode().Type() {
			t.Errorf("the entry of %q and its Info disagree on the type", name)
		}

		return info
	}
	t.Fatalf("%q is not listed, want it visible", name)

	return nil
}

func TestRenameChecksBothEnds(t *testing.T) {
	dir, inner := newTree(t, treeFiles)
	fsys := restrict(t, inner, Options{})
	for _, move := range [][2]string{
		{"keys/server.key", "public.txt"},
		{"notes.txt", "keys/server.key"},
		{"notes.txt", "new.key"},
		{".ssh", "public"},
		// A folder takes what is in it along.
		{"deploy", "public"},
		{"deploy/prod", "public"},
	} {
		err := fsys.Rename(move[0], move[1])
		assertRefused(t, "Rename "+move[0]+" to "+move[1], err)
		if _, ok := errors.AsType[*os.LinkError](err); !ok {
			t.Errorf("Rename(%q, %q) = %T, want an *os.LinkError", move[0], move[1], err)
		}
	}
	assertTreeUnchanged(t, dir)
}

// TestFoldersAroundRestrictedEntries moves and removes folders whose own names
// are clean, where a policy on a whole path would stop matching after the move.
func TestFoldersAroundRestrictedEntries(t *testing.T) {
	dir, inner := newTree(t, treeFiles)
	fsys := restrict(t, inner, Options{Patterns: []string{"sub/deep/two.txt"}})
	assertRefused(t, "Rename", fsys.Rename("sub", "public"))
	assertRefused(t, "RemoveAll", fsys.RemoveAll("sub"))
	assertRefused(t, "RemoveAll of the root", fsys.RemoveAll("."))
	assertTreeUnchanged(t, dir)
	if err := fsys.RemoveAll("keys"); err != nil {
		t.Errorf("RemoveAll(keys) = %v, want it removed, nothing in it is restricted", err)
	}
}

// writeZip writes an archive of files to a file of the host.
func writeZip(tb testing.TB, name string, files map[string]string) {
	tb.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for file, body := range files {
		f, err := w.Create(file)
		if err != nil {
			tb.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			tb.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		tb.Fatal(err)
	}
	writeHost(tb, name, b.String())
}

func TestArchives(t *testing.T) {
	dir, inner := newTree(t, treeFiles)
	content := map[string]string{"readme.txt": "read me", "server.key": "a key"}
	writeZip(t, filepath.Join(dir, "backup.zip"), content)
	writeZip(t, filepath.Join(dir, "private.zip"), content)
	fsys := restrict(t, inner, Options{Patterns: append([]string{"private.zip"}, DefaultPatterns...)})

	if got, err := fsys.ReadFile("backup.zip.d/readme.txt"); err != nil || string(got) != "read me" {
		t.Errorf("ReadFile(backup.zip.d/readme.txt) = %q, %v, want its body", got, err)
	}
	for _, name := range []string{"backup.zip.d/server.key", "private.zip", "private.zip.d", "private.zip.d/readme.txt"} {
		assertRefused(t, "Open "+name, closing(fsys.Open(name)))
	}
	if !fsys.(types.MountedArchiveDirFS).IsMountedArchiveDir("backup.zip.d") {
		t.Error("IsMountedArchiveDir(backup.zip.d) = false, want true")
	}
	// The content of an archive goes with the archive, so it holds nothing back.
	// Windows moves no file that is open, as a mounted archive is.
	if err := fsys.Release(); err != nil {
		t.Fatal(err)
	}
	if err := fsys.Rename("backup.zip", "moved.zip"); err != nil {
		t.Errorf("Rename(backup.zip) = %v, want it moved", err)
	}
}

// lookingFS records the names it is asked to describe.
type lookingFS struct {
	types.FS
	names []string
}

func (l *lookingFS) IsMountedArchiveDir(name string) bool {
	return l.FS.(types.MountedArchiveDirFS).IsMountedArchiveDir(name)
}

func (l *lookingFS) Lstat(name string) (fs.FileInfo, error) {
	l.names = append(l.names, name)
	return l.FS.Lstat(name)
}

// TestMovingAFolderOpensNoArchive checks that looking for restricted entries
// leaves the archives below closed, which Windows needs to move them.
func TestMovingAFolderOpensNoArchive(t *testing.T) {
	dir, tree := newTree(t, treeFiles)
	writeZip(t, filepath.Join(dir, "sub", "backup.zip"), map[string]string{"server.key": "a key"})
	inner := &lookingFS{FS: tree}
	if err := restrict(t, inner, Options{}).Rename("sub", "moved"); err != nil {
		t.Errorf("Rename(sub) = %v, want it moved", err)
	}
	if slices.Contains(inner.names, "sub/backup.zip.d") {
		t.Errorf("Rename(sub) looked at %q, which mounts the archive", inner.names)
	}
}

func TestNewRejectsBadOptions(t *testing.T) {
	_, inner := newTree(t, nil)
	defer ufsTesting.ValidateClose(t, inner)()
	for name, opts := range map[string]Options{
		"malformed pattern":        {Patterns: []string{"["}},
		"markers beside a policy":  {Markers: []string{"x"}, Policy: FilesOnly},
		"patterns beside a policy": {Patterns: []string{"*.key"}, Policy: FilesOnly},
	} {
		if _, err := New(inner, opts); err == nil {
			t.Errorf("New() with %s = nil, want an error", name)
		}
	}
}
