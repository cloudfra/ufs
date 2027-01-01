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

package host

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	fusefs "github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// These tests drive the FUSE nodes through go-fuse's own bridge, the
// fuse.RawFileSystem the kernel's requests are decoded into, so they run
// without /dev/fuse: everything but the kernel is the code a mount runs.

const rootNodeID = 1

// rawFS is the bridge over a fuseNode rooted at a file system.
type rawFS struct {
	t    *testing.T
	root *fuseNode
	raw  fuse.RawFileSystem
}

func newRawFS(t *testing.T, fsys types.ReadFS) *rawFS {
	t.Helper()
	root := &fuseNode{fsys: fsys}
	return &rawFS{t: t, root: root, raw: fusefs.NewNodeFS(root, &fusefs.Options{})}
}

func header(node uint64) fuse.InHeader {
	return fuse.InHeader{NodeId: node}
}

func (r *rawFS) lookup(parent uint64, name string) (fuse.EntryOut, fuse.Status) {
	var out fuse.EntryOut
	status := r.raw.Lookup(r.t.Context().Done(), &fuse.InHeader{NodeId: parent}, name, &out)
	return out, status
}

// mustLookup returns the node ID of name in the root.
func (r *rawFS) mustLookup(name string) uint64 {
	r.t.Helper()
	out, status := r.lookup(rootNodeID, name)
	if !status.Ok() {
		r.t.Fatalf("Lookup(%q) = %v, want OK", name, status)
	}
	return out.NodeId
}

func (r *rawFS) open(node uint64, flags uint32) (uint64, fuse.Status) {
	var out fuse.OpenOut
	status := r.raw.Open(r.t.Context().Done(), &fuse.OpenIn{InHeader: header(node), Flags: flags}, &out)
	return out.Fh, status
}

func (r *rawFS) create(name string, flags uint32, mode uint32) (fuse.CreateOut, fuse.Status) {
	var out fuse.CreateOut
	in := &fuse.CreateIn{InHeader: header(rootNodeID), Flags: flags, Mode: mode}
	status := r.raw.Create(r.t.Context().Done(), in, name, &out)
	return out, status
}

func (r *rawFS) write(node uint64, fh uint64, data string, off uint64) {
	r.t.Helper()
	in := &fuse.WriteIn{InHeader: header(node), Fh: fh, Offset: off, Size: clampToUint32(len(data))}
	if n, status := r.raw.Write(r.t.Context().Done(), in, []byte(data)); !status.Ok() || int(n) != len(data) {
		r.t.Fatalf("Write(%q, %d) = %d, %v, want %d, OK", data, off, n, status, len(data))
	}
}

func (r *rawFS) release(node uint64, fh uint64) {
	r.raw.Release(r.t.Context().Done(), &fuse.ReleaseIn{InHeader: header(node), Fh: fh})
}

func (r *rawFS) setattr(in fuse.SetAttrInCommon) (fuse.AttrOut, fuse.Status) {
	var out fuse.AttrOut
	status := r.raw.SetAttr(r.t.Context().Done(), &fuse.SetAttrIn{SetAttrInCommon: in}, &out)
	return out, status
}

func (r *rawFS) fsync(node uint64, fh uint64) fuse.Status {
	return r.raw.Fsync(r.t.Context().Done(), &fuse.FsyncIn{InHeader: header(node), Fh: fh})
}

// hostDirFS is a local directory mounted by ufs with the optional interfaces
// the nest does not hand on yet carried out on the directory itself, so the
// FUSE node has a driver that implements them natively. Chown and Lchown are
// recorded rather than done, since changing an owner needs privileges.
type hostDirFS struct {
	types.FS
	dir    string
	chowns []string
}

