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
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// dirFileConflictPerm is the mode the suite asks for when it creates a node.
// Every file system in the suite is judged on what it refuses, not on the mode
// it settles on, so one mode for every call is enough.
const dirFileConflictPerm = fs.FileMode(0o755)

// dirFileConflictFlag is how the suite asks [types.OpenFileFS] for a writable
// handle, which is the open that would place a node at the name it is given.
// A read-only open of an existing file is not in question: it places nothing.
const dirFileConflictFlag = os.O_WRONLY | os.O_CREATE | os.O_TRUNC

// dirFileConflictCases are the names a conflicting call is made for, spelled
// against the tree newDirFileConflictFS builds, and the case each one is judged
// as: the root, a directory, the regular file under it, two names under that
// file, and two names whose parent and grandparent are missing. The answer
// tables below key their rows by the case name, so one name is one row.
var dirFileConflictCases = []struct {
	name string
	id   string
}{
	{pathutil.CwdPath, "on_root"},
	{"dir/sub", "on_dir"},
	{"dir/file", "on_file"},
	{"dir/file/x", "under_file"},
	{"dir/file/x/y", "deep_under_file"},
	{"missing/x", "missing_parent"},
	{"missing/x/y", "missing_grandparent"},
}

// dirFileConflictOutcome is what a call made for one of the suite's names has to
// do, settled by the answer tables rather than by each file system.
type dirFileConflictOutcome int

const (
	// mustRefuse is a call no file system may carry out.
	mustRefuse dirFileConflictOutcome = iota

	// mustCreateFile is a call that must succeed and leave a regular file at the
	// name it was given.
	mustCreateFile

	// mustCreateDir is a call that must succeed and leave a directory at the name
	// it was given.
	mustCreateDir

	// mustLeaveTree is a call that must succeed without placing anything new,
	// because the name it was given already holds what it asks for.
	mustLeaveTree

	// mustSucceed is a call that must not fail and may place whatever a file
	// system's own idea of a directory calls for. Only a file system with no
	// explicit directories ([Args.Bucket]) is asked for it.
	mustSucceed

	// mayRefuseOrPlaceFile is a call the contracts in drivers/types leave to the
	// file system: it either refuses, judged by the path and the error of the row
	// that decided it, or places a file at the name it was given.
	mayRefuseOrPlaceFile

	// mayRefuseOrLeaveTree is a call the contracts leave to the file system at a
	// name where a success has nothing to point at: the root of a file system
	// whose directories are a list of names, or the virtual directory its
	// MkdirAll answers with. A refusal is still judged by the row that decided it.
	mayRefuseOrLeaveTree
)

// dirFileConflictAnyParent is the path a refusal may report as the caller's own
// name or any parent of it, which is what a file system that walks the name one
// level at a time reports: the level that stopped it.
const dirFileConflictAnyParent = "*"

// dirFileConflictAnswer is what the suite asks of one call made for one name:
// what the call does, the name a refusal reports, and the sentinel that refusal
// wraps. An empty path asks for the name the caller spelled; a nil err asks only
// that the refusal be shaped like a refusal, which is what the local file system
// answers wherever the operating system reports an errno that no sentinel covers,
// such as ENOTDIR and EISDIR (issue #548).
type dirFileConflictAnswer struct {
	outcome dirFileConflictOutcome
	path    string
	err     error
}

