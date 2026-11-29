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

package ufs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"sync"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
)

// recordingFS is a memFS that also answers the optional interfaces nestFS
// passes through, writing down each call with the names it was given, so a
// test can see that a call reached the file system holding the name, with the
// name as that file system sees it.
type recordingFS struct {
	types.WriteFS
	mu    sync.Mutex
	calls []string
}

func newRecordingFS(t *testing.T) *recordingFS {
	t.Helper()
	return &recordingFS{WriteFS: mustBaseFS(t, "memory://")}
}

func (r *recordingFS) record(format string, a ...any) error {
	r.mu.Lock()
	r.calls = append(r.calls, fmt.Sprintf(format, a...))
	r.mu.Unlock()
	return nil
}

func (r *recordingFS) Chmod(name string, mode fs.FileMode) error {
	return r.record("chmod %s %o", name, mode)
}

func (r *recordingFS) Chown(name string, uid, gid int) error {
	return r.record("chown %s %d %d", name, uid, gid)
}

func (r *recordingFS) Lchown(name string, uid, gid int) error {
	return r.record("lchown %s %d %d", name, uid, gid)
}

func (r *recordingFS) Symlink(oldname, newname string) error {
	return r.record("symlink %s %s", oldname, newname)
}

func (r *recordingFS) Link(oldname, newname string) error {
	return r.record("link %s %s", oldname, newname)
}

func (r *recordingFS) Mkdir(name string, perm fs.FileMode) error {
	return r.record("mkdir %s %o", name, perm)
}

func (r *recordingFS) CopyFile(src, dst string) error {
	return r.record("copy %s %s", src, dst)
}

func (r *recordingFS) took() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.calls)
}

// TestNestFSPassesOptionalInterfacesToTheMount calls each optional method on
// a name below a mount and checks that the mounted file system received it
// with the name relative to the mount.
func TestNestFSPassesOptionalInterfacesToTheMount(t *testing.T) {
	t.Parallel()
	inner := newRecordingFS(t)
	fsys, err := NewFSBuilder("memory://").MountFS("m", inner).Build(t.Context())
	if err != nil {
		t.Fatalf("Build = %v", err)
	}
	t.Cleanup(func() { _ = fsys.Close() }) //nolint:errcheck // the test is about the calls

	steps := []struct {
		call func() error
		want string
	}{
		{func() error { return fsys.(types.ChmodFS).Chmod("m/a.txt", 0o600) }, "chmod a.txt 600"},
		{func() error { return fsys.(types.ChownFS).Chown("m/a.txt", 1, 2) }, "chown a.txt 1 2"},
		{func() error { return fsys.(types.LchownFS).Lchown("m/l", 3, 4) }, "lchown l 3 4"},
		{func() error { return fsys.(types.SymlinkFS).Symlink("../target", "m/dir/l") }, "symlink ../target dir/l"},
		{func() error { return fsys.(types.LinkFS).Link("m/a.txt", "m/b.txt") }, "link a.txt b.txt"},
		{func() error { return fsys.(types.MkdirFS).Mkdir("m/new", 0o750) }, "mkdir new 750"},
		{func() error { return fsys.(types.CopyFileFS).CopyFile("m/a.txt", "m/c.txt") }, "copy a.txt c.txt"},
	}
	want := make([]string, 0, len(steps))
	for _, step := range steps {
		if err := step.call(); err != nil {
			t.Errorf("%s through the nest = %v, want nil", step.want, err)
		}
		want = append(want, step.want)
	}
	if got := inner.took(); !slices.Equal(got, want) {
		t.Errorf("the mounted file system received %q, want %q", got, want)
	}
}

// TestNestFSLinkAcrossMounts checks that a hard link between two mounted file
// systems is refused as unsupported, as link(2) refuses one across devices.
func TestNestFSLinkAcrossMounts(t *testing.T) {
	t.Parallel()
	fsys, err := NewFSBuilder("memory://").MountFS("a", newRecordingFS(t)).MountFS("b", newRecordingFS(t)).Build(t.Context())
	if err != nil {
		t.Fatalf("Build = %v", err)
	}
	t.Cleanup(func() { _ = fsys.Close() }) //nolint:errcheck // the test is about the call
	var linkErr *os.LinkError
	err = fsys.(types.LinkFS).Link("a/x", "b/x")
	if !errors.As(err, &linkErr) || !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Link across mounts = %v, want an *os.LinkError wrapping errors.ErrUnsupported", err)
	}
}

// TestNestFSCopyAcrossMounts copies a file from one mounted file system to
// another, which no single file system can do natively, and checks the
// content arrives and an existing destination is refused.
func TestNestFSCopyAcrossMounts(t *testing.T) {
	t.Parallel()
	fsys, err := NewFSBuilder("memory://").MountFS("a", mustBaseFS(t, "memory://")).MountFS("b", mustBaseFS(t, "memory://")).Build(t.Context())
	if err != nil {
		t.Fatalf("Build = %v", err)
	}
	t.Cleanup(func() { _ = fsys.Close() }) //nolint:errcheck // the test is about the copy
	if err := fsys.(types.WriteFileFS).WriteFile("a/src.txt", []byte("across"), 0o644); err != nil {
		t.Fatal(err)
	}
	copier := fsys.(types.CopyFileFS)
	if err := copier.CopyFile("a/src.txt", "b/dst.txt"); err != nil {
		t.Fatalf("CopyFile across mounts = %v, want nil", err)
	}
	if got, err := fsys.ReadFile("b/dst.txt"); err != nil || string(got) != "across" {
		t.Errorf("b/dst.txt = %q, %v, want %q", got, err, "across")
	}
	if err := copier.CopyFile("a/src.txt", "b/dst.txt"); !errors.Is(err, fs.ErrExist) {
		t.Errorf("CopyFile onto an existing file across mounts = %v, want fs.ErrExist", err)
	}
	if err := copier.CopyFile("a/missing", "b/other.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("CopyFile of a missing file across mounts = %v, want fs.ErrNotExist", err)
	}
}

// TestNestFSOptionalAfterClose checks that each pass-through refuses a
// closed nest with fs.ErrClosed rather than reaching the file system below.
func TestNestFSOptionalAfterClose(t *testing.T) {
	t.Parallel()
	inner := newRecordingFS(t)
	fsys := WrapNestFS(t.Context(), inner)
	if err := fsys.Close(); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"Chmod":    fsys.(types.ChmodFS).Chmod("a", 0o600),
		"Chown":    fsys.(types.ChownFS).Chown("a", 0, 0),
		"Lchown":   fsys.(types.LchownFS).Lchown("a", 0, 0),
		"Symlink":  fsys.(types.SymlinkFS).Symlink("t", "a"),
		"Link":     fsys.(types.LinkFS).Link("a", "b"),
		"Mkdir":    fsys.(types.MkdirFS).Mkdir("a", 0o755),
		"CopyFile": fsys.(types.CopyFileFS).CopyFile("a", "b"),
	} {
		if !errors.Is(err, fs.ErrClosed) {
			t.Errorf("%s after Close = %v, want fs.ErrClosed", name, err)
		}
	}
	if calls := inner.took(); len(calls) != 0 {
		t.Errorf("a closed nest passed on %q", calls)
	}
}