func newHostDirFS(t *testing.T, files map[string]string) *hostDirFS {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := osutil.WriteFile(filepath.Join(dir, name), []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	fsys, err := ufs.New(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(validateClose(t, fsys))
	full, ok := fsys.(types.FS)
	if !ok {
		t.Fatalf("ufs.New(%q) = %T, want a types.FS", dir, fsys)
	}
	return &hostDirFS{FS: full, dir: dir}
}

func (f *hostDirFS) host(name string) string {
	return filepath.Join(f.dir, filepath.FromSlash(name))
}

func (f *hostDirFS) Chtimes(name string, atime time.Time, mtime time.Time) error {
	return polyfills.Chtimes(f.FS, name, atime, mtime)
}

func (f *hostDirFS) Chmod(name string, mode fs.FileMode) error {
	return os.Chmod(f.host(name), mode)
}

func (f *hostDirFS) Chown(name string, uid int, gid int) error {
	f.chowns = append(f.chowns, fmt.Sprintf("chown %s %d %d", name, uid, gid))
	return nil
}

func (f *hostDirFS) Lchown(name string, uid int, gid int) error {
	f.chowns = append(f.chowns, fmt.Sprintf("lchown %s %d %d", name, uid, gid))
	return nil
}

func (f *hostDirFS) Symlink(oldname string, newname string) error {
	return os.Symlink(oldname, f.host(newname))
}

func (f *hostDirFS) Link(oldname string, newname string) error {
	return os.Link(f.host(oldname), f.host(newname))
}

// writeOnlyFS hides every interface of a file system but types.WriteFS, which
// leaves the polyfills to emulate OpenFile with Create.
type writeOnlyFS struct {
	types.WriteFS
}

func hostContent(t *testing.T, name string) string {
	t.Helper()
	data, err := osutil.ReadFile(name)
	if err != nil {
		t.Fatalf("ReadFile(%q) = %v", name, err)
	}
	return string(data)
}

// TestFuseSetattr changes the mode, owner and times of a file, each through
// the interface of the driver, and checks the attributes the call answers with.
func TestFuseSetattr(t *testing.T) {
	t.Parallel()
	fsys := newHostDirFS(t, map[string]string{"f.txt": "content"})
	r := newRawFS(t, fsys)
	node := r.mustLookup("f.txt")

	out, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: fuse.FATTR_MODE, Mode: syscall.S_IFREG | 0o640})
	if !status.Ok() {
		t.Fatalf("Setattr(mode 0640) = %v, want OK", status)
	}
	if got := out.Mode & 0o7777; got != 0o640 {
		t.Errorf("Setattr(mode 0640) answered mode %#o, want %#o", got, 0o640)
	}
	if info, err := osutil.Stat(fsys.host("f.txt")); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("host Stat after chmod = %v, %v, want mode 0640", info, err)
	}

	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: fuse.FATTR_UID | fuse.FATTR_GID, Uid: 123, Gid: 456}); !status.Ok() {
		t.Fatalf("Setattr(uid, gid) = %v, want OK", status)
	}
	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: fuse.FATTR_GID, Gid: 7}); !status.Ok() {
		t.Fatalf("Setattr(gid) = %v, want OK", status)
	}
	if want := []string{"chown f.txt 123 456", "chown f.txt -1 7"}; !slices.Equal(fsys.chowns, want) {
		t.Errorf("chowns = %q, want %q", fsys.chowns, want)
	}

	mtime := time.Unix(1_000_000_000, 500)
	out, status = r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: fuse.FATTR_MTIME, Mtime: clampToUint64(mtime.Unix()), Mtimensec: clampToUint32(mtime.Nanosecond())})
	if !status.Ok() {
		t.Fatalf("Setattr(mtime) = %v, want OK", status)
	}
	if got := out.ModTime(); !got.Equal(mtime) {
		t.Errorf("Setattr(mtime) answered mtime %v, want %v", got, mtime)
	}
	if info, err := osutil.Stat(fsys.host("f.txt")); err != nil || !info.ModTime().Equal(mtime) {
		t.Errorf("host Stat after utimes = %v, %v, want mtime %v", info.ModTime(), err, mtime)
	}
}