// dirFileConflictAnswers settles what each call in the suite has to answer, by
// mode: what the call does, the name a refusal reports, and the sentinel that
// refusal wraps. The [Args.Bucket] false rows are the answers measured from a
// local file system, which is what every file system with real directories is
// asked to match as close as it can. Three kinds of row are deliberately looser
// than the reference:
//
//   - Where the local file system answers with an errno no sentinel covers,
//     ENOTDIR and EISDIR, the row names no error, because inventing one is what
//     issue #548 is for.
//   - Where a file system that walks the name one level at a time reports the
//     level that stopped it instead of the caller's name, the row takes either,
//     spelled dirFileConflictAnyParent.
//   - Where the contracts in drivers/types leave the call to the file system, as
//     placing a name whose parent is missing, the row settles the refusal, not
//     the choice.
//
// The [Args.Bucket] true rows ask much less, because in a bucket a name that is
// also a prefix of other names is in nobody's way. What stays fixed there is what
// the shared check in drivers/polyfills answers, since that half of the answer is
// not the file system's own.
var dirFileConflictAnswers = map[bool]map[string]map[string]dirFileConflictAnswer{
	false: {
		"create": {
			"on_root":             {outcome: mustRefuse, path: "."},
			"on_dir":              {outcome: mustRefuse, path: "dir/sub"},
			"on_file":             {outcome: mustCreateFile},
			"under_file":          {outcome: mustRefuse, path: "dir/file/x"},
			"deep_under_file":     {outcome: mustRefuse, path: "dir/file/x/y"},
			"missing_parent":      {outcome: mayRefuseOrPlaceFile, path: "missing/x", err: fs.ErrNotExist},
			"missing_grandparent": {outcome: mayRefuseOrPlaceFile, path: "missing/x/y", err: fs.ErrNotExist},
		},
		"emulated_create": {
			"on_root":             {outcome: mustRefuse, path: ".", err: fs.ErrInvalid},
			"on_dir":              {outcome: mustRefuse, path: "dir/sub", err: fs.ErrInvalid},
			"on_file":             {outcome: mustCreateFile},
			"under_file":          {outcome: mustRefuse, path: "dir/file/x", err: fs.ErrExist},
			"deep_under_file":     {outcome: mustRefuse, path: "dir/file/x/y", err: fs.ErrExist},
			"missing_parent":      {outcome: mayRefuseOrPlaceFile, path: "missing/x", err: fs.ErrNotExist},
			"missing_grandparent": {outcome: mayRefuseOrPlaceFile, path: "missing/x/y", err: fs.ErrNotExist},
		},
		"open_file": {
			"on_root":             {outcome: mustRefuse, path: "."},
			"on_dir":              {outcome: mustRefuse, path: "dir/sub"},
			"on_file":             {outcome: mustCreateFile},
			"under_file":          {outcome: mustRefuse, path: "dir/file/x"},
			"deep_under_file":     {outcome: mustRefuse, path: "dir/file/x/y"},
			"missing_parent":      {outcome: mayRefuseOrPlaceFile, path: "missing/x", err: fs.ErrNotExist},
			"missing_grandparent": {outcome: mayRefuseOrPlaceFile, path: "missing/x/y", err: fs.ErrNotExist},
		},
		"emulated_open_file": {
			"on_root":             {outcome: mustRefuse, path: ".", err: fs.ErrInvalid},
			"on_dir":              {outcome: mustRefuse, path: "dir/sub", err: fs.ErrInvalid},
			"on_file":             {outcome: mustCreateFile},
			"under_file":          {outcome: mustRefuse, path: "dir/file/x"},
			"deep_under_file":     {outcome: mustRefuse, path: "dir/file/x/y"},
			"missing_parent":      {outcome: mayRefuseOrPlaceFile, path: "missing/x", err: fs.ErrNotExist},
			"missing_grandparent": {outcome: mayRefuseOrPlaceFile, path: "missing/x/y", err: fs.ErrNotExist},
		},
		"mkdir": {
			"on_root":         {outcome: mustLeaveTree},
			"on_dir":          {outcome: mustLeaveTree},
			"on_file":         {outcome: mustRefuse, path: "dir/file", err: fs.ErrExist},
			"under_file":      {outcome: mustRefuse, path: "dir/file/x", err: fs.ErrExist},
			"deep_under_file": {outcome: mustRefuse, path: "dir/file/x/y", err: fs.ErrExist},
			// Asked for a refusal, unlike the same names under create:
			// [types.MkdirFS] promises a missing parent is an error and not a
			// level to create, so there is no answer left for a driver.
			"missing_parent":      {outcome: mustRefuse, path: "missing/x", err: fs.ErrNotExist},
			"missing_grandparent": {outcome: mustRefuse, path: "missing/x/y", err: fs.ErrNotExist},
		},
		"emulated_mkdir": {
			"on_root":             {outcome: mustLeaveTree},
			"on_dir":              {outcome: mustLeaveTree},
			"on_file":             {outcome: mustRefuse, path: "dir/file", err: fs.ErrExist},
			"under_file":          {outcome: mustRefuse, path: "dir/file/x", err: fs.ErrExist},
			"deep_under_file":     {outcome: mustRefuse, path: "dir/file/x/y", err: fs.ErrExist},
			"missing_parent":      {outcome: mustRefuse, path: "missing/x", err: fs.ErrNotExist},
			"missing_grandparent": {outcome: mustRefuse, path: "missing/x/y", err: fs.ErrNotExist},
		},
		"mkdir_all": {
			"on_root":             {outcome: mustLeaveTree},
			"on_dir":              {outcome: mustLeaveTree},
			"on_file":             {outcome: mustRefuse, path: "dir/file", err: fs.ErrExist},
			"under_file":          {outcome: mustRefuse, path: dirFileConflictAnyParent},
			"deep_under_file":     {outcome: mustRefuse, path: dirFileConflictAnyParent},
			"missing_parent":      {outcome: mustCreateDir},
			"missing_grandparent": {outcome: mustCreateDir},
		},
		"emulated_mkdir_all": {
			"on_root":             {outcome: mustLeaveTree},
			"on_dir":              {outcome: mustLeaveTree},
			"on_file":             {outcome: mustRefuse, path: "dir/file", err: fs.ErrExist},
			"under_file":          {outcome: mustRefuse, path: dirFileConflictAnyParent},
			"deep_under_file":     {outcome: mustRefuse, path: dirFileConflictAnyParent},
			"missing_parent":      {outcome: mustCreateDir},
			"missing_grandparent": {outcome: mustCreateDir},
		},
	},
	true: {
		"create": {
			"on_root":             {outcome: mayRefuseOrLeaveTree, path: "."},
			"on_dir":              {outcome: mayRefuseOrPlaceFile, path: "dir/sub"},
			"on_file":             {outcome: mustCreateFile},
			"under_file":          {outcome: mayRefuseOrPlaceFile, path: "dir/file/x"},
			"deep_under_file":     {outcome: mayRefuseOrPlaceFile, path: "dir/file/x/y"},
			"missing_parent":      {outcome: mayRefuseOrPlaceFile, path: "missing/x", err: fs.ErrNotExist},
			"missing_grandparent": {outcome: mayRefuseOrPlaceFile, path: "missing/x/y", err: fs.ErrNotExist},
		},
		"emulated_create": {
			"on_root":             {outcome: mustRefuse, path: ".", err: fs.ErrInvalid},
			"on_dir":              {outcome: mustRefuse, path: "dir/sub", err: fs.ErrInvalid},
			"on_file":             {outcome: mustCreateFile},
			"under_file":          {outcome: mustRefuse, path: "dir/file/x", err: fs.ErrExist},
			"deep_under_file":     {outcome: mustRefuse, path: "dir/file/x/y", err: fs.ErrExist},
			"missing_parent":      {outcome: mayRefuseOrPlaceFile, path: "missing/x", err: fs.ErrNotExist},
			"missing_grandparent": {outcome: mayRefuseOrPlaceFile, path: "missing/x/y", err: fs.ErrNotExist},
		},
		"open_file": {
			"on_root":             {outcome: mayRefuseOrLeaveTree, path: "."},
			"on_dir":              {outcome: mayRefuseOrPlaceFile, path: "dir/sub"},
			"on_file":             {outcome: mustCreateFile},
			"under_file":          {outcome: mayRefuseOrPlaceFile, path: "dir/file/x"},
			"deep_under_file":     {outcome: mayRefuseOrPlaceFile, path: "dir/file/x/y"},
			"missing_parent":      {outcome: mayRefuseOrPlaceFile, path: "missing/x", err: fs.ErrNotExist},
			"missing_grandparent": {outcome: mayRefuseOrPlaceFile, path: "missing/x/y", err: fs.ErrNotExist},
		},
		"emulated_open_file": {
			"on_root":             {outcome: mustRefuse, path: ".", err: fs.ErrInvalid},
			"on_dir":              {outcome: mustRefuse, path: "dir/sub", err: fs.ErrInvalid},
			"on_file":             {outcome: mustCreateFile},
			"under_file":          {outcome: mayRefuseOrPlaceFile, path: "dir/file/x"},
			"deep_under_file":     {outcome: mayRefuseOrPlaceFile, path: "dir/file/x/y"},
			"missing_parent":      {outcome: mayRefuseOrPlaceFile, path: "missing/x", err: fs.ErrNotExist},
			"missing_grandparent": {outcome: mayRefuseOrPlaceFile, path: "missing/x/y", err: fs.ErrNotExist},
		},
		"mkdir": {
			"on_root":             {outcome: mustLeaveTree},
			"on_dir":              {outcome: mustLeaveTree},
			"on_file":             {outcome: mayRefuseOrPlaceFile, path: "dir/file", err: fs.ErrExist},
			"under_file":          {outcome: mustRefuse, path: "dir/file/x", err: fs.ErrExist},
			"deep_under_file":     {outcome: mustRefuse, path: "dir/file/x/y", err: fs.ErrExist},
			"missing_parent":      {outcome: mustRefuse, path: "missing/x", err: fs.ErrNotExist},
			"missing_grandparent": {outcome: mustRefuse, path: "missing/x/y", err: fs.ErrNotExist},
		},
		"emulated_mkdir": {
			"on_root":             {outcome: mustLeaveTree},
			"on_dir":              {outcome: mustLeaveTree},
			"on_file":             {outcome: mayRefuseOrPlaceFile, path: "dir/file", err: fs.ErrExist},
			"under_file":          {outcome: mustRefuse, path: "dir/file/x", err: fs.ErrExist},
			"deep_under_file":     {outcome: mustRefuse, path: "dir/file/x/y", err: fs.ErrExist},
			"missing_parent":      {outcome: mustRefuse, path: "missing/x", err: fs.ErrNotExist},
			"missing_grandparent": {outcome: mustRefuse, path: "missing/x/y", err: fs.ErrNotExist},
		},
		"mkdir_all": {
			"on_root":             {outcome: mustLeaveTree},
			"on_dir":              {outcome: mustLeaveTree},
			"on_file":             {outcome: mayRefuseOrPlaceFile, path: "dir/file", err: fs.ErrExist},
			"under_file":          {outcome: mayRefuseOrLeaveTree, path: dirFileConflictAnyParent},
			"deep_under_file":     {outcome: mayRefuseOrLeaveTree, path: dirFileConflictAnyParent},
			"missing_parent":      {outcome: mustSucceed},
			"missing_grandparent": {outcome: mustSucceed},
		},
		"emulated_mkdir_all": {
			"on_root":             {outcome: mustLeaveTree},
			"on_dir":              {outcome: mustLeaveTree},
			"on_file":             {outcome: mayRefuseOrPlaceFile, path: "dir/file", err: fs.ErrExist},
			"under_file":          {outcome: mayRefuseOrLeaveTree, path: dirFileConflictAnyParent},
			"deep_under_file":     {outcome: mayRefuseOrLeaveTree, path: dirFileConflictAnyParent},
			"missing_parent":      {outcome: mustSucceed},
			"missing_grandparent": {outcome: mustSucceed},
		},
	},
}

