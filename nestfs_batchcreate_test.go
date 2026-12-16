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
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// TestNestFSBatchCreateImplemented pins that nestFS is a [types.BatchCreateFS].
// The interface only asks a file system to write a batch it owns, not to keep a
// failed batch from leaving part of it written, and a nest can hold that up: it
// splits the batch among the file systems its names resolve to and writes each
// part where it lives, so a batch whose names run below one mount after another
// costs one write per mount instead of one per file.
func TestNestFSBatchCreateImplemented(t *testing.T) {
	t.Parallel()
	var fsys any = mustNestFS(t, "memory://")
	if _, ok := fsys.(types.BatchCreateFS); !ok {
		t.Fatal("nestFS does not implement types.BatchCreateFS, which no longer promises more than a nest can keep")
	}
}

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

// TestNestFSBatchCreateRefusedBeforeWriting checks that a batch is checked whole
// before the first write, even when its bad name is one that only the nest
// would notice, and that a closed nest refuses the batch outright.
func TestNestFSBatchCreateRefusedBeforeWriting(t *testing.T) {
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
// A nest asks each file system holding part of a batch for that whole part,
// in the order of the first name it holds, and a batch is best effort across
// those parts: the base is asked first and takes
// host/early.txt and host/late.txt together, so late.txt — a name after the
// one that fails below the read-only mount — is already written when the
// failure is reported. What a failed batch leaves on disk is not something a
// caller can predict from the list.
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
	assertFileContent(t, fsys, "host/late.txt", "late")
	assertFileContent(t, fsys, "data.zip.d/in.txt", "inside")
}

// TestNestFSBatchCreateOneCallPerFileSystem writes one batch whose names
// alternate between the base and a local directory mount, with the last name
// one the mount cannot hold. Each file system is asked once for its whole
// part, in the order of the first name it holds: the base part carries both
// of its names, including second.txt which comes after a mount name, and the
// mount part runs in order up to its failure, which stops that file system
// alone.
func TestNestFSBatchCreateOneCallPerFileSystem(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	mounted := t.TempDir()
	fsys, err := NewFSBuilder(base).MountFS("loc", mustBaseFS(t, mounted)).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	err = ops.BatchCreate(fsys,
		types.BatchFile{Name: "first.txt", Data: []byte("first")},
		types.BatchFile{Name: "loc/deep/a.txt", Data: []byte("a")},
		types.BatchFile{Name: "second.txt", Data: []byte("second")},
		types.BatchFile{Name: "loc/deep/a.txt/bad.txt", Data: []byte("bad")},
	)
	if err == nil {
		t.Fatal("BatchCreate with a name below a file = nil, want an error")
	}
	for name, want := range map[string]string{"first.txt": "first", "second.txt": "second"} {
		hostData, err := osutil.ReadFile(filepath.Join(base, name))
		ufsTesting.Must(t, err)
		if string(hostData) != want {
			t.Errorf("the base directory holds %q at %s, want %q", hostData, name, want)
		}
	}
	hostData, err := osutil.ReadFile(filepath.Join(mounted, "deep", "a.txt"))
	ufsTesting.Must(t, err)
	if string(hostData) != "a" {
		t.Errorf("the mount directory holds %q at deep/a.txt, want %q", hostData, "a")
	}
	if _, err := osutil.ReadFile(filepath.Join(mounted, "deep", "a.txt", "bad.txt")); err == nil {
		t.Error("the mount directory holds deep/a.txt/bad.txt, want the part stopped at its failing name")
	}
}

// batchPartRecorder is a base file system that answers [types.BatchCreateFS] and
// keeps every part it is asked to write, so a test can read what a nest hands
// the file system that holds the batch, including the mode it asks for.
type batchPartRecorder struct {
	types.WriteFS

	mu    sync.Mutex
	parts [][]types.BatchFile
}

func (fsys *batchPartRecorder) BatchCreate(files []types.BatchFile) error {
	fsys.mu.Lock()
	defer fsys.mu.Unlock()
	fsys.parts = append(fsys.parts, files)
	return nil
}

func (fsys *batchPartRecorder) recorded() [][]types.BatchFile {
	fsys.mu.Lock()
	defer fsys.mu.Unlock()
	return fsys.parts
}

// TestNestFSBatchCreateAsksForTheSameModeAsTheFallback pins the mode a nest
// hands a mounted file system for each file of a part. A batch file that names
// no mode is asked for 0o600, the same default [BatchCreate] gives a file
// system that has no batch method of its own, and only the permission bits are
// forwarded, because that is all a mode a file system sets can carry. Handing a
// file system that answers [types.BatchCreateFS] itself a zero Perm instead
// would leave the mode to its own choice, which is not the choice the same
// batch makes anywhere else. The chain here is a nest whose mount is another
// nest over a base that answers the batch call, so the mode is read after it
// has been rewritten once and handed on a second time.
func TestNestFSBatchCreateAsksForTheSameModeAsTheFallback(t *testing.T) {
	t.Parallel()
	rec := &batchPartRecorder{WriteFS: mustBaseFS(t, "memory://")}
	inner := WrapNestFS(t.Context(), rec)
	outer, err := NewFSBuilder("memory://").MountFS("m", inner).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, outer))

	ufsTesting.Must(t, ops.BatchCreate(outer,
		types.BatchFile{Name: "m/plain.txt", Data: []byte("plain")},
		types.BatchFile{Name: "m/mode.txt", Data: []byte("mode"), Perm: 0o644},
		types.BatchFile{Name: "m/bits.txt", Data: []byte("bits"), Perm: fs.ModeSetuid | 0o600},
	))

	parts := rec.recorded()
	if len(parts) != 1 {
		t.Fatalf("the base file system was asked to write %d batches, want 1", len(parts))
	}
	want := map[string]fs.FileMode{
		"plain.txt": 0o600,
		"mode.txt":  0o644,
		"bits.txt":  0o600,
	}
	if len(parts[0]) != len(want) {
		t.Fatalf("the base file system was asked to write %d files, want %d", len(parts[0]), len(want))
	}
	for _, file := range parts[0] {
		perm, ok := want[file.Name]
		if !ok {
			t.Errorf("the base file system was asked to write %q, want only the mount names", file.Name)
			continue
		}
		if file.Perm != perm {
			t.Errorf("BatchCreate asked mode %v for %q, want %v", file.Perm, file.Name, perm)
		}
	}
}

