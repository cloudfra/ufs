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
	"fmt"
	"io/fs"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// foDelete is the shell operation that takes an entry away; only together
	// with fofAllowUndo does it send it to the Recycle Bin.
	foDelete = 0x3
	// fofAllowUndo is what makes the delete reversible. The rest tell the shell
	// that there is no user to ask and no window to show.
	fofAllowUndo      = 0x0040
	fofNoConfirmation = 0x0010
	fofSilent         = 0x0004
	fofNoErrorUI      = 0x0400
)

// procSHFileOperationW is the shell operation that can send an entry to the
// Recycle Bin, looked up when first called the way the rest of ufs reaches a
// system DLL.
var procSHFileOperationW = windows.NewLazySystemDLL("shell32.dll").NewProc("SHFileOperationW")

// shFileOpStructW maps SHFILEOPSTRUCTW of shlobj.h. Its HWND, UINT, FILEOP_FLAGS
// and BOOL are spelled by size so that the alignment of each field lands where
// the shell reads it on a 32-bit build as well as a 64-bit one.
type shFileOpStructW struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 uintptr
	pTo                   uintptr
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     uintptr
}

// localFSTrashMove sends the absolute path src to the Recycle Bin, which only
// the shell can do: an entry the shell is not asked about is erased.
func localFSTrashMove(src string) error {
	if err := localFSTrashVolumeCheck(src); err != nil {
		return err
	}
	// pFrom wants a list of paths ended by two NULs. UTF16FromString ends the
	// string with one of them and refuses a name that already holds a NUL, so
	// the list terminator is appended rather than written into the path.
	paths, err := windows.UTF16FromString(src)
	if err != nil {
		return fmt.Errorf("cannot name %q to the shell, %w", src, err)
	}
	paths = append(paths, 0)
	op := shFileOpStructW{
		wFunc:  foDelete,
		pFrom:  uintptr(unsafe.Pointer(&paths[0])), //nolint:gosec // shell32 FFI arg
		fFlags: fofAllowUndo | fofNoConfirmation | fofSilent | fofNoErrorUI,
	}
	// SHFileOperationW reports its result in its return value and does not set
	// the thread's last error, so the error of Call is not looked at.
	ret, _, _ := procSHFileOperationW.Call(uintptr(unsafe.Pointer(&op))) //nolint:errcheck,gosec // see above; shell32 FFI arg
	runtime.KeepAlive(paths)
	switch {
	case ret != 0:
		return fmt.Errorf("the shell would not send %q to the Recycle Bin, code %#x", src, ret)
	case op.fAnyOperationsAborted != 0:
		return fmt.Errorf("the shell was stopped before it could send %q to the Recycle Bin", src)
	}
	return nil
}

// localFSTrashVolumeCheck reports whether the volume holding the absolute path
// src has a Recycle Bin, which the shell only keeps on a local fixed drive. The
// others have nowhere to send an entry, and the shell would erase it there.
func localFSTrashVolumeCheck(src string) error {
	root := filepath.VolumeName(src)
	if root == "" {
		return fmt.Errorf("cannot tell which volume %q is on, %w", src, fs.ErrInvalid)
	}
	rootPath, err := windows.UTF16PtrFromString(root + `\`)
	if err != nil {
		return fmt.Errorf("cannot name the volume %q to the system, %w", root, err)
	}
	if driveType := windows.GetDriveType(rootPath); driveType != windows.DRIVE_FIXED {
		return fmt.Errorf("the volume %q has no Recycle Bin, %w", root, errors.ErrUnsupported)
	}
	return nil
}
