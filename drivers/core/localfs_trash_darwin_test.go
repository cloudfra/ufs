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

//go:build darwin

package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	ufsTesting "github.com/cloudfra/ufs/testing"
)

// TestLocalFSTrashCanOf covers where Finder keeps an entry of each volume, which
// is the choice the macOS trash can is particular about. The volumes are named
// directly so that a mac with one volume mounted still tests the choice.
func TestLocalFSTrashCanOf(t *testing.T) {
	home := t.TempDir()
	other := t.TempDir()
	perUser := filepath.Join(other, trashVolumeDir, strconv.Itoa(os.Getuid()))

	testCases := []struct {
		name    string
		top     string
		home    string
		homeTop string
		want    string
	}{
		{name: "the volume holds the home directory", top: home, home: home, homeTop: home, want: filepath.Join(home, trashHomeDir)},
		{name: "another volume holds the entry", top: other, home: home, homeTop: home, want: perUser},
		{name: "the home directory is not known", top: other, want: perUser},
		{name: "the volume of the home directory is not known", top: other, home: home, want: perUser},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := localFSTrashCanOf(tc.top, tc.home, tc.homeTop); got != tc.want {
				t.Errorf("localFSTrashCanOf(%q, %q, %q) = %q, want %q", tc.top, tc.home, tc.homeTop, got, tc.want)
			}
		})
	}
}

// TestLocalFSTrashRemove moves a home directory out of the way so that the can
// of the volume holding it is a directory the test made.
func TestLocalFSTrashRemove(t *testing.T) {
	dir := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)

	fsys, err := makeLocalFS(dir + "?" + trashParam + "=true")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	if err := fsys.WriteFile("gone.txt", []byte("gone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.Remove("gone.txt"); err != nil {
		t.Fatalf(`Remove("gone.txt") = %v, want nil`, err)
	}
	if _, err := fsys.Stat("gone.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Stat("gone.txt") after Remove = %v, want an error matching fs.ErrNotExist`, err)
	}

	can := filepath.Join(home, trashHomeDir)
	content, err := os.ReadFile(filepath.Join(can, "gone.txt")) //nolint:gosec // a path this test built from its own temp dir
	if err != nil {
		t.Fatalf("the trash can does not hold the entry that was removed: %v", err)
	}
	if string(content) != "gone" {
		t.Errorf("the trash can holds %q, want %q", content, "gone")
	}
	if info, err := os.Stat(can); err != nil {
		t.Fatal(err)
	} else if mode := info.Mode().Perm(); mode != 0o700 {
		t.Errorf("the trash can %s is mode %#o, want 0700", can, mode)
	}
}

// TestLocalFSTrashNameTaken covers the entry of the same name that the can
// already holds, which macOS has no record of and so cannot number itself.
func TestLocalFSTrashNameTaken(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	for _, dir := range []string{t.TempDir(), t.TempDir()} {
		fsys, err := makeLocalFS(dir + "?" + trashParam + "=true")
		if err != nil {
			t.Fatal(err)
		}
		defer ufsTesting.ValidateClose(t, fsys)()
		if err := fsys.WriteFile("same.txt", []byte(dir), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := fsys.Remove("same.txt"); err != nil {
			t.Fatalf(`Remove("same.txt") = %v, want nil`, err)
		}
	}

	held, err := os.ReadDir(filepath.Join(home, trashHomeDir))
	if err != nil {
		t.Fatal(err)
	}
	if len(held) != 2 {
		t.Fatalf("the trash can holds %d entries, want 2: %v", len(held), held)
	}
	if _, err := os.Stat(filepath.Join(home, trashHomeDir, "same.txt.2")); err != nil {
		t.Errorf("the second entry of a name the can already holds is not numbered: %v", err)
	}
}

// TestLocalFSTrashVolumeTop covers how the volume holding an entry is found,
// which decides both where its can is and which can may hold it.
func TestLocalFSTrashVolumeTop(t *testing.T) {
	dir := t.TempDir()
	top, err := localFSTrashVolumeTop(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(top); err != nil {
		t.Errorf("the top of the volume holding %q is %q, which is not there: %v", dir, top, err)
	}

	// The can of an entry whose directories are not there yet belongs to the
	// volume of the deepest directory above it that is.
	below := filepath.Join(dir, "not", "created")
	got, err := localFSTrashVolumeTop(below)
	if err != nil {
		t.Errorf("localFSTrashVolumeTop(%q) = %v, want the volume of the directory above it", below, err)
	} else if got != top {
		t.Errorf("localFSTrashVolumeTop(%q) = %q, want the same volume as %q", below, got, top)
	}

	same, err := localFSTrashSameVolume(dir, top)
	if err != nil {
		t.Errorf("localFSTrashSameVolume(%q, %q) = %v", dir, top, err)
	} else if !same {
		t.Errorf("localFSTrashSameVolume(%q, %q) = false, want true: the volume of %q starts at %q", dir, top, dir, top)
	}
}
