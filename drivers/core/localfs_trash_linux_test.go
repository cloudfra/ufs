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

//go:build linux

package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	ufsTesting "github.com/cloudfra/ufs/testing"
)

// openTrashLocalFS opens the directory dir with ufs.localfs.trash=true and the
// freedesktop trash can that dataHome names, so that what a test throws away is
// not the can of whoever runs it. An empty dataHome gives the test a can of its
// own; either way the second result names the can that holds the entries.
func openTrashLocalFS(t *testing.T, dir, dataHome string) (*localFS, string) {
	t.Helper()
	if dataHome == "" {
		dataHome = t.TempDir()
	}
	t.Setenv("XDG_DATA_HOME", dataHome)
	fsys, err := makeLocalFS(dir + "?" + trashParam + "=true")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	return fsys, filepath.Join(dataHome, "Trash")
}

func TestLocalFSTrashRemove(t *testing.T) {
	dir := t.TempDir()
	fsys, can := openTrashLocalFS(t, dir, "")

	if err := fsys.WriteFile("gone.txt", []byte("gone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.Remove("gone.txt"); err != nil {
		t.Fatalf(`Remove("gone.txt") = %v, want nil`, err)
	}
	if _, err := fsys.Stat("gone.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Stat("gone.txt") after Remove = %v, want an error matching fs.ErrNotExist`, err)
	}

	content, err := os.ReadFile(filepath.Join(can, trashFilesDir, "gone.txt")) //nolint:gosec // a path this test built from its own temp dir
	if err != nil {
		t.Fatalf("the trash can does not hold the entry that was removed: %v", err)
	}
	if string(content) != "gone" {
		t.Errorf("the trash can holds %q, want %q", content, "gone")
	}
	record, err := os.ReadFile(filepath.Join(can, trashInfoDir, "gone.txt"+trashInfoSuffix)) //nolint:gosec // a path this test built from its own temp dir
	if err != nil {
		t.Fatalf("the trash can holds no record of where the entry came from: %v", err)
	}
	if want := filepath.Join(dir, "gone.txt"); !strings.Contains(string(record), want) {
		t.Errorf("the record %q should name the path it came from, %q", record, want)
	}
	if err := fsys.Remove("gone.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Remove("gone.txt") the second time = %v, want an error matching fs.ErrNotExist`, err)
	}
}

func TestLocalFSTrashRemoveAll(t *testing.T) {
	dir := t.TempDir()
	fsys, can := openTrashLocalFS(t, dir, "")

	if err := fsys.MkdirAll("a/b", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := fsys.WriteFile("a/b/c.txt", []byte("c"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.WriteFile("a/d.txt", []byte("d"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.RemoveAll("a"); err != nil {
		t.Fatalf(`RemoveAll("a") = %v, want nil`, err)
	}
	for _, name := range []string{"a/b/c.txt", "a/d.txt"} {
		if _, err := os.Stat(filepath.Join(can, trashFilesDir, name)); err != nil {
			t.Errorf("the trash can does not hold %q: %v", name, err)
		}
	}
	if _, err := fsys.Stat("a"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Stat("a") after RemoveAll = %v, want an error matching fs.ErrNotExist`, err)
	}
	// A recursive delete of a name that is not there takes nothing with it,
	// which is what it does when the trash can is not in use either.
	if err := fsys.RemoveAll("a"); err != nil {
		t.Errorf(`RemoveAll("a") the second time = %v, want nil`, err)
	}
}

func TestLocalFSTrashNameTaken(t *testing.T) {
	dataHome := t.TempDir()
	// Two file systems, each holding one entry of the same name, so that the
	// second delete cannot move over the entry the can already holds.
	for _, dir := range []string{t.TempDir(), t.TempDir()} {
		fsys, _ := openTrashLocalFS(t, dir, dataHome)
		if err := fsys.WriteFile("same.txt", []byte(dir), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := fsys.Remove("same.txt"); err != nil {
			t.Fatalf(`Remove("same.txt") = %v, want nil`, err)
		}
	}
	files := filepath.Join(dataHome, "Trash", trashFilesDir)
	held, err := os.ReadDir(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(held) != 2 {
		t.Fatalf("the trash can holds %d entries, want 2: %v", len(held), held)
	}
	if _, err := os.Stat(filepath.Join(files, "same.txt.2")); err != nil {
		t.Errorf("the second entry of a name the can already holds is not numbered: %v", err)
	}
}

func TestLocalFSTrashRoot(t *testing.T) {
	dir := t.TempDir()
	fsys, can := openTrashLocalFS(t, dir, "")

	if err := fsys.Remove("."); err == nil {
		t.Error(`Remove(".") = nil, want an error: the root is not an entry that can be thrown away`)
	} else if errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Remove(".") = %v, want an error that is not fs.ErrNotExist`, err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("the root is gone after a refused delete: %v", err)
	}
	if held, err := os.ReadDir(filepath.Join(can, trashFilesDir)); err == nil && len(held) != 0 {
		t.Errorf("a refused delete left %d entries in the trash can, want none", len(held))
	}
}

// TestLocalFSTrashRecord covers the record that says where an entry came from,
// which is what lets a desktop put it back.
func TestLocalFSTrashRecord(t *testing.T) {
	dir := t.TempDir()
	fsys, can := openTrashLocalFS(t, dir, "")

	if err := fsys.WriteFile("gone.txt", []byte("gone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.Remove("gone.txt"); err != nil {
		t.Fatalf(`Remove("gone.txt") = %v, want nil`, err)
	}

	record, err := os.ReadFile(filepath.Join(can, trashInfoDir, "gone.txt"+trashInfoSuffix)) //nolint:gosec // a path this test built from its own temp dir
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(record), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("the record is %q, want three lines", record)
	}
	if lines[0] != "[Trash Info]" {
		t.Errorf("the record begins %q, want %q", lines[0], "[Trash Info]")
	}
	if want := "Path=" + filepath.Join(dir, "gone.txt"); lines[1] != want {
		t.Errorf("the record names %q, want %q", lines[1], want)
	}
	date, found := strings.CutPrefix(lines[2], "DeletionDate=")
	if !found {
		t.Errorf("the record has no deletion date, it has %q", lines[2])
	} else if _, err := time.Parse(trashInfoTimeFormat, date); err != nil {
		t.Errorf("the deletion date %q is not the format the record asks for: %v", date, err)
	}

	// A trash can holds what its user threw away, so the specification asks for
	// a mode that keeps it out of everyone else's hands.
	info, err := os.Stat(can)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o700 {
		t.Errorf("the trash can %s is mode %#o, want 0700", can, mode)
	}
}

// TestLocalFSTrashInfoTaken covers the half of a trash can that holds no entry:
// a record whose entry has gone still holds the name, and moving an entry of the
// same name over it would leave the new entry with no way back.
func TestLocalFSTrashInfoTaken(t *testing.T) {
	dataHome := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dataHome, "Trash", trashInfoDir), 0o700); err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(dataHome, "Trash", trashInfoDir, "same.txt"+trashInfoSuffix)
	if err := os.WriteFile(orphan, []byte("[Trash Info]\nPath=/elsewhere/same.txt\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	fsys, _ := openTrashLocalFS(t, dir, dataHome)
	if err := fsys.WriteFile("same.txt", []byte("same"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.Remove("same.txt"); err != nil {
		t.Fatalf(`Remove("same.txt") = %v, want nil`, err)
	}

	files := filepath.Join(dataHome, "Trash", trashFilesDir)
	if _, err := os.Stat(filepath.Join(files, "same.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the entry moved over the name the record already held: %v", err)
	}
	if _, err := os.Stat(filepath.Join(files, "same.txt.2")); err != nil {
		t.Errorf("the entry is not numbered past the record it would have overwritten: %v", err)
	}
	keep, err := os.ReadFile(orphan) //nolint:gosec // a path this test built from its own temp dir
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(keep), "/elsewhere/same.txt") {
		t.Errorf("the record that was already there now reads %q, want the path it named", keep)
	}
}

// otherVolumePath returns a path that no rename can move an entry to from the
// volume holding name, or an empty string when this host has no second volume to
// test the per-volume rule against.
func otherVolumePath(t *testing.T, name string) string {
	t.Helper()
	for _, candidate := range []string{"/dev", "/proc", "/sys", "/run", "/mnt", "/boot"} {
		same, err := localFSTrashSameVolume(name, candidate)
		if err == nil && !same {
			return candidate
		}
	}
	return ""
}

// TestLocalFSTrashCanOf covers the rule that picks between the cans a volume may
// hold, with the volumes named directly so that a host with one volume still
// tests the choice.
func TestLocalFSTrashCanOf(t *testing.T) {
	volume := t.TempDir()
	shared := t.TempDir()
	if err := os.Mkdir(filepath.Join(shared, trashVolumeDir), 0o700); err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	user := filepath.Join(volume, "data", "Trash")
	perUser := filepath.Join(empty, trashUserDirPrefix+strconv.Itoa(os.Getuid()))

	testCases := []struct {
		name    string
		top     string
		user    string
		userTop string
		want    string
	}{
		{name: "the can of the environment stands on the volume", top: volume, user: user, userTop: volume, want: user},
		{name: "the can of the environment stands on another volume", top: empty, user: user, userTop: volume, want: perUser},
		{name: "the environment names no can", top: empty, want: perUser},
		{name: "the volume holds a can already", top: shared, user: user, userTop: volume, want: filepath.Join(shared, trashVolumeDir)},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := localFSTrashCanOf(tc.top, tc.user, tc.userTop); got != tc.want {
				t.Errorf("localFSTrashCanOf(%q, %q, %q) = %q, want %q", tc.top, tc.user, tc.userTop, got, tc.want)
			}
		})
	}
}

// TestLocalFSTrashCan covers the same choice once the volumes are the ones the
// host really has.
func TestLocalFSTrashCan(t *testing.T) {
	dir := t.TempDir()
	top, err := localFSTrashVolumeTop(dir)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("the can of the environment", func(t *testing.T) {
		// The can named by the environment is on this volume, however deep in it
		// the entry stands, so it is the one that takes the entry.
		t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
		want := filepath.Join(dir, "data", "Trash")
		got, err := localFSTrashCan(dir)
		if err != nil {
			t.Fatalf("localFSTrashCan(%q) = %v, want %q", dir, err, want)
		}
		if got != want {
			t.Errorf("localFSTrashCan(%q) = %q, want the can the environment names, %q", dir, got, want)
		}
	})

	t.Run("the can of the volume", func(t *testing.T) {
		other := otherVolumePath(t, dir)
		if other == "" {
			t.Skip("this host has no second volume to name a trash can on")
		}
		// A rename cannot cross a volume, so the can named by the environment
		// cannot take the entry and the volume keeps one for this user.
		t.Setenv("XDG_DATA_HOME", other)
		want := filepath.Join(top, trashUserDirPrefix+strconv.Itoa(os.Getuid()))
		got, err := localFSTrashCan(dir)
		if err != nil {
			t.Fatalf("localFSTrashCan(%q) = %v, want the can of its own volume", dir, err)
		}
		if got != want {
			t.Errorf("localFSTrashCan(%q) = %q, want the can of the volume holding it, %q", dir, got, want)
		}
	})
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
	if other := otherVolumePath(t, dir); other != "" {
		if same, err := localFSTrashSameVolume(dir, other); err != nil {
			t.Errorf("localFSTrashSameVolume(%q, %q) = %v", dir, other, err)
		} else if same {
			t.Errorf("localFSTrashSameVolume(%q, %q) = true, want false: one rename cannot cross a volume", dir, other)
		}
	}
}