// TestFuseSetattrUnsupported checks a driver without ChmodFS or ChownFS: the
// change is ENOTSUP, not EIO, while the times it can set are set.
func TestFuseSetattrUnsupported(t *testing.T) {
	t.Parallel()
	fsys := newMemFS(t)
	if err := writeFile(fsys, "f.txt", "content"); err != nil {
		t.Fatal(err)
	}
	r := newRawFS(t, fsys)
	node := r.mustLookup("f.txt")

	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: fuse.FATTR_MODE, Mode: 0o600}); status != fuse.ENOTSUP {
		t.Errorf("Setattr(mode) = %v, want ENOTSUP", status)
	}
	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: fuse.FATTR_UID, Uid: 1}); status != fuse.ENOTSUP {
		t.Errorf("Setattr(uid) = %v, want ENOTSUP", status)
	}
	mtime := time.Unix(1_500_000_000, 0)
	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: fuse.FATTR_MTIME, Mtime: clampToUint64(mtime.Unix())}); !status.Ok() {
		t.Fatalf("Setattr(mtime) = %v, want OK", status)
	}
	if info, err := fsys.Stat("f.txt"); err != nil || !info.ModTime().Equal(mtime) {
		t.Errorf("Stat after utimes = %v, %v, want mtime %v", info, err, mtime)
	}
}

// TestFuseReadOnly checks that every change to a file system that is only a
// types.ReadFS is EROFS.
func TestFuseReadOnly(t *testing.T) {
	t.Parallel()
	fsys := newMemFS(t)
	if err := writeFile(fsys, "f.txt", "content"); err != nil {
		t.Fatal(err)
	}
	r := newRawFS(t, fuseReadOnlyFS{fsys})
	node := r.mustLookup("f.txt")

	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: fuse.FATTR_SIZE}); status != fuse.EROFS {
		t.Errorf("Setattr(size) = %v, want EROFS", status)
	}
	for _, flags := range []uint32{syscall.O_WRONLY, syscall.O_RDWR, syscall.O_RDONLY | syscall.O_TRUNC} {
		if _, status := r.open(node, flags); status != fuse.EROFS {
			t.Errorf("Open(%#x) = %v, want EROFS", flags, status)
		}
	}
	if fh, status := r.open(node, syscall.O_RDONLY); !status.Ok() {
		t.Errorf("Open(O_RDONLY) = %v, want OK", status)
	} else {
		r.release(node, fh)
	}
	var out fuse.EntryOut
	if status := r.raw.Symlink(t.Context().Done(), &fuse.InHeader{NodeId: rootNodeID}, "f.txt", "l", &out); status != fuse.EROFS {
		t.Errorf("Symlink = %v, want EROFS", status)
	}
	if status := r.raw.Link(t.Context().Done(), &fuse.LinkIn{InHeader: header(rootNodeID), Oldnodeid: node}, "h", &out); status != fuse.EROFS {
		t.Errorf("Link = %v, want EROFS", status)
	}
}

// TestFuseTruncatePath truncates a file by name, as truncate(2) does, which
// brings no handle.
func TestFuseTruncatePath(t *testing.T) {
	t.Parallel()
	fsys := newHostDirFS(t, map[string]string{"f.txt": "abcdef"})
	r := newRawFS(t, fsys)
	node := r.mustLookup("f.txt")

	for _, tc := range []struct {
		size uint64
		want string
	}{
		{size: 3, want: "abc"},
		{size: 3, want: "abc"},
		{size: 5, want: "abc\x00\x00"},
		{size: 0, want: ""},
	} {
		out, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: fuse.FATTR_SIZE, Size: tc.size})
		if !status.Ok() || out.Size != tc.size {
			t.Fatalf("Setattr(size %d) = size %d, %v, want %d, OK", tc.size, out.Size, status, tc.size)
		}
		if got := hostContent(t, fsys.host("f.txt")); got != tc.want {
			t.Errorf("content after truncate to %d = %q, want %q", tc.size, got, tc.want)
		}
	}
}

// TestFuseTruncateHandle truncates through the handle, as ftruncate(2) does.
func TestFuseTruncateHandle(t *testing.T) {
	t.Parallel()
	fsys := newHostDirFS(t, map[string]string{"f.txt": "abcdef"})
	r := newRawFS(t, fsys)
	node := r.mustLookup("f.txt")

	fh, status := r.open(node, syscall.O_RDWR)
	if !status.Ok() {
		t.Fatalf("Open(O_RDWR) = %v, want OK", status)
	}
	defer r.release(node, fh)
	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: fuse.FATTR_SIZE | fuse.FATTR_FH, Fh: fh, Size: 2}); !status.Ok() {
		t.Fatalf("Setattr(size 2, fh) = %v, want OK", status)
	}
	r.write(node, fh, "Z", 2)
	if got, want := hostContent(t, fsys.host("f.txt")), "abZ"; got != want {
		t.Errorf("content after ftruncate and write = %q, want %q", got, want)
	}
}

