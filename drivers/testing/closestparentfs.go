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

package testing

import (
	"errors"
	"io/fs"
	"path"
	"testing"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// closestParentDir is the directory the seeded cases work in, so that the names
// they use do not collide with another suite's fixtures.
const closestParentDir = "p"

// closestParentTree is the content each ClosestParentFS case starts from. Every
// directory holds a file, so that it also exists on bucket-backed file systems.
var closestParentTree = map[string]string{
	closestParentDir + "/file.txt":          "at the top",
	closestParentDir + "/dir/file.txt":      "in a directory",
	closestParentDir + "/dir/deep/file.txt": "one level deeper",
}

// closestParentDirs are the directories closestParentTree needs that its files do
// not create on their own.
var closestParentDirs = []string{closestParentDir + "/dir/deep"}

// closestParentAnswerCases are names to ask about, with the node the interface
// owes for each. A name of the tree answers itself, because name is part of the
// search, and a name with missing levels answers the deepest node that is there,
// because a missing level moves the answer up rather than ending the call.
var closestParentAnswerCases = []struct {
	name       string
	wantParent string
	wantIsDir  bool
}{
	{name: closestParentDir, wantParent: closestParentDir, wantIsDir: true},
	{name: closestParentDir + "/file.txt", wantParent: closestParentDir + "/file.txt", wantIsDir: false},
	{name: closestParentDir + "/dir", wantParent: closestParentDir + "/dir", wantIsDir: true},
	{name: closestParentDir + "/dir/deep/file.txt", wantParent: closestParentDir + "/dir/deep/file.txt", wantIsDir: false},
	{name: closestParentDir + "/missing", wantParent: closestParentDir, wantIsDir: true},
	{name: closestParentDir + "/dir/missing/deeper", wantParent: closestParentDir + "/dir", wantIsDir: true},
	{name: closestParentDir + "/dir/deep/missing.txt", wantParent: closestParentDir + "/dir/deep", wantIsDir: true},
	{name: "missing/deeper", wantParent: pathutil.CwdPath, wantIsDir: true},
}

// closestParentConflictCases are names that run into a regular file on the way
// down, where the search needed a directory, each with the file it runs into.
var closestParentConflictCases = []struct {
	name string
	file string
}{
	{name: closestParentDir + "/file.txt/below", file: closestParentDir + "/file.txt"},
	{name: closestParentDir + "/file.txt/below/deeper", file: closestParentDir + "/file.txt"},
	{name: closestParentDir + "/dir/file.txt/below", file: closestParentDir + "/dir/file.txt"},
}

// closestParentSeededFS is the set of interfaces the seeded cases need: they build
// closestParentTree with MkdirAll and Create, ask ClosestParent about it, and read
// the answers back through Stat and ReadDir.
type closestParentSeededFS interface {
	types.ClosestParentFS
	types.MkdirAllFS
	types.CreateFileFS
	fs.StatFS
	fs.ReadDirFS
}

// closestParentRefusedFS is the set of interfaces the two cases that seed nothing
// need: the names refused and the closed file system, where the error is the whole
// assertion.
type closestParentRefusedFS interface {
	types.SimpleFS
	types.ClosestParentFS
}

// statOnlyFS keeps [fs.StatFS] of the file system it wraps and nothing else, which
// leaves out [types.ClosestParentFS] and so leaves [polyfills.ClosestParent] no
// way to answer but by walking the levels.
type statOnlyFS struct {
	fs.StatFS
}

// closestParentFS runs the [types.ClosestParentFS] conformance suite, and skips
// everything when the file system does not answer that interface, which
// [types.WriteFS] does not ask for.
//
// The method only reads, so [Args.Bucket] does not matter to it: whether the file
// system keeps explicit directories or not, the same nodes are there and the same
// ones are missing. [Args.ReadOnly] matters to the cases that need a tree to ask
// questions about: a read-only file system cannot be given one through itself, so
// those cases report themselves as skipped rather than quietly passing.
//
// What is out of reach for these fixtures is named here rather than skipped
// quietly:
//
//   - A file system that puts directories in the tree itself, as a nest of mounts
//     does, is judged on those where that code is judged: a plain fixture has no
//     mount to answer for, and the clause is about a directory the file system
//     holds while the file system below it holds no entry.
//   - Whether a name running into a regular file on the way down answers that file
//     or an error is left open, for the reason [chtimesConflictCases] gives: a
//     store keeping its nodes by full path cannot tell such a name from one that
//     is nowhere at all, while a kernel-backed file system reports the OS's
//     ENOTDIR. What is settled is that the answer is never a directory.
func closestParentFS(t *testing.T, args Args, createFSFunc func(t *testing.T) types.SimpleFS) {
	t.Run("ClosestParentFS", func(t *testing.T) {
		requireType[types.ClosestParentFS](t, args)
		t.Parallel()
		createRefusedFSFunc := requireFSTypeFunc[closestParentRefusedFS](t, createFSFunc)
		createSeededFSFunc := requireFSTypeFunc[closestParentSeededFS](t, createFSFunc)

		closestParentRefusedNames(t, createRefusedFSFunc)
		closestParentClosed(t, createRefusedFSFunc)
		closestParentAnswers(t, args, createSeededFSFunc)
		closestParentMissingLevels(t, args, createSeededFSFunc)
		closestParentBelowFile(t, args, createSeededFSFunc)
		closestParentAgreesWithWalk(t, args, createSeededFSFunc)
		closestParentAgreesWithListing(t, args, createSeededFSFunc)
		closestParentStable(t, args, createSeededFSFunc)
	})
}

// closestParentAnswers requires the answer for each name of closestParentAnswerCases
// to be the node it names, and to be a node the file system itself reports.
func closestParentAnswers(t *testing.T, args Args, createFSFunc func(t *testing.T) closestParentSeededFS) {
	t.Run("ClosestParentAnswers", func(t *testing.T) {
		t.Parallel()
		if args.ReadOnly {
			t.Skip("the file system is declared read-only, so this case cannot create the tree it answers about")
		}
		for _, tc := range closestParentAnswerCases {
			t.Run(pathLabel(tc.name), func(t *testing.T) {
				t.Parallel()
				fsys := newClosestParentFS(t, createFSFunc)
				assertClosestParent(t, fsys, tc.name, tc.wantParent, tc.wantIsDir)
			})
		}
	})
}

// closestParentMissingLevels requires a name whose levels are missing to answer
// without an error, which is what separates an answer about the tree from a file
// system that cannot look anything up, and requires the answer to sit directly
// above the levels that are missing: every level between name and the answer has
// to be missing too, or the search stopped too early.
func closestParentMissingLevels(t *testing.T, args Args, createFSFunc func(t *testing.T) closestParentSeededFS) {
	t.Run("ClosestParentMissingLevels", func(t *testing.T) {
		t.Parallel()
		if args.ReadOnly {
			t.Skip("the file system is declared read-only, so this case cannot create the tree it answers about")
		}
		for _, tc := range closestParentAnswerCases {
			if tc.name == tc.wantParent {
				continue
			}
			t.Run(pathLabel(tc.name), func(t *testing.T) {
				t.Parallel()
				fsys := newClosestParentFS(t, createFSFunc)
				parent, isDir, err := fsys.ClosestParent(tc.name)
				if err != nil {
					t.Errorf("ClosestParent(%q) = %v, want an answer and no error: an error means the file system cannot answer at all, not that %q is missing", tc.name, err, tc.name)
					return
				}
				assertClosestParentAnswer(t, tc.name, parent, isDir, tc.wantParent, tc.wantIsDir)
				for level := tc.name; level != parent && !pathutil.IsCwd(level); level = path.Dir(level) {
					if info, statErr := fsys.Stat(level); statErr == nil {
						t.Errorf("Stat(%q) = %s, want it missing: ClosestParent(%q) answered %q, above a node that is there", level, info.Name(), tc.name, parent)
					}
				}
			})
		}
	})
}

// closestParentBelowFile requires a name running into a regular file on the way
// down to be refused or answered with that file and a false isDir. It is never a
// directory: the closest node that exists above such a name is the file it runs
// into, and answering a directory would be answering past it.
func closestParentBelowFile(t *testing.T, args Args, createFSFunc func(t *testing.T) closestParentSeededFS) {
	t.Run("ClosestParentBelowFile", func(t *testing.T) {
		t.Parallel()
		if args.ReadOnly {
			t.Skip("the file system is declared read-only, so this case cannot create the tree it answers about")
		}
		for _, tc := range closestParentConflictCases {
			t.Run(pathLabel(tc.name), func(t *testing.T) {
				t.Parallel()
				fsys := newClosestParentFS(t, createFSFunc)
				parent, isDir, err := fsys.ClosestParent(tc.name)
				if err != nil {
					return
				}
				assertClosestParentAnswer(t, tc.name, parent, isDir, tc.file, false)
			})
		}
	})
}

// closestParentAgreesWithWalk requires the answer given in one call to be the
// answer the same file system gives when it is asked level by level through Stat,
// which is what [polyfills.ClosestParent] does for a file system that answers the
// interface itself. A file system that reads its own tree faster than the walk can
// still owe the same node; only the number of lookups is its own.
func closestParentAgreesWithWalk(t *testing.T, args Args, createFSFunc func(t *testing.T) closestParentSeededFS) {
	t.Run("ClosestParentAgreesWithWalk", func(t *testing.T) {
		t.Parallel()
		if args.ReadOnly {
			t.Skip("the file system is declared read-only, so this case cannot create the tree it answers about")
		}
		fsys := newClosestParentFS(t, createFSFunc)
		for _, tc := range closestParentAnswerCases {
			t.Run(pathLabel(tc.name), func(t *testing.T) {
				t.Parallel()
				parent, isDir, err := fsys.ClosestParent(tc.name)
				if err != nil {
					t.Fatalf("ClosestParent(%q) = %v, want an answer", tc.name, err)
				}
				wantParent, wantIsDir, err := polyfills.ClosestParent(statOnlyFS{fsys}, tc.name)
				if err != nil {
					t.Fatalf("ClosestParent over %q answered level by level = %v, want an answer", tc.name, err)
				}
				assertClosestParentAnswer(t, tc.name, parent, isDir, wantParent, wantIsDir)
			})
		}
	})
}

// closestParentAgreesWithListing requires every name the file system lists in
// closestParentTree to answer itself, which is the same node [fs.WalkDir] walks:
// an answer naming anything else means the two disagree about what is there.
func closestParentAgreesWithListing(t *testing.T, args Args, createFSFunc func(t *testing.T) closestParentSeededFS) {
	t.Run("ClosestParentAgreesWithListing", func(t *testing.T) {
		t.Parallel()
		if args.ReadOnly {
			t.Skip("the file system is declared read-only, so this case cannot create the tree it answers about")
		}
		fsys := newClosestParentFS(t, createFSFunc)
		err := fs.WalkDir(fsys, closestParentDir, func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			t.Run(pathLabel(name), func(t *testing.T) {
				t.Parallel()
				assertClosestParent(t, fsys, name, name, entry.IsDir())
			})
			return nil
		})
		if err != nil {
			t.Fatalf("WalkDir(%q) = %v, want the listing of the seeded tree", closestParentDir, err)
		}
	})
}

