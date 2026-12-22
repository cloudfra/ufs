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
	"os"
	"path/filepath"
	"testing"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
	"github.com/google/go-cmp/cmp"
)

// newLinkSource returns a file system with a file, a directory and links to
// both, one of them to nothing.
func newLinkSource(t *testing.T) types.WriteFS {
	t.Helper()
	fsys, dir := newHostDirFS(t)
	writeHostFile(t, dir, "z.txt", "content")
	if err := os.Mkdir(filepath.Join(dir, "dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeHostFile(t, dir, "dir/f.txt", "in dir")
	for name, target := range map[string]string{"a": "z.txt", "b": "missing", "c": "dir", "dir/up": "../z.txt"} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Skipf("cannot create a symbolic link here: %v", err)
		}
	}
	return fsys
}

func newHostDirFS(t *testing.T) (types.WriteFS, string) {
	t.Helper()
	dir := t.TempDir()
	fsys, err := ufs.New(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	return fsys, dir
}

func writeHostFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// readTree returns the content of every file below dir and the target of every
// link, which starts with an arrow.
func readTree(t *testing.T, fsys fs.FS) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.Type() == fs.ModeSymlink:
			target, err := fs.ReadLink(fsys, name)
			tree[name] = "-> " + filepath.ToSlash(target)
			return err
		case d.IsDir():
			return nil
		}
		data, err := fs.ReadFile(fsys, name)
		tree[name] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func assertTree(t *testing.T, fsys fs.FS, want map[string]string) {
	t.Helper()
	if diff := cmp.Diff(want, readTree(t, fsys)); diff != "" {
		t.Errorf("the tree differs (-want +got):\n%s", diff)
	}
}

func TestRsyncKeepsLinks(t *testing.T) {
	src := newLinkSource(t)
	dst, dir := newHostDirFS(t)
	writeHostFile(t, dir, "a", "replaced by the link")
	if err := os.Symlink("elsewhere", filepath.Join(dir, "b")); err != nil {
		t.Fatal(err)
	}
	if err := ops.Rsync(src, dst, "."); err != nil {
		t.Fatalf("Rsync() = %v, want nil", err)
	}
	assertTree(t, os.DirFS(dir), map[string]string{
		"a": "-> z.txt", "b": "-> missing", "c": "-> dir", "dir/f.txt": "in dir", "dir/up": "-> ../z.txt", "z.txt": "content",
	})
}

func TestRsyncLinkOverDirectory(t *testing.T) {
	src := newLinkSource(t)
	dst, dir := newHostDirFS(t)
	if err := os.Mkdir(filepath.Join(dir, "a"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeHostFile(t, dir, "a/kept", "kept")
	if err := ops.Rsync(src, dst, "."); !errors.Is(err, fs.ErrExist) {
		t.Errorf("Rsync() = %v, want ErrExist", err)
	}
	assertTree(t, os.DirFS(dir), map[string]string{
		"a/kept": "kept", "b": "-> missing", "c": "-> dir", "dir/f.txt": "in dir", "dir/up": "-> ../z.txt", "z.txt": "content",
	})
}

func TestRsyncToWhereNoLinkFits(t *testing.T) {
	src := newLinkSource(t)
	dst := newTestMemFS(t)
	t.Cleanup(ufsTesting.ValidateClose(t, dst))
	f, err := dst.Create("a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("kept"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	err = ops.Rsync(src, dst, ".")
	if !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Rsync() = %v, want ErrUnsupported", err)
	}
	assertTree(t, dst, map[string]string{"a": "kept", "dir/f.txt": "in dir", "z.txt": "content"})
}

// noLinkFS reports a taken name as such and fails to make a link at a free one.
type noLinkFS struct{ types.WriteFS }

var errNoLink = errors.New("no link today")

func (fsys noLinkFS) Symlink(_, newname string) error {
	if _, err := fs.Lstat(fsys.WriteFS, newname); err == nil {
		return fs.ErrExist
	}
	return errNoLink
}

func (fsys noLinkFS) Rename(oldPath, newPath string) error {
	return fsys.WriteFS.(types.RenameFS).Rename(oldPath, newPath)
}

func TestRsyncFailedLinkKeepsTheOldFile(t *testing.T) {
	src, srcDir := newHostDirFS(t)
	if err := os.Symlink("target", filepath.Join(srcDir, "l")); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	dst, dir := newHostDirFS(t)
	writeHostFile(t, dir, "l", "old")
	if err := ops.Rsync(src, noLinkFS{dst}, "."); !errors.Is(err, errNoLink) {
		t.Errorf("Rsync() = %v, want %v", err, errNoLink)
	}
	assertTree(t, os.DirFS(dir), map[string]string{"l": "old"})
}