// dirFileConflictLeg is one way to place a node at a name. available reports
// whether the file system can be asked for the call at all, which is only a
// question for a call that leans on a capability a file system may not have; nil
// means every [types.WriteFS] can be asked. call makes the call and hands back
// the handle a successful file call opened, so that the suite can close it.
type dirFileConflictLeg struct {
	id        string
	need      string
	available func(fsys types.WriteFS) bool
	call      func(fsys types.WriteFS, name string) (io.Closer, error)
}

// dirFileConflictLegs are the four calls that place a node at a name, each made
// twice over: once through the file system's own method and once through the
// polyfill in drivers/polyfills that stands in when a file system has no method
// of its own, so that a file system leaning on the shared check is judged for
// leaning on it.
func dirFileConflictLegs() []dirFileConflictLeg {
	return []dirFileConflictLeg{
		{
			id: "create",
			call: func(fsys types.WriteFS, name string) (io.Closer, error) {
				return dirFileConflictHandle(fsys.Create(name))
			},
		},
		{
			id:   "emulated_create",
			need: "Create",
			available: func(fsys types.WriteFS) bool {
				_, ok := fsys.(types.OpenFileFS)
				return ok
			},
			call: func(fsys types.WriteFS, name string) (io.Closer, error) {
				openFS, _ := fsys.(types.OpenFileFS)
				return dirFileConflictHandle(polyfills.Create(hideCreateFS{openFS, fsys}, name))
			},
		},
		{
			id:   "open_file",
			need: "OpenFile",
			available: func(fsys types.WriteFS) bool {
				_, ok := fsys.(types.OpenFileFS)
				return ok
			},
			call: func(fsys types.WriteFS, name string) (io.Closer, error) {
				openFS, _ := fsys.(types.OpenFileFS)
				return dirFileConflictHandle(openFS.OpenFile(name, dirFileConflictFlag, dirFileConflictPerm))
			},
		},
		{
			id: "emulated_open_file",
			call: func(fsys types.WriteFS, name string) (io.Closer, error) {
				return dirFileConflictHandle(polyfills.OpenFile(hideOpenFileFS{fsys, fsys}, name, dirFileConflictFlag, dirFileConflictPerm))
			},
		},
		{
			id:   "mkdir",
			need: "Mkdir",
			available: func(fsys types.WriteFS) bool {
				_, ok := fsys.(types.MkdirFS)
				return ok
			},
			call: func(fsys types.WriteFS, name string) (io.Closer, error) {
				mkdirFS, _ := fsys.(types.MkdirFS)
				return nil, mkdirFS.Mkdir(name, dirFileConflictPerm)
			},
		},
		{
			id: "emulated_mkdir",
			call: func(fsys types.WriteFS, name string) (io.Closer, error) {
				return nil, polyfills.Mkdir(hideMkdirFS{fsys, fsys}, name, dirFileConflictPerm)
			},
		},
		{
			id: "mkdir_all",
			call: func(fsys types.WriteFS, name string) (io.Closer, error) {
				return nil, fsys.MkdirAll(name, dirFileConflictPerm)
			},
		},
		{
			id:   "emulated_mkdir_all",
			need: "Mkdir",
			available: func(fsys types.WriteFS) bool {
				_, ok := fsys.(types.MkdirFS)
				return ok
			},
			call: func(fsys types.WriteFS, name string) (io.Closer, error) {
				mkdirFS, _ := fsys.(types.MkdirFS)
				return nil, polyfills.MkdirAll(hideMkdirAllFS{mkdirFS, fsys}, name, dirFileConflictPerm)
			},
		},
	}
}