// TestFuseTruncateMemFS checks truncate on memFS, whose buffered handles
// carry Truncate: a truncate through the handle shrinks the file where it
// stands and the file system observes it, a size the file has needs nothing,
// and emptying a file by name stays an O_TRUNC open.
func TestFuseTruncateMemFS(t *testing.T) {
	t.Parallel()
	fsys := newMemFS(t)
	if err := writeFile(fsys, "f.txt", "abcdef"); err != nil {
		t.Fatal(err)
	}
	r := newRawFS(t, fsys)
	node := r.mustLookup("f.txt")

	fh, status := r.open(node, syscall.O_RDWR)
	if !status.Ok() {
		t.Fatalf("Open(O_RDWR) = %v, want OK", status)
	}
	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: fuse.FATTR_SIZE | fuse.FATTR_FH, Fh: fh, Size: 6}); !status.Ok() {
		t.Errorf("Setattr(size 6, fh) of a 6-byte file = %v, want OK", status)
	}
	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: fuse.FATTR_SIZE | fuse.FATTR_FH, Fh: fh, Size: 2}); !status.Ok() {
		t.Fatalf("Setattr(size 2, fh) = %v, want OK", status)
	}
	if data, err := fs.ReadFile(fsys, "f.txt"); err != nil || string(data) != "ab" {
		t.Errorf("ReadFile after Setattr(size 2, fh) = %q, %v, want %q", data, err, "ab")
	}
	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: fuse.FATTR_SIZE | fuse.FATTR_FH, Fh: fh, Size: 0}); !status.Ok() {
		t.Errorf("Setattr(size 0, fh) = %v, want OK", status)
	}
	r.release(node, fh)

	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: fuse.FATTR_SIZE, Size: 0}); !status.Ok() {
		t.Fatalf("Setattr(size 0) = %v, want OK", status)
	}
	if data, err := fs.ReadFile(fsys, "f.txt"); err != nil || len(data) != 0 {
		t.Errorf("ReadFile after truncate to 0 = %q, %v, want empty", data, err)
	}
}

// TestFuseTruncateWithoutChtimes truncates on a driver without ChtimesFS the
// way truncate(2) arrives, a size with a modification time of now. The time is
// the truncate's own, so the call succeeds, while a time of the caller's that
// comes with a size is still set, and is ENOTSUP here.
func TestFuseTruncateWithoutChtimes(t *testing.T) {
	t.Parallel()
	mem := newMemFS(t)
	if err := writeFile(mem, "f.txt", "abcdef"); err != nil {
		t.Fatal(err)
	}
	r := newRawFS(t, writeOnlyFS{mem})
	node := r.mustLookup("f.txt")

	const now uint32 = fuse.FATTR_SIZE | fuse.FATTR_MTIME | fuse.FATTR_MTIME_NOW
	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: now}); !status.Ok() {
		t.Fatalf("Setattr(size 0, mtime now) = %v, want OK", status)
	}
	if data, err := fs.ReadFile(mem, "f.txt"); err != nil || len(data) != 0 {
		t.Errorf("ReadFile after truncate = %q, %v, want empty", data, err)
	}
	const given uint32 = fuse.FATTR_SIZE | fuse.FATTR_MTIME
	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(node), Valid: given, Mtime: 1}); status != fuse.ENOTSUP {
		t.Errorf("Setattr(size 0, mtime 1) = %v, want ENOTSUP", status)
	}
}

