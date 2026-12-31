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

//go:build windows

package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	ufsTesting "github.com/cloudfra/ufs/testing"
)

// openTrashLocalFS opens dir with ufs.localfs.trash=true. What it throws away
// goes to the Recycle Bin of the volume that holds it, which a test cannot
// point somewhere else, so these cases only check what the file system reports
// and leaves behind.
func openTrashLocalFS(t *testing.T, dir string) *localFS {
	t.Helper()
	return openTrashLocalFSQuery(t, dir, trashParam+"=true")
}

// openTrashLocalFSQuery opens dir with query as its options, which is how a
// test asks for the choices that trashParam alone does not make.
func openTrashLocalFSQuery(t *testing.T, dir, query string) *localFS {
	t.Helper()
	fsys, err := makeLocalFS(dir + "?" + query)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	return fsys
}

func TestLocalFSTrashRemove(t *testing.T) {
	dir := t.TempDir()
	fsys := openTrashLocalFS(t, dir)

	if err := fsys.WriteFile("gone.txt", []byte("gone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.Remove("gone.txt"); err != nil {
		t.Fatalf(`Remove("gone.txt") = %v, want nil`, err)
	}
	if _, err := fsys.Stat("gone.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Stat("gone.txt") after Remove = %v, want an error matching fs.ErrNotExist`, err)
	}
	if err := fsys.Remove("gone.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Remove("gone.txt") the second time = %v, want an error matching fs.ErrNotExist`, err)
	}
}

func TestLocalFSTrashRemoveAll(t *testing.T) {
	dir := t.TempDir()
	fsys := openTrashLocalFS(t, dir)

	if err := fsys.MkdirAll("a/b", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := fsys.WriteFile("a/b/c.txt", []byte("c"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.RemoveAll("a"); err != nil {
		t.Fatalf(`RemoveAll("a") = %v, want nil`, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the tree is still under the root: %v", err)
	}
	if err := fsys.RemoveAll("a"); err != nil {
		t.Errorf(`RemoveAll("a") the second time = %v, want nil`, err)
	}
}

func TestLocalFSTrashRoot(t *testing.T) {
	dir := t.TempDir()
	fsys := openTrashLocalFS(t, dir)

	if err := fsys.Remove("."); err == nil {
		t.Error(`Remove(".") = nil, want an error: the root is not an entry that can be thrown away`)
	} else if errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Remove(".") = %v, want an error that is not fs.ErrNotExist`, err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("the root is gone after a refused delete: %v", err)
	}
}

// TestLocalFSTrashResult covers how what the shell reports becomes the error of
// a delete. Only an operation the shell stopped by itself says that the Recycle
// Bin could not take the entry, which is the case
// ufs.localfs.trashUnavailable=delete answers; an error the shell reported for
// its own reason is a delete that went wrong and stays reported as one.
func TestLocalFSTrashResult(t *testing.T) {
	const src = `C:\data\gone.txt`
	testCases := []struct {
		name string
		ret  uintptr
		// stopped is an operation the shell aborted itself, which is what a
		// delete the Recycle Bin cannot take becomes once the delete asks to be
		// warned about being erased.
		stopped bool
		// noBin is an error that has to say the Recycle Bin was not there for
		// the entry by wrapping errors.ErrUnsupported.
		noBin bool
	}{
		{name: "the entry reached the Recycle Bin"},
		{name: "the shell refused the delete", ret: 0x800704C7},
		{name: "the Recycle Bin would have erased the entry", stopped: true, noBin: true},
		{name: "the shell both refused and stopped", ret: 0x800704C7},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := localFSTrashResult(src, tc.ret, tc.stopped)
			switch {
			case err == nil:
				if tc.ret != 0 || tc.stopped {
					t.Errorf("localFSTrashResult(%#x, %v) = nil, want an error", tc.ret, tc.stopped)
				}
			case !strings.Contains(err.Error(), strconv.Quote(src)):
				// The error names the entry with %q, which escapes the separators
				// of a Windows path, so what it has to hold is the quoted form.
				t.Errorf("the error %q does not name the entry it is about, %q", err, src)
			}
			if got := errors.Is(err, errors.ErrUnsupported); got != tc.noBin {
				t.Errorf("localFSTrashResult(%#x, %v) = %v, matching errors.ErrUnsupported = %v, want %v", tc.ret, tc.stopped, err, got, tc.noBin)
			}
		})
	}
}

// TestLocalFSTrashSettled covers the last word on a delete the shell called
// successful: an entry that is gone is accepted, and one still standing where
// it was is refused as the sharing violation that stopped the Recycle Bin's
// rename, which is what a handle opened without delete sharing does.
func TestLocalFSTrashSettled(t *testing.T) {
	dir := t.TempDir()
	here := filepath.Join(dir, "here.txt")
	if err := os.WriteFile(here, []byte("here"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := localFSTrashSettled(here)
	if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Errorf("localFSTrashSettled with the entry in place = %v, want an error matching ERROR_SHARING_VIOLATION", err)
	}
	if !strings.Contains(err.Error(), strconv.Quote(here)) {
		t.Errorf("the error %q does not name the entry it is about", err)
	}
	if err := localFSTrashSettled(filepath.Join(dir, "gone.txt")); err != nil {
		t.Errorf("localFSTrashSettled with the entry gone = %v, want nil", err)
	}
}

// TestLocalFSTrashLockedSubtree covers a delete of a folder holding a file
// opened without delete sharing: the Recycle Bin rename cannot finish, and
// the delete has to report that and leave the tree standing rather than call
// it done.
func TestLocalFSTrashLockedSubtree(t *testing.T) {
	dir := t.TempDir()
	fsys := openTrashLocalFS(t, dir)

	if err := fsys.MkdirAll("a", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := fsys.WriteFile("a/held.txt", []byte("held"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Go opens its own files with delete sharing, so only the system call
	// holds one the way ffmpeg.exe and other programs do.
	held, err := windows.CreateFile(windows.StringToUTF16Ptr(filepath.Join(dir, "a", "held.txt")),
		windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := windows.CloseHandle(held); err != nil {
			t.Errorf("CloseHandle = %v", err)
		}
	})

	if err := fsys.RemoveAll("a"); err == nil {
		t.Error(`RemoveAll("a") with a child held without delete sharing = nil, want an error`)
	}
	if _, err := os.Stat(filepath.Join(dir, "a", "held.txt")); err != nil {
		t.Errorf("the held child left the volume although the delete was refused: %v", err)
	}
}

// TestLocalFSTrashDeleteMode covers that the choice to delete rather than
// report an error leaves a delete that the Recycle Bin can take alone: the
// entry leaves the file system the way it did before the choice existed.
func TestLocalFSTrashDeleteMode(t *testing.T) {
	dir := t.TempDir()
	fsys := openTrashLocalFSQuery(t, dir, trashParam+"=true&"+trashUnavailableParam+"=delete")

	if err := fsys.WriteFile("gone.txt", []byte("gone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.Remove("gone.txt"); err != nil {
		t.Fatalf(`Remove("gone.txt") = %v, want nil`, err)
	}
	if _, err := fsys.Stat("gone.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Stat("gone.txt") after Remove = %v, want an error matching fs.ErrNotExist`, err)
	}
}

// otherVolumeDir returns a directory on a volume that is not a local fixed
// drive, or an empty string when this host has none. Only a local fixed drive
// keeps a Recycle Bin, which makes an entry standing on another kind of volume
// one that has no trash can to reach.
func otherVolumeDir(t *testing.T) string {
	t.Helper()
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		t.Fatalf("GetLogicalDrives = %v", err)
	}
	for letter := range 26 {
		if mask&(1<<letter) == 0 {
			continue
		}
		root := string(rune('A'+letter)) + `:\`
		if drive := windows.GetDriveType(windows.StringToUTF16Ptr(root)); drive != windows.DRIVE_REMOVABLE && drive != windows.DRIVE_REMOTE {
			continue
		}
		dir, err := os.MkdirTemp(root, "ufs-trash-")
		if err != nil {
			// The volume is there but takes no directory, as a drive that is
			// empty or not ready behaves.
			continue
		}
		t.Cleanup(func() {
			if err := os.RemoveAll(dir); err != nil {
				t.Errorf("cannot take %q away again: %v", dir, err)
			}
		})
		return dir
	}
	return ""
}

// TestLocalFSTrashVolumeWithoutBin covers the default choice: an entry with no
// Recycle Bin to reach is reported as such and stays where it stands rather
// than being erased on the way.
func TestLocalFSTrashVolumeWithoutBin(t *testing.T) {
	dir := otherVolumeDir(t)
	if dir == "" {
		t.Skip("this host has no volume that is not a local fixed drive")
	}
	fsys := openTrashLocalFS(t, dir)

	if err := fsys.WriteFile("gone.txt", []byte("gone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.Remove("gone.txt"); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf(`Remove("gone.txt") where there is no Recycle Bin = %v, want an error matching errors.ErrUnsupported`, err)
	}
	if _, err := fsys.Stat("gone.txt"); errors.Is(err, fs.ErrNotExist) {
		t.Error("the entry left the volume although the delete reported that there is no Recycle Bin for it")
	} else if err != nil {
		t.Errorf(`Stat("gone.txt") after the refused delete = %v`, err)
	}
}

// TestLocalFSTrashVolumeWithoutBinDelete covers the other choice: where there
// is no Recycle Bin, the entry is unlinked and the delete reports nothing.
func TestLocalFSTrashVolumeWithoutBinDelete(t *testing.T) {
	dir := otherVolumeDir(t)
	if dir == "" {
		t.Skip("this host has no volume that is not a local fixed drive")
	}
	fsys := openTrashLocalFSQuery(t, dir, trashParam+"=true&"+trashUnavailableParam+"=delete")

	if err := fsys.WriteFile("gone.txt", []byte("gone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.Remove("gone.txt"); err != nil {
		t.Fatalf(`Remove("gone.txt") = %v, want nil: the caller asked for a delete where there is no Recycle Bin`, err)
	}
	if _, err := fsys.Stat("gone.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(`Stat("gone.txt") after Remove = %v, want an error matching fs.ErrNotExist`, err)
	}
}