// errChunkStopped is what a stopped write reports. It says nothing about the
// file system behind the one that stopped it.
var errChunkStopped = errors.New("write stopped partway through")

// chunkStopFS is a file system that takes the whole part of a batch a nest
// brings it and stops the write of one named file partway through its bytes.
// parts records the parts it was asked for, so a test can read what one call
// for one file system held.
type chunkStopFS struct {
	types.WriteFS

	// name is the file whose write stops, as this file system sees it.
	name string
	// keep is how many bytes of that write go through before the refusal.
	keep int

	parts [][]types.BatchFile
}

var _ types.BatchCreateFS = (*chunkStopFS)(nil)

// BatchCreate writes the part it is given to the file system below one file at a
// time, which is where the stop of a write lands.
func (fsys *chunkStopFS) BatchCreate(files []types.BatchFile) error {
	fsys.parts = append(fsys.parts, slices.Clone(files))
	return polyfills.BatchCreate(chunkStopView{WriteFS: fsys.WriteFS, name: fsys.name, keep: fsys.keep}, files)
}

// chunkStopView is [chunkStopFS] without its own batch write, so that the part
// goes down one file at a time, and with a handle that stops for one name.
type chunkStopView struct {
	types.WriteFS

	name string
	keep int
}

// Create hands out a handle that refuses bytes past keep when name is the file
// this file system was told to stop.
func (fsys chunkStopView) Create(name string) (types.File, error) {
	f, err := fsys.WriteFS.Create(name)
	if err != nil {
		return nil, err
	}
	if name != fsys.name {
		return f, nil
	}
	return &chunkStopFile{File: f, name: name, keep: fsys.keep}, nil
}

// chunkStopFile is a file handle that lets keep bytes of a write through and
// refuses the rest of it, which leaves the file holding what it was given.
type chunkStopFile struct {
	types.File

	name    string
	keep    int
	written int
}

// Write puts the part of p that still fits and reports the rest as a failure.
func (f *chunkStopFile) Write(p []byte) (int, error) {
	if f.written >= f.keep {
		return 0, &fs.PathError{Op: "write", Path: f.name, Err: errChunkStopped}
	}
	if room := f.keep - f.written; len(p) > room {
		p = p[:room]
	}
	n, err := f.File.Write(p)
	f.written += n
	if err != nil {
		return n, err
	}
	return n, &fs.PathError{Op: "write", Path: f.name, Err: errChunkStopped}
}

// TestNestFSBatchCreateStoppedPartWayThroughAMountWrite checks a nest against a
// mount whose own write stops partway through a file: the failure comes back
// naming the caller's path of that name, the mount holds the file as far as its
// write got and nothing after it in the same part, and the part written before
// it stays written. The nest writes one part per file system, so one stopped
// write stops that file system alone.
func TestNestFSBatchCreateStoppedPartWayThroughAMountWrite(t *testing.T) {
	t.Parallel()
	const stoppedContent = "a whole lot of content"
	const kept = 3
	stopper := &chunkStopFS{
		WriteFS: mustBaseFS(t, "memory://chunk-stop"),
		name:    "deep/a.txt",
		keep:    kept,
	}
	fsys, err := NewFSBuilder("memory://").MountFS("loc", stopper).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	err = ops.BatchCreate(fsys,
		types.BatchFile{Name: "base.txt", Data: []byte("base")},
		types.BatchFile{Name: "loc/deep/a.txt", Data: []byte(stoppedContent)},
		types.BatchFile{Name: "loc/deep/b.txt", Data: []byte("b")},
		types.BatchFile{Name: "after.txt", Data: []byte("after")},
	)
	if !errors.Is(err, errChunkStopped) {
		t.Fatalf("BatchCreate() = %v, want the stopped write to be reported", err)
	}
	var pathErr *fs.PathError
	if !errors.As(err, &pathErr) {
		t.Fatalf("BatchCreate() = %v, want an *fs.PathError", err)
	}
	if pathErr.Path != "loc/deep/a.txt" {
		t.Errorf("BatchCreate() reported the path %q, want the caller's name of the file whose write stopped", pathErr.Path)
	}

	if len(stopper.parts) != 1 || len(stopper.parts[0]) != 2 {
		t.Fatalf("the mount was asked for %v, want one part holding both of its names", stopper.parts)
	}
	if stopper.parts[0][0].Name != "deep/a.txt" || stopper.parts[0][1].Name != "deep/b.txt" {
		t.Errorf("the mount was asked to write %v, want deep/a.txt then deep/b.txt", stopper.parts[0])
	}
	assertFileContent(t, fsys, "loc/deep/a.txt", stoppedContent[:kept])
	if _, err := fsys.Stat("loc/deep/b.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Stat(loc/deep/b.txt) = %v, want the name after the stopped write left unwritten", err)
	}
	for _, name := range []string{"base.txt", "after.txt"} {
		assertFileContent(t, fsys, name, strings.TrimSuffix(name, ".txt"))
	}
}