// TestFuseOpenFlags opens an existing file with the write flags open(2) takes.
// A write that keeps the content edits it in place, O_TRUNC empties it, and
// O_APPEND is left to the kernel, which sends each write at the end.
func TestFuseOpenFlags(t *testing.T) {
	t.Parallel()
	fsys := newHostDirFS(t, map[string]string{"f.txt": "original"})
	r := newRawFS(t, fsys)
	node := r.mustLookup("f.txt")
	name := fsys.host("f.txt")

	steps := []struct {
		flags uint32
		data  string
		off   uint64
		want  string
	}{
		{flags: syscall.O_WRONLY, data: "O", off: 0, want: "Original"},
		{flags: syscall.O_RDWR | syscall.O_APPEND, data: "!", off: 8, want: "Original!"},
		{flags: syscall.O_WRONLY | syscall.O_TRUNC, data: "new", off: 0, want: "new"},
	}
	for _, step := range steps {
		fh, status := r.open(node, step.flags)
		if !status.Ok() {
			t.Fatalf("Open(%#x) = %v, want OK", step.flags, status)
		}
		r.write(node, fh, step.data, step.off)
		r.release(node, fh)
		if got := hostContent(t, name); got != step.want {
			t.Errorf("content after Open(%#x) and Write(%q, %d) = %q, want %q", step.flags, step.data, step.off, got, step.want)
		}
	}
}

// TestFuseOpenWithoutOpenFile checks a driver that has Create but no OpenFile:
// a write open that would keep the content is ENOTSUP, as Create would replace
// it, while one with O_TRUNC replaces the file.
func TestFuseOpenWithoutOpenFile(t *testing.T) {
	t.Parallel()
	mem := newMemFS(t)
	if err := writeFile(mem, "f.txt", "original"); err != nil {
		t.Fatal(err)
	}
	r := newRawFS(t, writeOnlyFS{mem})
	node := r.mustLookup("f.txt")

	if _, status := r.open(node, syscall.O_WRONLY); status != fuse.ENOTSUP {
		t.Errorf("Open(O_WRONLY) = %v, want ENOTSUP", status)
	}
	fh, status := r.open(node, syscall.O_WRONLY|syscall.O_TRUNC)
	if !status.Ok() {
		t.Fatalf("Open(O_WRONLY|O_TRUNC) = %v, want OK", status)
	}
	r.write(node, fh, "new", 0)
	r.release(node, fh)
	if data, err := fs.ReadFile(mem, "f.txt"); err != nil || string(data) != "new" {
		t.Errorf("ReadFile = %q, %v, want %q", data, err, "new")
	}
}

// TestFuseCreate creates files with the flags and mode the kernel passes.
func TestFuseCreate(t *testing.T) {
	t.Parallel()
	fsys := newHostDirFS(t, map[string]string{"taken.txt": "taken"})
	r := newRawFS(t, fsys)

	out, status := r.create("new.sh", syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL, syscall.S_IFREG|0o700)
	if !status.Ok() {
		t.Fatalf("Create(new.sh) = %v, want OK", status)
	}
	r.write(out.NodeId, out.Fh, "#!/bin/sh\n", 0)
	r.release(out.NodeId, out.Fh)
	if info, err := osutil.Stat(fsys.host("new.sh")); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("host Stat(new.sh) = %v, %v, want mode 0700", info, err)
	}
	if got, want := hostContent(t, fsys.host("new.sh")), "#!/bin/sh\n"; got != want {
		t.Errorf("content of new.sh = %q, want %q", got, want)
	}

	if _, status := r.create("taken.txt", syscall.O_WRONLY|syscall.O_CREAT|syscall.O_EXCL, 0o600); status != fuse.Status(syscall.EEXIST) {
		t.Errorf("Create(taken.txt, O_EXCL) = %v, want EEXIST", status)
	}
	if got := hostContent(t, fsys.host("taken.txt")); got != "taken" {
		t.Errorf("content of taken.txt after refused create = %q, want %q", got, "taken")
	}
}

// TestFuseMkdir creates one directory and refuses a name that exists.
func TestFuseMkdir(t *testing.T) {
	t.Parallel()
	fsys := newMemFS(t)
	r := newRawFS(t, fsys)

	var out fuse.EntryOut
	in := &fuse.MkdirIn{InHeader: header(rootNodeID), Mode: 0o755}
	if status := r.raw.Mkdir(t.Context().Done(), in, "dir", &out); !status.Ok() {
		t.Fatalf("Mkdir(dir) = %v, want OK", status)
	}
	if out.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		t.Errorf("Mkdir(dir) answered mode %#o, want a directory", out.Mode)
	}
	if info, err := fsys.Stat("dir"); err != nil || !info.IsDir() {
		t.Errorf("Stat(dir) = %v, %v, want a directory", info, err)
	}
	if status := r.raw.Mkdir(t.Context().Done(), in, "dir", &out); status != fuse.Status(syscall.EEXIST) {
		t.Errorf("Mkdir(dir) again = %v, want EEXIST", status)
	}
}