// closestParentStable requires the same name to answer the same node twice, with
// nothing changed in between: the answer is what the tree holds, not what one
// lookup happened to find.
func closestParentStable(t *testing.T, args Args, createFSFunc func(t *testing.T) closestParentSeededFS) {
	t.Run("ClosestParentStable", func(t *testing.T) {
		t.Parallel()
		if args.ReadOnly {
			t.Skip("the file system is declared read-only, so this case cannot create the tree it answers about")
		}
		fsys := newClosestParentFS(t, createFSFunc)
		for _, name := range []string{closestParentDir + "/dir/file.txt", closestParentDir + "/dir/missing/deeper"} {
			t.Run(pathLabel(name), func(t *testing.T) {
				t.Parallel()
				first, firstIsDir, err := fsys.ClosestParent(name)
				if err != nil {
					t.Fatalf("ClosestParent(%q) = %v, want an answer", name, err)
				}
				second, secondIsDir, err := fsys.ClosestParent(name)
				if err != nil {
					t.Fatalf("ClosestParent(%q) the second time = %v, want an answer", name, err)
				}
				assertClosestParentAnswer(t, name, second, secondIsDir, first, firstIsDir)
			})
		}
	})
}

// closestParentRefusedNames requires every name that names no place, the root
// included, to be refused with an [*fs.PathError] for closestparent, which is what
// [pathutil.ValidateFileName] returns before a file system looks anything up. The
// root is the one name that is a valid path and still refused: it names a
// directory, so there is no closer node to answer for it.
func closestParentRefusedNames(t *testing.T, createFSFunc func(t *testing.T) closestParentRefusedFS) {
	t.Run("ClosestParentRefusedNames", func(t *testing.T) {
		t.Parallel()
		fsys := createFSFunc(t)
		t.Cleanup(ufsTesting.ValidateClose(t, fsys))

		for _, name := range append(invalidPaths, pathutil.CwdPath) {
			t.Run(pathLabel(name), func(t *testing.T) {
				t.Parallel()
				ufsTesting.AssertInvalidPathError(t, name, errorOfClosestParent(fsys, name), types.OpClosestParent)
			})
		}
	})
}

