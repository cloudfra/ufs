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
	"sync/atomic"
	"testing"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// The nest answers [types.ClosestParentFS] itself instead of passing the call to
// the file system below it: the mount points and the mount parents it puts in the
// tree are directories here that the base holds no entry for. These tests pin the
// answers in both directions, the ones the base gives and the ones only the nest
// can give, and the levels a name is missing, which move the answer up rather
// than ending the call with an error.

// closestParentView is one file system held under the two types the checks need:
// the call under test, and [fs.StatFS], which is how the nest reports the mount
// points and the mount parents it puts in the tree, where [fs.FS] alone cannot
// open them.
type closestParentView struct {
	types.ClosestParentFS
	fs.StatFS
}

// closestParentViewOf returns the file system fsys under those two types.
func closestParentViewOf(tb testing.TB, fsys fs.FS) closestParentView {
	tb.Helper()
	cpFS, ok := fsys.(types.ClosestParentFS)
	if !ok {
		tb.Fatalf("%T does not implement types.ClosestParentFS", fsys)
	}
	statFS, ok := fsys.(fs.StatFS)
	if !ok {
		tb.Fatalf("%T does not implement fs.StatFS", fsys)
	}
	return closestParentView{ClosestParentFS: cpFS, StatFS: statFS}
}

// statOnlyFS keeps only [fs.StatFS] of the file system it wraps, which leaves out
// [types.ClosestParentFS] and so leaves [polyfills.ClosestParent] no way to answer
// but by walking the levels.
type statOnlyFS struct {
	fs.StatFS
}

// assertClosestParent checks what the nest answers for name, and checks that the
// parent it names really is a node of the file system: a valid name, one Stat
// answers, and one of the kind reported.
func assertClosestParent(tb testing.TB, fsys closestParentView, name, wantParent string, wantIsDir bool) {
	tb.Helper()
	parent, isDir, err := fsys.ClosestParent(name)
	if err != nil {
		tb.Fatalf("ClosestParent(%q) = %v, want %q", name, err, wantParent)
	}
	if parent != wantParent || isDir != wantIsDir {
		tb.Errorf("ClosestParent(%q) = %q, %v, want %q, %v", name, parent, isDir, wantParent, wantIsDir)
	}
	if !fs.ValidPath(parent) {
		tb.Errorf("ClosestParent(%q) = %q, which is not a valid file name", name, parent)
	}
	info, err := fsys.Stat(parent)
	if err != nil {
		tb.Errorf("Stat(%q) = %v, want the parent ClosestParent(%q) reported to exist", parent, err, name)
		return
	}
	if info.IsDir() != isDir {
		tb.Errorf("Stat(%q).IsDir() = %v, but ClosestParent(%q) reported isDir %v", parent, info.IsDir(), name, isDir)
	}
}

// assertClosestParentWalks checks that the answer given in one call is the answer
// the same file system gives level by level, name's missing levels and all, and
// that a name with missing levels answers without an error.
func assertClosestParentWalks(tb testing.TB, fsys closestParentView, name string) {
	tb.Helper()
	parent, isDir, err := fsys.ClosestParent(name)
	if err != nil {
		tb.Fatalf("ClosestParent(%q) = %v, want an answer and no error for a name with missing levels", name, err)
	}
	wantParent, wantIsDir, err := polyfills.ClosestParent(statOnlyFS{fsys.StatFS}, name)
	if err != nil {
		tb.Fatalf("ClosestParent over %q walked level by level = %v, want an answer", name, err)
	}
	if parent != wantParent || isDir != wantIsDir {
		tb.Errorf("ClosestParent(%q) = %q, %v, but the same file system walked level by level answers %q, %v", name, parent, isDir, wantParent, wantIsDir)
	}
}

// countingClosestParentFS counts the ClosestParent calls made to the file system
// it wraps, which is how a test tells one search handed to the file system below
// from a walk of the levels above it.
type countingClosestParentFS struct {
	types.WriteFS
	calls atomic.Int64
}