// TestFuseLookupInodeStability checks that a lookup answers with the inode the
// tree already holds for the name. The kernel revalidates a cached entry by
// looking the name up again, and a fresh inode in that answer replaces, from
// the kernel's side, the file its open handles and inotify watches sit on:
// changes made afterwards are reported against an inode nothing watches, so a
// Watch of a mounted file system silently stops delivering once the entry
// timeout expires.
func TestFuseLookupInodeStability(t *testing.T) {
	t.Parallel()
	fsys := newMemFS(t)
	if err := writeFile(fsys, "f.txt", "content"); err != nil {
		t.Fatal(err)
	}
	r := newRawFS(t, fsys)

	first := r.mustLookup("f.txt")
	if again := r.mustLookup("f.txt"); again != first {
		t.Errorf("Lookup(f.txt) the second time = node %d, want node %d", again, first)
	}

	// A name looked up again after the kernel forgot the inode is the entry
	// timeout expiring and the entry being revalidated.
	r.raw.Forget(first, 1)
	if again := r.mustLookup("f.txt"); again != first {
		t.Errorf("Lookup(f.txt) after Forget = node %d, want node %d", again, first)
	}

	// A name removed and created again is a different file, and has to answer
	// with a different inode.
	if status := r.raw.Unlink(t.Context().Done(), &fuse.InHeader{NodeId: rootNodeID}, "f.txt"); !status.Ok() {
		t.Fatalf("Unlink(f.txt) = %v, want OK", status)
	}
	if err := writeFile(fsys, "f.txt", "fresh"); err != nil {
		t.Fatal(err)
	}
	if fresh := r.mustLookup("f.txt"); fresh == first {
		t.Errorf("Lookup(f.txt) of a recreated file = node %d, want a node of its own", fresh)
	}
}

// TestFuseSymlink creates a symbolic link and checks that the node is the link
// itself, which the kernel reads with Readlink, and that the changes a link
// takes go to the link: its owner through Lchown, and no times.
func TestFuseSymlink(t *testing.T) {
	t.Parallel()
	fsys := newHostDirFS(t, map[string]string{"f.txt": "content"})
	r := newRawFS(t, fsys)

	var out fuse.EntryOut
	if status := r.raw.Symlink(t.Context().Done(), &fuse.InHeader{NodeId: rootNodeID}, "f.txt", "l", &out); !status.Ok() {
		t.Fatalf("Symlink(f.txt, l) = %v, want OK", status)
	}
	if out.Mode&syscall.S_IFMT != syscall.S_IFLNK {
		t.Errorf("Symlink answered mode %#o, want a symbolic link", out.Mode)
	}
	if target, err := os.Readlink(fsys.host("l")); err != nil || target != "f.txt" {
		t.Errorf("host Readlink(l) = %q, %v, want %q", target, err, "f.txt")
	}

	looked, status := r.lookup(rootNodeID, "l")
	if !status.Ok() || looked.Mode&syscall.S_IFMT != syscall.S_IFLNK {
		t.Fatalf("Lookup(l) = mode %#o, %v, want a symbolic link", looked.Mode, status)
	}
	if target, status := r.raw.Readlink(t.Context().Done(), &fuse.InHeader{NodeId: looked.NodeId}); !status.Ok() || string(target) != "f.txt" {
		t.Errorf("Readlink(l) = %q, %v, want %q", target, status, "f.txt")
	}
	var attr fuse.AttrOut
	if status := r.raw.GetAttr(t.Context().Done(), &fuse.GetAttrIn{InHeader: header(looked.NodeId)}, &attr); !status.Ok() || attr.Mode&syscall.S_IFMT != syscall.S_IFLNK {
		t.Errorf("Getattr(l) = mode %#o, %v, want a symbolic link", attr.Mode, status)
	}

	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(looked.NodeId), Valid: fuse.FATTR_UID, Uid: 5}); !status.Ok() {
		t.Errorf("Setattr(uid) of the link = %v, want OK", status)
	}
	if want := []string{"lchown l 5 -1"}; !slices.Equal(fsys.chowns, want) {
		t.Errorf("chowns = %q, want %q", fsys.chowns, want)
	}
	if _, status := r.setattr(fuse.SetAttrInCommon{InHeader: header(looked.NodeId), Valid: fuse.FATTR_MTIME | fuse.FATTR_MTIME_NOW}); status != fuse.ENOTSUP {
		t.Errorf("Setattr(mtime) of the link = %v, want ENOTSUP", status)
	}

	entries, errno := r.root.Readdir(t.Context())
	if errno != 0 {
		t.Fatalf("Readdir() = %v", errno)
	}
	modes := map[string]uint32{}
	for entries.HasNext() {
		e, errno := entries.Next()
		if errno != 0 {
			t.Fatalf("Next() = %v", errno)
		}
		modes[e.Name] = e.Mode & syscall.S_IFMT
	}
	if want := map[string]uint32{"f.txt": syscall.S_IFREG, "l": syscall.S_IFLNK}; !maps.Equal(modes, want) {
		t.Errorf("Readdir() types = %v, want %v", modes, want)
	}
}

