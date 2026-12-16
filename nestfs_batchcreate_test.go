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
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// TestNestFSBatchCreateAcrossMounts writes one batch whose names fall in two
// mounts and in the base: each name is written where the nest says it lives, and
// reading it back through the nest gives the same answer for all three.
func TestNestFSBatchCreateAcrossMounts(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?one=memory://&two/deep=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	ufsTesting.Must(t, ops.BatchCreate(fsys,
		types.BatchFile{Name: "base.txt", Data: []byte("base")},
		types.BatchFile{Name: "one/here/file.txt", Data: []byte("one")},
		types.BatchFile{Name: "two/deep/there/file.txt", Data: []byte("two")},
	))
	assertFileContent(t, fsys, "base.txt", "base")
	assertFileContent(t, fsys, "one/here/file.txt", "one")
	assertFileContent(t, fsys, "two/deep/there/file.txt", "two")
}

// TestNestFSBatchCreateMountHidesBase asks for a name the file system below the
// nest also holds: the batch must land in the mount, making the parents the name
// needs there, and must not write through to what the mount covers.
func TestNestFSBatchCreateMountHidesBase(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ufsTesting.Must(t, osutil.MkdirAll(filepath.Join(dir, "m")))
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "m", "hidden.txt"), []byte("below the mount")))

	fsys, err := NewFSBuilder(dir).MountFS("m", mustBaseFS(t, "memory://")).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	ufsTesting.Must(t, ops.BatchCreate(fsys, types.BatchFile{Name: "m/deep/file.txt", Data: []byte("mounted")}))
	assertFileContent(t, fsys, "m/deep/file.txt", "mounted")
	assertNotExist(t, fsys, "m/hidden.txt")

	data, err := osutil.ReadFile(filepath.Join(dir, "m", "hidden.txt"))
	ufsTesting.Must(t, err)
	if string(data) != "below the mount" {
		t.Errorf("the base holds %q at m/hidden.txt, want what it held before", data)
	}
	if _, err := osutil.ReadFile(filepath.Join(dir, "m", "deep", "file.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the base holds a file at m/deep/file.txt, want the mount to keep it: %v", err)
	}
}

// TestNestFSBatchCreateReadOnlyMount writes into the content directory the nest
// mounts for an archive, and over the archive itself: the archive cannot be
// written into, and a name that is only a file of the host is written as one.
func TestNestFSBatchCreateReadOnlyMount(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "data.zip"), makeTestZip(t, "inside")))
	fsys := mustNestFS(t, dir)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	err := ops.BatchCreate(fsys, types.BatchFile{Name: "data.zip.d/in.txt", Data: []byte("rewritten")})
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("BatchCreate(data.zip.d/in.txt) = %v, want fs.ErrPermission", err)
	}
	assertFileContent(t, fsys, "data.zip.d/in.txt", "inside")

	ufsTesting.Must(t, ops.BatchCreate(fsys, types.BatchFile{Name: "added.txt", Data: []byte("added")}))
	assertFileContent(t, fsys, "added.txt", "added")

	// The archive itself is a file of the host, so a batch may replace it. The
	// content directory the nest mounted for it must then say what the new
	// archive holds, not what the old one did.
	ufsTesting.Must(t, ops.BatchCreate(fsys, types.BatchFile{Name: "data.zip", Data: makeTestZip(t, "again")}))
	assertFileContent(t, fsys, "data.zip.d/in.txt", "again")
}

// TestNestFSBatchCreateNestNames checks the names a nest has to refuse whatever
// the batch looks like: a mount point is not a file to replace, a name below a
// file has nowhere to go, and a name that leaves the nest never reaches a mount.
// A name whose parents are missing is not one of them: the batch makes them, as
// the interface promises, and the nest makes them inside the mount.
func TestNestFSBatchCreateNestNames(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "top.txt", []byte("top"))

	for _, name := range []string{"m", "top.txt/under", "m/../out", "m/./here"} {
		if err := ops.BatchCreate(fsys, types.BatchFile{Name: name, Data: []byte("x")}); err == nil {
			t.Errorf("BatchCreate(%q) = nil, want an error", name)
		}
	}
	ufsTesting.Must(t, ops.BatchCreate(fsys, types.BatchFile{Name: "m/one/two.txt", Data: []byte("deep")}))
	assertFileContent(t, fsys, "m/one/two.txt", "deep")
	assertFileContent(t, fsys, "top.txt", "top")
	assertNotExist(t, fsys, "out")
}