// ClosestParent answers the question of the file system below and counts the ask.
func (fsys *countingClosestParentFS) ClosestParent(name string) (string, bool, error) {
	fsys.calls.Add(1)
	return polyfills.ClosestParent(fsys.WriteFS, name)
}

// TestNestFSClosestParentBase answers a nest whose tree is wholly in the base file
// system: name itself wins when it exists, and otherwise the deepest level that
// does, which is what the file system below answers.
func TestNestFSClosestParentBase(t *testing.T) {
	t.Parallel()
	base := mustNestFS(t, "memory://")
	fsys := closestParentViewOf(t, base)
	writeTestFile(t, base, "dir/inner.txt", []byte("inner"))
	writeTestFile(t, base, "dir/deep/keep/file.txt", []byte("deep"))
	writeTestFile(t, base, "top.txt", []byte("top"))

	assertClosestParent(t, fsys, "top.txt", "top.txt", false)
	assertClosestParent(t, fsys, "dir", "dir", true)
	assertClosestParent(t, fsys, "dir/inner.txt", "dir/inner.txt", false)
	assertClosestParent(t, fsys, "dir/deep/keep/file.txt/under", "dir/deep/keep/file.txt", false)
	assertClosestParent(t, fsys, "dir/deep/missing/deeper", "dir/deep", true)
	assertClosestParent(t, fsys, "missing/deep/thing", ".", true)

	for _, name := range []string{"dir/inner.txt", "dir/deep/keep/file.txt/under", "dir/missing/deeper", "missing/deep/thing", "top.txt/x"} {
		assertClosestParentWalks(t, fsys, name)
	}
}

// TestNestFSClosestParentThroughMount answers a name a mount holds: the search
// goes into the mount and carries the mount point in front of the answer, so a
// name below a directory the mount does not have answers the deepest directory it
// does have.
func TestNestFSClosestParentThroughMount(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "m/x/y/f.txt", []byte("mounted"))
	writeTestFile(t, fsys, "base.txt", []byte("base"))

	view := closestParentViewOf(t, fsys)
	assertClosestParent(t, view, "m/x/y/f.txt", "m/x/y/f.txt", false)
	assertClosestParent(t, view, "m/x/y/missing/deeper", "m/x/y", true)
	assertClosestParent(t, view, "m/missing", "m", true)
	assertClosestParent(t, view, "m", "m", true)

	for _, name := range []string{"m/x/y/f.txt/deeper", "m/x/missing/deeper", "m/missing", "base.txt/x"} {
		assertClosestParentWalks(t, view, name)
	}
}

// TestNestFSClosestParentMountParent answers names in a directory the nest puts in
// the tree only because a mount lives below it: the mount parent is the answer,
// where the file system below the nest would answer a shallower node.
func TestNestFSClosestParentMountParent(t *testing.T) {
	t.Parallel()
	base := makeNestFS(t.Context(), mustBaseFS(t, "memory://"))
	if err := base.addMount("a/b/c", makeNestFS(t.Context(), mustBaseFS(t, "memory://"))); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, base, "a/b/c/file.txt", []byte("mounted deep"))

	fsys := closestParentViewOf(t, base)
	assertClosestParent(t, fsys, "a/b/c/file.txt", "a/b/c/file.txt", false)
	assertClosestParent(t, fsys, "a/b/c/missing/deeper", "a/b/c", true)
	assertClosestParent(t, fsys, "a/b/next/deeper", "a/b", true)
	assertClosestParent(t, fsys, "a/other", "a", true)
	assertClosestParent(t, fsys, "nothere/deeper", ".", true)

	for _, name := range []string{"a/b/c/missing/deeper", "a/b/next/deeper", "a/other", "nothere/deeper"} {
		assertClosestParentWalks(t, fsys, name)
	}
}