// TestFuseLink creates a hard link, which is answered with the inode of the
// file it links to.
func TestFuseLink(t *testing.T) {
	t.Parallel()
	fsys := newHostDirFS(t, map[string]string{"f.txt": "content"})
	r := newRawFS(t, fsys)
	node := r.mustLookup("f.txt")

	var out fuse.EntryOut
	if status := r.raw.Link(t.Context().Done(), &fuse.LinkIn{InHeader: header(rootNodeID), Oldnodeid: node}, "h", &out); !status.Ok() {
		t.Fatalf("Link(f.txt, h) = %v, want OK", status)
	}
	if out.NodeId != node {
		t.Errorf("Link answered node %d, want the node of f.txt, %d", out.NodeId, node)
	}
	a, errA := osutil.Stat(fsys.host("f.txt"))
	b, errB := osutil.Stat(fsys.host("h"))
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		t.Errorf("f.txt and h are not one file: %v, %v", errA, errB)
	}
}

// TestFuseLinkSymlinkUnsupported checks a driver with neither SymlinkFS nor
// LinkFS: both are ENOTSUP, and nothing is created.
func TestFuseLinkSymlinkUnsupported(t *testing.T) {
	t.Parallel()
	fsys := newMemFS(t)
	if err := writeFile(fsys, "f.txt", "content"); err != nil {
		t.Fatal(err)
	}
	r := newRawFS(t, fsys)
	node := r.mustLookup("f.txt")

	var out fuse.EntryOut
	if status := r.raw.Symlink(t.Context().Done(), &fuse.InHeader{NodeId: rootNodeID}, "f.txt", "l", &out); status != fuse.ENOTSUP {
		t.Errorf("Symlink = %v, want ENOTSUP", status)
	}
	if status := r.raw.Link(t.Context().Done(), &fuse.LinkIn{InHeader: header(rootNodeID), Oldnodeid: node}, "h", &out); status != fuse.ENOTSUP {
		t.Errorf("Link = %v, want ENOTSUP", status)
	}
	for _, name := range []string{"l", "h"} {
		if _, err := fsys.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Lstat(%q) = %v, want %v", name, err, fs.ErrNotExist)
		}
	}
}

// TestFuseFsync syncs a handle that can sync and one that cannot; both
// succeed, since a handle without Sync has nothing to commit before Close.
func TestFuseFsync(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		fsys types.ReadFS
	}{
		{name: "local", fsys: newHostDirFS(t, map[string]string{"f.txt": "content"})},
		{name: "memory", fsys: func() types.ReadFS {
			fsys := newMemFS(t)
			if err := writeFile(fsys, "f.txt", "content"); err != nil {
				t.Fatal(err)
			}
			return fsys
		}()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRawFS(t, tc.fsys)
			node := r.mustLookup("f.txt")
			fh, status := r.open(node, syscall.O_WRONLY)
			if !status.Ok() {
				t.Fatalf("Open(O_WRONLY) = %v, want OK", status)
			}
			defer r.release(node, fh)
			r.write(node, fh, "C", 0)
			if status := r.fsync(node, fh); !status.Ok() {
				t.Errorf("Fsync() = %v, want OK", status)
			}
			if status := r.fsync(rootNodeID, 0); !status.Ok() {
				t.Errorf("Fsync() without a handle = %v, want OK", status)
			}
		})
	}
}

