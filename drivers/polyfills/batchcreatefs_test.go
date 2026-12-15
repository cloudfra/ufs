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

package polyfills

import (
	"io/fs"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
)

func TestBatchCreate(t *testing.T) {
	t.Parallel()

	twoFiles := []types.BatchFile{
		{Name: "a", Data: []byte("alpha"), Perm: filePerm},
		{Name: "d/b", Data: []byte("beta"), Perm: filePerm},
	}

	testCases := []struct {
		name       string
		wrap       func(*store) fs.FS
		seed       func(*store)
		shortWrite string
		writeErr   string
		files      []types.BatchFile
		wantErr    string
		wantFiles  map[string]string
		wantPerms  map[string]fs.FileMode
		wantDirs   []string
		wantMkdirs []string
		// wantMkdirAlls are the MkdirAll calls the emulation is allowed to
		// make, which is not every parent its files sit in.
		wantMkdirAlls []string
		wantOpens     int
		wantCloses    int
		wantChmods    int
		wantBatch     [][]string

		// statErrOn and statPermOn are the two ways a handle can answer the
		// mode question badly: not at all, and with something its own file
		// system did not set.
		statErrOn  string
		statPermOn string
		statPerm   fs.FileMode

		// mkdirAllExisting makes the fake's MkdirAll fail for a directory that
		// is already there, as a strict one does.
		mkdirAllExisting bool
	}{
		{
			name:      "native BatchCreateFS wins over the emulation",
			wrap:      func(s *store) fs.FS { return batchFS{s} },
			seed:      func(s *store) { s.seedDir("d") },
			files:     twoFiles,
			wantDirs:  []string{"d"},
			wantBatch: [][]string{{"a", "d/b"}},
		},
		{
			name:       "emulated from OpenFileFS, which applies Perm",
			wrap:       func(s *store) fs.FS { return openFileFS{s} },
			seed:       func(s *store) { s.seedDir("d") },
			files:      twoFiles,
			wantFiles:  map[string]string{"a": "alpha", "d/b": "beta"},
			wantPerms:  map[string]fs.FileMode{"a": filePerm, "d/b": filePerm},
			wantDirs:   []string{"d"},
			wantOpens:  2,
			wantCloses: 2,
		},
		{
			name:       "emulated from CreateFileFS without ChmodFS, which keeps the mode Create gave",
			wrap:       func(s *store) fs.FS { return createFS{s} },
			seed:       func(s *store) { s.seedDir("d") },
			files:      twoFiles,
			wantFiles:  map[string]string{"a": "alpha", "d/b": "beta"},
			wantPerms:  map[string]fs.FileMode{"a": 0, "d/b": 0},
			wantDirs:   []string{"d"},
			wantOpens:  2,
			wantCloses: 2,
		},
		{
			// Create takes no mode, so the Chmod does: the batch's bits
			// arrive after the write.
			name:       "emulated from CreateFileFS and ChmodFS, which sets the mode afterwards",
			wrap:       func(s *store) fs.FS { return createChmodFS{s} },
			seed:       func(s *store) { s.seedDir("d") },
			files:      twoFiles,
			wantFiles:  map[string]string{"a": "alpha", "d/b": "beta"},
			wantPerms:  map[string]fs.FileMode{"a": filePerm, "d/b": filePerm},
			wantDirs:   []string{"d"},
			wantOpens:  2,
			wantCloses: 2,
			wantChmods: 2,
		},
		{
			// Create leaves the mode of a file that already exists where it
			// is, so a Chmod would ask for the mode the file has already.
			name:       "the Chmod path leaves a file that already has the mode alone",
			wrap:       func(s *store) fs.FS { return createChmodFS{s} },
			seed:       func(s *store) { s.seedFile("a", "content that is longer than the new data") },
			files:      []types.BatchFile{{Name: "a", Data: []byte("new"), Perm: filePerm}},
			wantFiles:  map[string]string{"a": "new"},
			wantPerms:  map[string]fs.FileMode{"a": filePerm},
			wantOpens:  1,
			wantCloses: 1,
		},
		{
			name:       "the Chmod path asks 0o600 for a file that names no mode",
			wrap:       func(s *store) fs.FS { return createChmodFS{s} },
			files:      []types.BatchFile{{Name: "a", Data: []byte("alpha")}},
			wantFiles:  map[string]string{"a": "alpha"},
			wantPerms:  map[string]fs.FileMode{"a": 0o600},
			wantOpens:  1,
			wantCloses: 1,
			wantChmods: 1,
		},
		{
			name:       "the OpenFile path asks 0o600 for a file that names no mode",
			wrap:       func(s *store) fs.FS { return openFileFS{s} },
			files:      []types.BatchFile{{Name: "a", Data: []byte("alpha")}},
			wantFiles:  map[string]string{"a": "alpha"},
			wantPerms:  map[string]fs.FileMode{"a": 0o600},
			wantOpens:  1,
			wantCloses: 1,
		},
		{
			// OpenFile answers the mode as it opens the file, so a Chmod is
			// left for nothing to make up. The same two files on the Create
			// path above cost a Chmod each.
			name:       "a file system with both OpenFile and Create is written through OpenFile",
			wrap:       func(s *store) fs.FS { return openFileCreateChmodFS{s} },
			seed:       func(s *store) { s.seedDir("d") },
			files:      twoFiles,
			wantFiles:  map[string]string{"a": "alpha", "d/b": "beta"},
			wantPerms:  map[string]fs.FileMode{"a": filePerm, "d/b": filePerm},
			wantDirs:   []string{"d"},
			wantOpens:  2,
			wantCloses: 2,
		},
		{
			// OpenFile's mode reaches only a file it creates, so the batch's
			// mode is asked for afterwards for a file that was already there.
			name:       "the OpenFile path sets the asked mode on a file that already exists",
			wrap:       func(s *store) fs.FS { return openFileChmodFS{s} },
			seed:       func(s *store) { s.seedFile("a", "content that is longer than the new data") },
			files:      []types.BatchFile{{Name: "a", Data: []byte("new"), Perm: 0o600}},
			wantFiles:  map[string]string{"a": "new"},
			wantPerms:  map[string]fs.FileMode{"a": 0o600},
			wantOpens:  1,
			wantCloses: 1,
			wantChmods: 1,
		},
		{
			name:       "the OpenFile path leaves an existing file that already has the asked mode alone",
			wrap:       func(s *store) fs.FS { return openFileChmodFS{s} },
			seed:       func(s *store) { s.seedFile("a", "content that is longer than the new data") },
			files:      []types.BatchFile{{Name: "a", Data: []byte("new"), Perm: filePerm}},
			wantFiles:  map[string]string{"a": "new"},
			wantPerms:  map[string]fs.FileMode{"a": filePerm},
			wantOpens:  1,
			wantCloses: 1,
		},
		{
			// A handle that will not say what mode the file has is treated as
			// needing the Chmod, which is what the emulation did before it
			// asked the handle.
			name:       "a handle that will not report its mode is given the Chmod",
			wrap:       func(s *store) fs.FS { return createChmodFS{s} },
			statErrOn:  "a",
			files:      []types.BatchFile{{Name: "a", Data: []byte("alpha"), Perm: filePerm}},
			wantFiles:  map[string]string{"a": "alpha"},
			wantPerms:  map[string]fs.FileMode{"a": filePerm},
			wantOpens:  1,
			wantCloses: 1,
			wantChmods: 1,
		},
		{
			// The mode is read from the handle rather than asked for again, so
			// a handle that reports a mode its file system did not set is
			// believed: the emulation does not second-guess the file system
			// it is writing into, and a file whose mode is wrong is one that
			// file system reported as right.
			name:       "a handle reporting a mode its file system did not set is believed",
			wrap:       func(s *store) fs.FS { return openFileChmodFS{s} },
			seed:       func(s *store) { s.seedFile("a", "content that is longer than the new data") },
			statPermOn: "a",
			statPerm:   0o600,
			files:      []types.BatchFile{{Name: "a", Data: []byte("new"), Perm: 0o600}},
			wantFiles:  map[string]string{"a": "new"},
			wantPerms:  map[string]fs.FileMode{"a": filePerm},
			wantOpens:  1,
			wantCloses: 1,
		},
		{
			// The parent is asked for only when it is missing, so a file system
			// whose MkdirAll refuses a directory that is already there still
			// gets its batch written.
			name:             "a MkdirAll that fails on an existing parent is not asked",
			wrap:             func(s *store) fs.FS { return openFileMkdirAllFS{s} },
			seed:             func(s *store) { s.seedDir("d") },
			mkdirAllExisting: true,
			files:            []types.BatchFile{{Name: "d/b", Data: []byte("beta"), Perm: filePerm}},
			wantFiles:        map[string]string{"d/b": "beta"},
			wantPerms:        map[string]fs.FileMode{"d/b": filePerm},
			wantDirs:         []string{"d"},
			wantOpens:        1,
			wantCloses:       1,
		},
		{
			// A missing O_CREATE or O_TRUNC in the emulated flags shows up
			// here: the write would land after the old content instead of
			// replacing it.
			name:       "a new file is created and an existing one truncated",
			wrap:       func(s *store) fs.FS { return openFileFS{s} },
			seed:       func(s *store) { s.seedFile("c", "content that is longer than the new data") },
			files:      []types.BatchFile{{Name: "c", Data: []byte("new"), Perm: 0o600}},
			wantFiles:  map[string]string{"c": "new"},
			wantPerms:  map[string]fs.FileMode{"c": filePerm},
			wantOpens:  1,
			wantCloses: 1,
		},
		{
			name:       "an empty batch does nothing",
			wrap:       func(s *store) fs.FS { return openFileFS{s} },
			files:      nil,
			wantOpens:  0,
			wantCloses: 0,
		},
		{
			name:          "a missing parent is created",
			wrap:          func(s *store) fs.FS { return openFileMkdirAllFS{s} },
			files:         []types.BatchFile{{Name: "d/b", Data: []byte("beta"), Perm: filePerm}},
			wantFiles:     map[string]string{"d/b": "beta"},
			wantPerms:     map[string]fs.FileMode{"d/b": filePerm},
			wantDirs:      []string{"d"},
			wantMkdirAlls: []string{"d"},
			wantOpens:     1,
			wantCloses:    1,
		},
		{
			name:       "a deep missing parent chain is created top down",
			wrap:       func(s *store) fs.FS { return createMkdirFS{s} },
			files:      []types.BatchFile{{Name: "d/e/f", Data: []byte("beta")}},
			wantFiles:  map[string]string{"d/e/f": "beta"},
			wantPerms:  map[string]fs.FileMode{"d/e/f": 0},
			wantDirs:   []string{"d", "d/e"},
			wantMkdirs: []string{"d", "d/e"},
			wantOpens:  1,
			wantCloses: 1,
		},
		{
			// Only a file system that can make directories gets a parent for
			// free, so the unimplemented error has to reach the caller.
			name:      "a file system that cannot make directories needs the parent",
			wrap:      func(s *store) fs.FS { return openFileFS{s} },
			files:     []types.BatchFile{{Name: "d/b", Data: []byte("beta"), Perm: filePerm}},
			wantErr:   `does not support "mkdirall"`,
			wantOpens: 0,
		},
		{
			name:      "the Create path needs a mkdir interface for a missing parent",
			wrap:      func(s *store) fs.FS { return createFS{s} },
			files:     []types.BatchFile{{Name: "d/b", Data: []byte("beta")}},
			wantErr:   `does not support "mkdirall"`,
			wantOpens: 0,
		},
		{
			// The parent is there, so the failure belongs to the create
			// itself rather than to the emulation's MkdirAll.
			name:       "an entry named like an existing directory fails",
			wrap:       func(s *store) fs.FS { return openFileMkdirAllFS{s} },
			seed:       func(s *store) { s.seedDir("d") },
			files:      []types.BatchFile{{Name: "d", Data: []byte("beta"), Perm: filePerm}},
			wantErr:    "invalid argument",
			wantDirs:   []string{"d"},
			wantOpens:  0,
			wantCloses: 0,
		},
		{
			name:       "the Create path fails on a name that is a directory",
			wrap:       func(s *store) fs.FS { return createMkdirFS{s} },
			seed:       func(s *store) { s.seedDir("d") },
			files:      []types.BatchFile{{Name: "d", Data: []byte("beta")}},
			wantErr:    "invalid argument",
			wantDirs:   []string{"d"},
			wantOpens:  0,
			wantCloses: 0,
		},
		{
			// The emulation writes one file at a time, so an earlier file
			// survives a later failure.
			name:       "an earlier file survives a later failure",
			wrap:       func(s *store) fs.FS { return openFileFS{s} },
			files:      twoFiles,
			wantErr:    `does not support "mkdirall"`,
			wantFiles:  map[string]string{"a": "alpha"},
			wantPerms:  map[string]fs.FileMode{"a": filePerm},
			wantOpens:  1,
			wantCloses: 1,
		},
		{
			name:       "a short write is an error and still closes the handle",
			wrap:       func(s *store) fs.FS { return createFS{s} },
			shortWrite: "a",
			files:      []types.BatchFile{{Name: "a", Data: []byte("12345")}},
			wantErr:    `wrote 2 of 5 bytes`,
			wantFiles:  map[string]string{"a": "12"},
			wantPerms:  map[string]fs.FileMode{"a": 0},
			wantOpens:  1,
			wantCloses: 1,
		},
		{
			name:       "a failing write closes the handle and stops the batch",
			wrap:       func(s *store) fs.FS { return openFileFS{s} },
			writeErr:   "a",
			files:      twoFiles,
			wantErr:    "no space left on device",
			wantFiles:  map[string]string{"a": ""},
			wantPerms:  map[string]fs.FileMode{"a": filePerm},
			wantOpens:  1,
			wantCloses: 1,
		},
		{
			// Names are checked in a pass of their own, so the second entry
			// rejects the whole batch instead of leaving the first written.
			name:      "an invalid name stops the batch before anything is written",
			wrap:      func(s *store) fs.FS { return openFileFS{s} },
			files:     []types.BatchFile{{Name: "a", Data: []byte("alpha")}, {Name: "d/", Data: []byte("beta")}},
			wantErr:   "is not a valid path",
			wantOpens: 0,
		},
		{
			name:      "the root is not a file name",
			wrap:      func(s *store) fs.FS { return openFileFS{s} },
			files:     []types.BatchFile{{Name: ".", Data: []byte("beta")}},
			wantErr:   "the root is a directory",
			wantOpens: 0,
		},
		{
			// A native implementation takes its own names, so the emulation's
			// checks do not run in front of it.
			name:      "a native BatchCreateFS takes the names as given",
			wrap:      func(s *store) fs.FS { return batchFS{s} },
			files:     []types.BatchFile{{Name: "d/", Data: []byte("beta")}},
			wantBatch: [][]string{{"d/"}},
		},
		{
			name:    "no create interface at all",
			wrap:    func(s *store) fs.FS { return plainFS{s} },
			files:   twoFiles,
			wantErr: `does not support "batchcreate"`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			s := newStore()
			if tc.seed != nil {
				tc.seed(s)
			}
			s.shortWriteOn = tc.shortWrite
			s.writeErrOn = tc.writeErr
			s.statErrOn = tc.statErrOn
			s.statPermOn = tc.statPermOn
			s.statPerm = tc.statPerm
			s.mkdirAllErrOnExisting = tc.mkdirAllExisting
			err := BatchCreate(tc.wrap(s), tc.files)
			checkWantErr(t, "BatchCreate", err, tc.wantErr)

			if !reflect.DeepEqual(s.batches, tc.wantBatch) {
				t.Errorf("BatchCreate() called BatchCreate with %v, want %v", s.batches, tc.wantBatch)
			}
			if len(s.files) != len(tc.wantFiles) {
				t.Errorf("BatchCreate() wrote %d files (%v), want %d (%v)",
					len(s.files), slices.Sorted(maps.Keys(s.files)),
					len(tc.wantFiles), slices.Sorted(maps.Keys(tc.wantFiles)))
			}
			for name, want := range tc.wantFiles {
				if got := string(s.files[name]); got != want {
					t.Errorf("BatchCreate() wrote %q to %q, want %q", got, name, want)
				}
			}
			for name, want := range tc.wantPerms {
				if got := s.perms[name]; got != want {
					t.Errorf("BatchCreate() perm for %q = %v, want %v", name, got, want)
				}
			}
			if dirs := createdDirs(s); !reflect.DeepEqual(dirs, tc.wantDirs) {
				t.Errorf("BatchCreate() created %v, want %v", dirs, tc.wantDirs)
			}
			if !reflect.DeepEqual(s.mkdirCalls, tc.wantMkdirs) {
				t.Errorf("BatchCreate() called Mkdir %v, want %v", s.mkdirCalls, tc.wantMkdirs)
			}
			if !reflect.DeepEqual(s.mkdirAllCalls, tc.wantMkdirAlls) {
				t.Errorf("BatchCreate() called MkdirAll %v, want %v", s.mkdirAllCalls, tc.wantMkdirAlls)
			}
			if s.openCalls != tc.wantOpens {
				t.Errorf("BatchCreate() opened %d handles, want %d", s.openCalls, tc.wantOpens)
			}
			if s.closeCalls != tc.wantCloses {
				t.Errorf("BatchCreate() closed %d handles, want %d", s.closeCalls, tc.wantCloses)
			}
			if s.chmodCalls != tc.wantChmods {
				t.Errorf("BatchCreate() called Chmod %d times, want %d", s.chmodCalls, tc.wantChmods)
			}
		})
	}
}