// dirFileConflictHandle keeps the handle a successful call opened, and nothing
// for a call that was refused: a refused call hands back a nil file, and a nil
// file in an interface is not a nil interface.
func dirFileConflictHandle(file types.File, err error) (io.Closer, error) {
	if err != nil {
		return nil, err
	}
	return file, nil
}

// The four types below show a file system as one optional capability and
// nothing else, so that the polyfill standing in for a capability the file
// system does hide is the one being asked. Each embeds the capability the
// polyfill falls back to, which carries Open with it, and names the file system
// it was built from in a field it does not embed, which is what keeps the file
// system's other capabilities out of the view's method set. Stat is forwarded
// by hand because the shared conflict check reads the tree through it.

// hideCreateFS is a file system with no Create method, which is what makes
// [polyfills.Create] do the creating.
type hideCreateFS struct {
	types.OpenFileFS
	stat fs.StatFS
}

// Stat reports the node at name in the file system the view was built from.
func (h hideCreateFS) Stat(name string) (fs.FileInfo, error) {
	return h.stat.Stat(name)
}

// hideOpenFileFS is a file system with no OpenFile method, which is what makes
// [polyfills.OpenFile] do the opening.
type hideOpenFileFS struct {
	types.CreateFileFS
	stat fs.StatFS
}