func TestFuseErrnoUnsupported(t *testing.T) {
	t.Parallel()
	for _, err := range []error{
		errors.ErrUnsupported,
		ufserrors.NewUnimplemented(nil, "chmod"),
		ufserrors.NewPathError("open", "f", fmt.Errorf("keeps: %w", errors.ErrUnsupported)),
		syscall.ENOSYS,
		syscall.ENOTSUP,
	} {
		if got := fuseErrno(err); got != syscall.ENOTSUP {
			t.Errorf("fuseErrno(%v) = %v, want ENOTSUP", err, got)
		}
	}
}

func TestFuseModeDevices(t *testing.T) {
	t.Parallel()
	tests := []struct {
		mode fs.FileMode
		want uint32
	}{
		{fs.ModeDevice | fs.ModeCharDevice | 0o620, syscall.S_IFCHR | 0o620},
		{fs.ModeDevice | 0o660, syscall.S_IFBLK | 0o660},
		{fs.ModeSymlink | 0o777, syscall.S_IFLNK | 0o777},
		{fs.ModeNamedPipe, syscall.S_IFIFO},
		{fs.ModeSocket, syscall.S_IFSOCK},
	}
	for _, tc := range tests {
		if got := fuseMode(tc.mode); got != tc.want {
			t.Errorf("fuseMode(%v) = %#o, want %#o", tc.mode, got, tc.want)
		}
	}
}

func TestFileModeFromPOSIX(t *testing.T) {
	t.Parallel()
	tests := []struct {
		mode uint32
		want fs.FileMode
	}{
		{0o644, 0o644},
		{syscall.S_IFREG | 0o755, 0o755},
		{syscall.S_ISUID | syscall.S_ISGID | 0o750, fs.ModeSetuid | fs.ModeSetgid | 0o750},
		{syscall.S_IFDIR | syscall.S_ISVTX | 0o777, fs.ModeSticky | 0o777},
	}
	for _, tc := range tests {
		if got := fileModeFromPOSIX(tc.mode); got != tc.want {
			t.Errorf("fileModeFromPOSIX(%#o) = %v, want %v", tc.mode, got, tc.want)
		}
		if got := fuseMode(fileModeFromPOSIX(tc.mode)) & 0o7777; got != tc.mode&0o7777 {
			t.Errorf("fuseMode(fileModeFromPOSIX(%#o)) = %#o, want the same permission bits", tc.mode, got)
		}
	}
}

// TestFuseAttrOwner checks the owner of a node: the one the local disk
// records, and the user who mounted the volume for a driver that has none.
func TestFuseAttrOwner(t *testing.T) {
	t.Parallel()
	var attr fuse.Attr
	fuseAttrFromFileInfo(types.NewFileInfo("f", 0, 0o644, time.Time{}), &attr)
	if want := (fuse.Owner{Uid: clampToUint32(os.Getuid()), Gid: clampToUint32(os.Getgid())}); attr.Owner != want {
		t.Errorf("owner of a node without one = %v, want %v", attr.Owner, want)
	}

	dir := t.TempDir()
	info, err := osutil.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("Sys() = %T, want *syscall.Stat_t", info.Sys())
	}
	fuseAttrFromFileInfo(info, &attr)
	if want := (fuse.Owner{Uid: st.Uid, Gid: st.Gid}); attr.Owner != want {
		t.Errorf("owner of a local directory = %v, want %v", attr.Owner, want)
	}
}

func TestFuseMountOptionsAtomicTrunc(t *testing.T) {
	t.Parallel()
	opts := fuseMountOptions(newMemFS(t))
	if opts.ExtraCapabilities&fuse.CAP_ATOMIC_O_TRUNC == 0 {
		t.Errorf("ExtraCapabilities = %#x, want CAP_ATOMIC_O_TRUNC set", opts.ExtraCapabilities)
	}
}