// TestNestFSBatchCreateRefusedNames checks the two refusals a nest batch
// makes: a name repeated in the batch is caught by the check every name gets
// before any write, and a name the nest cannot place stops the batch where it
// stands, with the file written before it left in place. A closed nest refuses
// the batch outright.
func TestNestFSBatchCreateRefusedNames(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	err = ops.BatchCreate(fsys,
		types.BatchFile{Name: "one.txt", Data: []byte("one")},
		types.BatchFile{Name: "m", Data: []byte("a mount point")},
	)
	if err == nil {
		t.Fatal("BatchCreate with a mount point = nil, want an error")
	}
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) && pathErr.Op != string(types.OpBatchCreate) {
		t.Errorf("BatchCreate reported the operation %q, want %q", pathErr.Op, types.OpBatchCreate)
	}
	assertFileContent(t, fsys, "one.txt", "one")

	dup := ops.BatchCreate(fsys,
		types.BatchFile{Name: "twice.txt", Data: []byte("first")},
		types.BatchFile{Name: "twice.txt", Data: []byte("second")},
	)
	if !errors.Is(dup, fs.ErrInvalid) {
		t.Errorf("BatchCreate with a repeated name = %v, want fs.ErrInvalid", dup)
	}

	closed, err := New(t.Context(), "memory://")
	ufsTesting.Must(t, err)
	ufsTesting.Must(t, closed.Close())
	if err := ops.BatchCreate(closed, types.BatchFile{Name: "gone.txt", Data: []byte("x")}); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("BatchCreate of a closed nest = %v, want fs.ErrClosed", err)
	}
}

// TestNestFSBatchCreatePerMountWrite writes one batch that names the base and
// names below a mount of a local directory: the part below the mount lands in
// that directory, parents included, and the part in the base stays out of it.
// A file that names no Perm comes back writable by its owner; the exact mode
// it comes back with is pinned in a unix-tagged test, because a local
// directory on Windows reports no POSIX permission bits beyond writability.
func TestNestFSBatchCreatePerMountWrite(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fsys, err := NewFSBuilder("memory://").MountFS("loc", mustBaseFS(t, dir)).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	ufsTesting.Must(t, ops.BatchCreate(fsys,
		types.BatchFile{Name: "base.txt", Data: []byte("base")},
		types.BatchFile{Name: "loc/mode.txt", Data: []byte("mode"), Perm: 0o600},
		types.BatchFile{Name: "loc/deep/nest/b.txt", Data: []byte("deep")},
	))
	assertFileContent(t, fsys, "base.txt", "base")
	assertFileContent(t, fsys, "loc/mode.txt", "mode")
	assertFileContent(t, fsys, "loc/deep/nest/b.txt", "deep")

	hostData, err := osutil.ReadFile(filepath.Join(dir, "deep", "nest", "b.txt"))
	ufsTesting.Must(t, err)
	if string(hostData) != "deep" {
		t.Errorf("the local directory holds %q at deep/nest/b.txt, want %q", hostData, "deep")
	}
	info, err := osutil.Stat(filepath.Join(dir, "deep", "nest", "b.txt"))
	ufsTesting.Must(t, err)
	if info.Mode().Perm()&0o200 == 0 {
		t.Errorf("the local directory holds mode %v at deep/nest/b.txt, want it writable by its owner", info.Mode().Perm())
	}
	if _, err := osutil.ReadFile(filepath.Join(dir, "base.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("base.txt reached the local directory, want it kept in the memory base: %v", err)
	}
}

// TestNestFSBatchCreateNoRollbackAcrossMounts checks what a nest does not do.
// A batch whose names cross mounts is best effort: each name is written
// where the nest says it lives, in the caller's order, and the read-only
// mount stops the batch at its own name. The file the base already took
// stays written; nothing of a failed batch is undone, and what a name after
// the failure would have left is not something the batch promises.
func TestNestFSBatchCreateNoRollbackAcrossMounts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "data.zip"), makeTestZip(t, "inside")))
	fsys := mustNestFS(t, dir)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	err := ops.BatchCreate(fsys,
		types.BatchFile{Name: "host/early.txt", Data: []byte("early")},
		types.BatchFile{Name: "data.zip.d/in.txt", Data: []byte("cannot write")},
		types.BatchFile{Name: "host/late.txt", Data: []byte("late")},
	)
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("BatchCreate over a read-only mount = %v, want fs.ErrPermission", err)
	}
	assertFileContent(t, fsys, "host/early.txt", "early")
	assertFileContent(t, fsys, "data.zip.d/in.txt", "inside")
}