// Stat reports the node at name in the file system the view was built from.
func (h hideOpenFileFS) Stat(name string) (fs.FileInfo, error) {
	return h.stat.Stat(name)
}

// hideMkdirFS is a file system with no Mkdir method, which is what makes
// [polyfills.Mkdir] do the creating.
type hideMkdirFS struct {
	types.MkdirAllFS
	stat fs.StatFS
}

// Stat reports the node at name in the file system the view was built from.
func (h hideMkdirFS) Stat(name string) (fs.FileInfo, error) {
	return h.stat.Stat(name)
}

// hideMkdirAllFS is a file system with no MkdirAll method, which is what makes
// [polyfills.MkdirAll] create one level at a time.
type hideMkdirAllFS struct {
	types.MkdirFS
	stat fs.StatFS
}

// Stat reports the node at name in the file system the view was built from.
func (h hideMkdirAllFS) Stat(name string) (fs.FileInfo, error) {
	return h.stat.Stat(name)
}

// newDirFileConflictFS returns a file system from createFS containing the
// directories dir and dir/sub and the regular file dir/file.
func newDirFileConflictFS(t *testing.T, createFS func(*testing.T) types.WriteFS) types.WriteFS {
	t.Helper()
	fsys := createFS(t)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	if err := fsys.MkdirAll("dir/sub", dirFileConflictPerm); err != nil {
		t.Fatal(err)
	}
	f, err := fsys.Create("dir/file")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("content"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return fsys
}

// DirFileConflicts verifies that a file system answers every Create, OpenFile,
// Mkdir and MkdirAll call that would place a node at a name the way the local
// file system answers it: the call list, the outcome of each call, the name a
// refusal reports and the sentinel it wraps are all settled here, in
// dirFileConflictAnswers, and no file system is asked to pin its own answers. The
// two modes of [Args] decide which table applies: a file system with real
// directories is held to what a local file system on a real file system answers,
// and a file system whose directories are a list of names ([Args.Bucket]) is held
// to the shared check in drivers/polyfills, because that is the half of its
// answer that is not its own. WriteFile and CopyFile place a node at a name as
// well, each through its own method rather than through these four, and are not
// asked here.
//
// A refusal is asked to be an [*fs.PathError] that names an operation and the name
// the row settles on. Which operation a refusal names is not asked: the local file
// system names the system call it ran, which is what issue #548 audits, and every
// refusal here has to name something. It is also checked that a refused call left
// the tree exactly as it was.
func DirFileConflicts(t *testing.T, args Args, createFS func(*testing.T) types.WriteFS) {
	answers := dirFileConflictAnswers[args.Bucket]
	t.Run("DirFileConflicts", func(t *testing.T) {
		t.Parallel()

		for _, leg := range dirFileConflictLegs() {
			t.Run(leg.id, func(t *testing.T) {
				if leg.available != nil {
					// The file system built to answer whether this leg can be asked
					// at all is still a file system, with a file of its own in a
					// temporary directory, so it is closed like the ones the cases
					// build.
					fsys := createFS(t)
					t.Cleanup(ufsTesting.ValidateClose(t, fsys))
					if !leg.available(fsys) {
						t.Skipf("%T has no %s method, so %s does not apply", fsys, leg.need, leg.id)
					}
				}

				for _, testCase := range dirFileConflictCases {
					name, caseID := testCase.name, testCase.id

					t.Run(caseID, func(t *testing.T) {
						// A missing row is a hole in this file, not an answer: the
						// zero dirFileConflictAnswer would read as a demand that the
						// call be refused, so the suite says which row is absent.
						answer, ok := answers[leg.id][caseID]
						if !ok {
							t.Fatalf("dirFileConflictAnswers has no row for %s/%s", leg.id, caseID)
						}
						fsys := newDirFileConflictFS(t, createFS)
						file, err := leg.call(fsys, name)
						if file != nil {
							// A call that went through has to close the handle it
							// opened before the tree can be looked at: a file
							// system that streams what it writes, as the gRPC
							// client does, only has the node once the handle is
							// closed. A handle that refuses to close refused the
							// call, so what it answers there is judged as the call's
							// own answer.
							if closeErr := file.Close(); closeErr != nil {
								if err == nil {
									err = closeErr
								} else {
									t.Errorf("%s(%q) = %v, and closing the handle it opened = %v", leg.id, name, err, closeErr)
								}
							}
						}

						switch answer.outcome {
						case mustRefuse:
							if err == nil {
								t.Errorf("%s(%q) = nil, want a refusal", leg.id, name)
							} else {
								assertDirFileConflictRefusal(t, leg.id, name, err, answer)
							}
							assertDirFileConflictTree(t, fsys)
						case mustCreateFile:
							if err != nil {
								t.Errorf("%s(%q) = %v, want it to place a file", leg.id, name, err)
								return
							}
							assertDirFileConflictNode(t, fsys, name, false, args.Bucket)
						case mustCreateDir:
							if err != nil {
								t.Errorf("%s(%q) = %v, want it to place a directory", leg.id, name, err)
								return
							}
							assertDirFileConflictNode(t, fsys, name, true, args.Bucket)
						case mustLeaveTree:
							if err != nil {
								t.Errorf("%s(%q) = %v, want a no-op", leg.id, name, err)
								assertDirFileConflictRefusal(t, leg.id, name, err, answer)
							}
							assertDirFileConflictTree(t, fsys)
						case mustSucceed:
							if err != nil {
								t.Errorf("%s(%q) = %v, want it to create the missing directories", leg.id, name, err)
								assertDirFileConflictRefusal(t, leg.id, name, err, answer)
							}
						case mayRefuseOrPlaceFile:
							if err != nil {
								assertDirFileConflictRefusal(t, leg.id, name, err, answer)
								assertDirFileConflictTree(t, fsys)
								return
							}
							assertDirFileConflictNode(t, fsys, name, false, args.Bucket)
						case mayRefuseOrLeaveTree:
							if err != nil {
								assertDirFileConflictRefusal(t, leg.id, name, err, answer)
							}
							assertDirFileConflictTree(t, fsys)
						}
					})
				}
			})
		}
	})
}

// assertDirFileConflictRefusal checks the shape every refusal keeps and the name
// and the sentinel the row that decided it settles on.
func assertDirFileConflictRefusal(t *testing.T, legID, name string, err error, answer dirFileConflictAnswer) {
	t.Helper()
	pe, ok := errors.AsType[*fs.PathError](err)
	if !ok {
		t.Errorf(`%s(%q) = %v (%T), want an *fs.PathError`, legID, name, err, err)
		return
	}
	if pe.Op == "" {
		t.Errorf(`%s(%q) = %v, want an error naming the operation that refused it`, legID, name, err)
	}

	wantPath := answer.path
	if wantPath == "" {
		wantPath = name
	}
	if wantPath == dirFileConflictAnyParent {
		if !dirFileConflictOnPath(name, pe.Path) {
			t.Errorf(`%s(%q) = %v, want an error naming %q or one of its parents`, legID, name, err, name)
		}
	} else if filepath.ToSlash(pe.Path) != wantPath {
		t.Errorf(`%s(%q) = %v, want an error naming Path %q`, legID, name, err, wantPath)
	}

	if answer.err != nil && !errors.Is(err, answer.err) {
		t.Errorf("%s(%q) = %v, want an error wrapping %v", legID, name, err, answer.err)
	}
}

// dirFileConflictOnPath reports whether reported is the name a call was made for
// or one of the directories above it, which is every name a file system walking
// that path can stop on. The comparison runs on the slash spelling the file
// system's own API takes, because a file system backed by an OS reports the name
// the syscall was handed, and Windows spells that with backslashes: the same
// collision under the same tree answers `dir\file` there and `dir/file` here, and
// only the spelling differs. Which name a refusal names is judged here; how it
// spells it is the file system's, and is what issue #548 audits.
func dirFileConflictOnPath(name, reported string) bool {
	reported = filepath.ToSlash(reported)
	if reported == name {
		return true
	}
	for dir := path.Dir(name); dir != "." && dir != "/"; dir = path.Dir(dir) {
		if dir == reported {
			return true
		}
	}
	return false
}

// assertDirFileConflictNode checks that a call that was allowed to go through left
// a node of the right kind at the name it was given, and, for a file system with
// real directories, left the names under the seeded regular file free. A bucket
// file system is not asked for that, because a success there may place a name
// below a file.
func assertDirFileConflictNode(t *testing.T, fsys types.WriteFS, name string, isDir, bucket bool) {
	t.Helper()
	info, err := fsys.Stat(name)
	switch {
	case err != nil:
		t.Errorf("Stat(%q) = %v, want the node the call placed", name, err)
	case info.IsDir() != isDir:
		t.Errorf("Stat(%q) = %v, want the mode of a directory: %t", name, info.Mode(), isDir)
	}
	if !bucket {
		assertBlockedNames(t, fsys)
	}
}

// assertDirFileConflictTree checks that a call that was refused left the seeded
// tree exactly as it was, in either mode: a refusal places nothing, so the seed
// has to stand and the names below its regular file have to stay free.
func assertDirFileConflictTree(t *testing.T, fsys types.WriteFS) {
	t.Helper()
	assertDirFileSeed(t, fsys)
	assertBlockedNames(t, fsys)
}

// assertDirFileSeed checks that the directories the suite builds and the file it
// seeds are still there and hold what they were given.
func assertDirFileSeed(t *testing.T, fsys types.WriteFS) {
	t.Helper()
	for _, name := range []string{pathutil.CwdPath, "dir", "dir/sub"} {
		if info, err := fsys.Stat(name); err != nil || !info.IsDir() {
			t.Errorf("Stat(%q) = (%v, %v), want a directory", name, info, err)
		}
	}
	if got, err := fsys.ReadFile("dir/file"); err != nil || string(got) != "content" {
		t.Errorf("ReadFile(dir/file) = (%q, %v), want (%q, nil)", got, err, "content")
	}
}

// assertBlockedNames checks that nothing stands under the regular file the suite
// seeds, which is what a call that was refused must not have placed. localFS
// reports ENOTDIR for those names rather than fs.ErrNotExist, so only the absence
// of an entry is checked.
func assertBlockedNames(t *testing.T, fsys types.WriteFS) {
	t.Helper()
	for _, blocked := range []string{"dir/file/x", "dir/file/x/y"} {
		if info, err := fsys.Stat(blocked); err == nil {
			t.Errorf("Stat(%q) = (%v, nil), want an error", blocked, info)
		}
	}
}