// TestNestFSClosestParentMountBelowFile answers names below a name the base holds
// as a file and a mount reaches below: what Stat reports is what the answer is, so
// the file is the answer for a name beside the mount rather than a directory the
// mount would need.
func TestNestFSClosestParentMountBelowFile(t *testing.T) {
	t.Parallel()
	base := makeNestFS(t.Context(), mustBaseFS(t, "memory://"))
	writeTestFile(t, base, "a", []byte("a file the mount reaches below"))
	if err := base.addMount("a/b/c", makeNestFS(t.Context(), mustBaseFS(t, "memory://"))); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, base, "a/b/c/file.txt", []byte("mounted deep"))

	fsys := closestParentViewOf(t, base)
	assertClosestParent(t, fsys, "a/zz/deeper", "a", false)
	assertClosestParent(t, fsys, "a/b/c/missing", "a/b/c", true)

	for _, name := range []string{"a/zz/deeper", "a/b/c/missing"} {
		assertClosestParentWalks(t, fsys, name)
	}
}

// TestNestFSClosestParentMountHidesBase asks for a name the base keeps below a
// mount point: the mount covers it, so the search looks inside the mount and never
// answers a directory only the base holds.
func TestNestFSClosestParentMountHidesBase(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ufsTesting.Must(t, osutil.MkdirAll(filepath.Join(dir, "m")))
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "m", "baseonly"), []byte("below the mount")))

	fsys, err := NewFSBuilder(dir).MountFS("m", mustBaseFS(t, "memory://")).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	view := closestParentViewOf(t, fsys)
	assertClosestParent(t, view, "m/baseonly/deeper", "m", true)
	assertClosestParent(t, view, "m/baseonly", "m", true)
	assertClosestParent(t, view, "kept/under", ".", true)
}

// TestNestFSClosestParentArchive answers a name inside the content directory of an
// archive: that directory is a directory of the nest, so the search settles inside
// it and answers it once its own root is the closest node.
func TestNestFSClosestParentArchive(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "data.zip"), makeTestZip(t, "inside")))

	base := mustNestFS(t, dir)
	fsys := closestParentViewOf(t, base)
	assertClosestParent(t, fsys, "data.zip", "data.zip", false)
	assertClosestParent(t, fsys, "data.zip.d", "data.zip.d", true)
	assertClosestParent(t, fsys, "data.zip.d/in.txt", "data.zip.d/in.txt", false)
	assertClosestParent(t, fsys, "data.zip.d/missing/deeper", "data.zip.d", true)
	assertClosestParent(t, fsys, "nothere.zip.d/deeper", ".", true)
}

// TestNestFSClosestParentAsksOnce hands the search over in a single call: below a
// mount the file system holding the name answers the whole name, and with no mount
// involved the base answers it, so neither is asked level by level however many
// levels the name has.
func TestNestFSClosestParentAsksOnce(t *testing.T) {
	t.Parallel()
	mounted := &countingClosestParentFS{WriteFS: mustBaseFS(t, "memory://")}
	writeTestFile(t, mounted, "x/file.txt", []byte("mounted"))
	bottom := &countingClosestParentFS{WriteFS: mustBaseFS(t, "memory://")}
	writeTestFile(t, bottom, "top/file.txt", []byte("base"))

	base := makeNestFS(t.Context(), bottom)
	if err := base.addMount("m", makeNestFS(t.Context(), mounted)); err != nil {
		t.Fatal(err)
	}

	assertClosestParent(t, closestParentViewOf(t, base), "m/x/missing/deeper", "m/x", true)
	if got := mounted.calls.Load(); got != 1 {
		t.Errorf("the file system below the mount answered %d times, want one call that settles the whole name", got)
	}
	if got := bottom.calls.Load(); got != 0 {
		t.Errorf("the base answered %d times for a name the mount holds, want it left out", got)
	}

	assertClosestParent(t, closestParentViewOf(t, base), "top/missing/deeper", "top", true)
	if got := bottom.calls.Load(); got != 1 {
		t.Errorf("the base answered %d times for a name no mount holds, want one call that settles the whole name", got)
	}
}