// closestParentClosed requires ClosestParent on a closed file system to report an
// error wrapping [fs.ErrClosed]: a closed file system has not lost the nodes it
// held, so answering with one of them would be answering about a tree the caller
// can no longer read.
func closestParentClosed(t *testing.T, createFSFunc func(t *testing.T) closestParentRefusedFS) {
	t.Run("ClosestParentClosed", func(t *testing.T) {
		t.Parallel()
		fsys := createFSFunc(t)
		if err := fsys.Close(); err != nil {
			t.Fatalf("Close() = %v, want nil", err)
		}
		_, _, err := fsys.ClosestParent(closestParentDir + "/dir/file.txt")
		if !errors.Is(err, fs.ErrClosed) {
			t.Errorf("ClosestParent() on a closed file system = %v, want an error wrapping %v", err, fs.ErrClosed)
		}
		var pathErr *fs.PathError
		if !errors.As(err, &pathErr) {
			t.Errorf("ClosestParent() on a closed file system = %T, want an *fs.PathError", err)
		}
	})
}

// errorOfClosestParent runs the call under test and answers only with its error,
// which is the shape the invalid-name cases assert on.
func errorOfClosestParent(fsys types.ClosestParentFS, name string) error {
	_, _, err := fsys.ClosestParent(name)
	return err
}