// TestNestFSClosestParentInvalidName refuses the names that name no place in the
// file system, the root included, without asking the file system below about them.
func TestNestFSClosestParentInvalidName(t *testing.T) {
	t.Parallel()
	inner := &countingClosestParentFS{WriteFS: mustBaseFS(t, "memory://")}
	fsys := makeNestFS(t.Context(), mustBaseFS(t, "memory://"))
	if err := fsys.addMount("m", makeNestFS(t.Context(), inner)); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{
		pathutil.CwdPath,
		"",
		"/",
		"/m/x",
		"m/../x",
		"m//x",
		"./m",
		"m/x/.",
		"m/.",
	} {
		parent, isDir, err := fsys.ClosestParent(name)
		ufsTesting.AssertInvalidPathError(t, name, err, types.OpClosestParent)
		if !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("ClosestParent(%q) = %v, want an error wrapping fs.ErrInvalid", name, err)
		}
		if parent != "" || isDir {
			t.Errorf("ClosestParent(%q) = %q, %v, want no answer alongside the error", name, parent, isDir)
		}
	}
	if got := inner.calls.Load(); got != 0 {
		t.Errorf("the file system below answered %d times for names that name no place, want it left out", got)
	}
}

// TestNestFSClosestParentBelowFile answers a name below a file with that file: the
// closest node that exists is not a directory, and the false isDir says so.
func TestNestFSClosestParentBelowFile(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "top.txt", []byte("a file"))
	writeTestFile(t, fsys, "m/mounted.txt", []byte("mounted"))

	view := closestParentViewOf(t, fsys)
	assertClosestParent(t, view, "top.txt/under", "top.txt", false)
	assertClosestParent(t, view, "top.txt/under/deeper", "top.txt", false)
	assertClosestParent(t, view, "m/mounted.txt/under", "m/mounted.txt", false)
}

// TestNestFSClosestParentListed checks the answers against the listing of the same
// tree: every name the nest lists answers itself, and a name it does not list
// answers one of the names it does.
func TestNestFSClosestParentListed(t *testing.T) {
	t.Parallel()
	fsys, err := NewFSBuilder("memory://").
		MountFS("m", mustBaseFS(t, "memory://")).
		MountFS("a/b/c", mustBaseFS(t, "memory://")).
		Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	writeTestFile(t, fsys, "top/dir/file.txt", []byte("base"))
	writeTestFile(t, fsys, "m/here/file.txt", []byte("mounted"))
	writeTestFile(t, fsys, "a/b/c/deep/file.txt", []byte("two down"))

	view := closestParentViewOf(t, fsys)
	listed, err := ops.List(fsys, ".")
	ufsTesting.Must(t, err)
	for _, name := range listed {
		info, err := fsys.Stat(name)
		ufsTesting.Must(t, err)
		assertClosestParent(t, view, name, name, info.IsDir())
	}
	for _, name := range []string{"top/dir/missing/file.txt", "m/there/file.txt", "a/b/next/deeper", "nothere/at/all"} {
		parent, _, err := view.ClosestParent(name)
		ufsTesting.Must(t, err)
		if !slices.Contains(listed, parent) && parent != pathutil.CwdPath {
			t.Errorf("ClosestParent(%q) = %q, want one of the listed names %q", name, parent, listed)
		}
	}
}

// TestNestFSClosestParentStableAndClosed answers the same name twice with the same
// thing, and refuses after Close the way every other read of a closed nest does.
func TestNestFSClosestParentStableAndClosed(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory://?m=memory://")
	ufsTesting.Must(t, err)
	writeTestFile(t, fsys, "m/here/file.txt", []byte("mounted"))

	view := closestParentViewOf(t, fsys)
	first, firstIsDir, err := view.ClosestParent("m/here/missing/deeper")
	ufsTesting.Must(t, err)
	second, secondIsDir, err := view.ClosestParent("m/here/missing/deeper")
	ufsTesting.Must(t, err)
	if first != second || firstIsDir != secondIsDir {
		t.Errorf("ClosestParent answered %q, %v then %q, %v, want the same answer twice", first, firstIsDir, second, secondIsDir)
	}

	ufsTesting.Must(t, fsys.Close())
	if _, _, err := view.ClosestParent("m/here/missing"); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("ClosestParent after Close = %v, want an error wrapping fs.ErrClosed", err)
	}
}