// newClosestParentFS returns a file system from createFS holding closestParentTree.
func newClosestParentFS[T closestParentSeededFS](t *testing.T, createFS func(*testing.T) T) T {
	t.Helper()
	fsys := createFS(t)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	mkdirForTest(t, fsys, closestParentDirs...)
	for name, content := range closestParentTree {
		WriteFile(t, fsys, name, content)
	}
	return fsys
}

// assertClosestParent checks what fsys answers for name against wantParent and
// wantIsDir, and checks that what it names really is a node of the file system: a
// valid name, one Stat answers, and one of the kind reported.
func assertClosestParent(t *testing.T, fsys closestParentSeededFS, name, wantParent string, wantIsDir bool) {
	t.Helper()
	parent, isDir, err := fsys.ClosestParent(name)
	if err != nil {
		t.Fatalf("ClosestParent(%q) = %v, want %q", name, err, wantParent)
	}
	assertClosestParentAnswer(t, name, parent, isDir, wantParent, wantIsDir)
	if !fs.ValidPath(parent) {
		t.Errorf("ClosestParent(%q) = %q, which is not a valid file name", name, parent)
	}
	info, err := fsys.Stat(parent)
	if err != nil {
		t.Errorf("Stat(%q) = %v, want the node ClosestParent(%q) reported to exist", parent, err, name)
		return
	}
	if info.IsDir() != isDir {
		t.Errorf("Stat(%q).IsDir() = %v, but ClosestParent(%q) reported isDir %v", parent, info.IsDir(), name, isDir)
	}
}

// assertClosestParentAnswer compares one answer against the wanted node.
func assertClosestParentAnswer(t *testing.T, name, parent string, isDir bool, wantParent string, wantIsDir bool) {
	t.Helper()
	if parent != wantParent || isDir != wantIsDir {
		t.Errorf("ClosestParent(%q) = %q, isDir %v, want %q, isDir %v", name, parent, isDir, wantParent, wantIsDir)
	}
}
