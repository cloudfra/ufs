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

package host

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"github.com/cloudfra/ufs/ops"
)

// utf16Str is a pointer to a null-terminated UTF-16 string (Windows LPCWSTR).
type utf16Str = *uint16

// HRESULT constants returned from ProjFS callbacks.
const (
	hresultOK           = 0          // S_OK
	hresultFileNotFound = 0x80070002 // HRESULT_FROM_WIN32(ERROR_FILE_NOT_FOUND)
	hresultAccessDenied = 0x80070005 // HRESULT_FROM_WIN32(ERROR_ACCESS_DENIED)
	hresultNotSupported = 0x80070032 // HRESULT_FROM_WIN32(ERROR_NOT_SUPPORTED)
	hresultFileExists   = 0x80070050 // HRESULT_FROM_WIN32(ERROR_FILE_EXISTS)
	hresultDirNotEmpty  = 0x80070091 // HRESULT_FROM_WIN32(ERROR_DIR_NOT_EMPTY)
	hresultOutOfMemory  = 0x8007000E // HRESULT_FROM_WIN32(ERROR_OUTOFMEMORY)
	hresultFail         = 0x80004005 // E_FAIL
)

func hresultName(hr uintptr) string {
	switch hr {
	case hresultOK:
		return "S_OK"
	case hresultFileNotFound:
		return "FILE_NOT_FOUND"
	case hresultAccessDenied:
		return "ACCESS_DENIED"
	case hresultNotSupported:
		return "NOT_SUPPORTED"
	case hresultFileExists:
		return "FILE_EXISTS"
	case hresultDirNotEmpty:
		return "DIR_NOT_EMPTY"
	case hresultOutOfMemory:
		return "OUT_OF_MEMORY"
	case hresultFail:
		return "E_FAIL"
	default:
		return fmt.Sprintf("0x%08X", hr)
	}
}

func notificationName(n uint32) string {
	switch n {
	case prjNotificationFileOpened:
		return "FILE_OPENED"
	case prjNotificationNewFileCreated:
		return "NEW_FILE_CREATED"
	case prjNotificationFileOverwritten:
		return "FILE_OVERWRITTEN"
	case prjNotificationPreDelete:
		return "PRE_DELETE"
	case prjNotificationPreRename:
		return "PRE_RENAME"
	case prjNotificationPreSetHardlink:
		return "PRE_SET_HARDLINK"
	case prjNotificationFileRenamed:
		return "FILE_RENAMED"
	case prjNotificationHardlinkCreated:
		return "HARDLINK_CREATED"
	case prjNotificationFileHandleClosedNoModification:
		return "HANDLE_CLOSED_NO_MOD"
	case prjNotificationFileHandleClosedFileModified:
		return "HANDLE_CLOSED_MODIFIED"
	case prjNotificationFileHandleClosedFileDeleted:
		return "HANDLE_CLOSED_DELETED"
	case prjNotificationFilePreConvertToFull:
		return "PRE_CONVERT_TO_FULL"
	default:
		return fmt.Sprintf("UNKNOWN(0x%08X)", n)
	}
}

// projfsPath converts a ProjFS backslash-relative path to a forward-slash
// fs.ValidPath. ProjFS passes nil for the root directory.
func projfsPath(name utf16Str) string {
	if name == nil {
		return pathutil.CwdPath
	}
	p := strings.ReplaceAll(windows.UTF16PtrToString(name), `\`, "/")
	if p == "" {
		// ProjFS names the mounted root with an empty path, which is not a
		// valid fs.ValidPath name; the root is "." for the backing fsys.
		return pathutil.CwdPath
	}
	return p
}

func cbDataAttrs(callbackData *prjCallbackData) []any {
	p := projfsPath(callbackData.FilePathName)
	var rawPath string
	if callbackData.FilePathName != nil {
		rawPath = windows.UTF16PtrToString(callbackData.FilePathName)
	} else {
		rawPath = "<nil>"
	}
	attrs := []any{
		"path", p,
		"rawPath", rawPath,
		"cbDataSize", callbackData.Size,
		"commandId", callbackData.CommandID,
		"flags", fmt.Sprintf("0x%X", callbackData.Flags),
		"triggeringPID", callbackData.TriggeringProcessID,
	}
	if callbackData.TriggeringProcessImageFileName != nil {
		attrs = append(attrs, "triggeringProcess", windows.UTF16PtrToString(callbackData.TriggeringProcessImageFileName))
	}
	return attrs
}

// projfsHRESULT converts a Go error to a Windows HRESULT for returning from
// ProjFS callbacks.
func projfsHRESULT(err error) uintptr {
	if err == nil {
		return hresultOK
	}
	var hr uintptr
	var perr *projfsError
	var errno windows.Errno
	switch {
	case errors.As(err, &perr):
		// Pass a failed ProjFS call's own HRESULT back to ProjFS.
		hr = uintptr(perr.hresult)
	case errors.As(err, &errno) && errno != 0:
		// A Win32 error from the backing file system, such as the local
		// disk, says more than the fs error it matches: ERROR_PATH_NOT_FOUND
		// is fs.ErrNotExist too, and ERROR_DIR_NOT_EMPTY matches none.
		hr = uintptr(hresultFromWin32(uint32(errno)))
	case errors.Is(err, ufserrors.ErrDirNotEmpty):
		hr = hresultDirNotEmpty
	case errors.Is(err, fs.ErrNotExist):
		hr = hresultFileNotFound
	case errors.Is(err, fs.ErrPermission):
		hr = hresultAccessDenied
	case errors.Is(err, fs.ErrExist):
		hr = hresultFileExists
	default:
		hr = hresultFail
	}
	slog.Debug("projfs: error→HRESULT mapping", "error", err, "errorType", fmt.Sprintf("%T", err), "hresult", hresultName(hr))
	return hr
}

// projfsEnumSession holds state for an in-progress directory enumeration.
type projfsEnumSession struct {
	path string

	// mu guards the cursor. ProjFS calls back on its own thread pool, and
	// nothing serializes the GetDirEnum calls of one enumeration: a directory
	// handle opened for overlapped I/O can have two queries in flight, which
	// would otherwise hand out an entry twice or skip one.
	mu      sync.Mutex
	entries []fs.DirEntry
	index   int
}

// projfsMountServer implements MountServer using ProjFS.
type projfsMountServer struct {
	fsys types.ReadFS
	// wfs is fsys when it is writable and nil otherwise. A writable mount
	// passes the changes made on the host on to it (see notificationMask).
	wfs          types.WriteFS
	mountPath    string
	nsCtx        uintptr // PRJ_NAMESPACE_VIRTUALIZATION_CONTEXT
	id           uintptr // instance context, see projfsServers
	enumSessions sync.Map
	done         chan struct{}
	closeOnce    sync.Once
	volume       *volume

	// GetFileData names a file by its path when its placeholder was created,
	// even after a rename, so every file placeholder carries an ID in its
	// ContentID and files maps that ID to the file's current path in fsys.
	files placeholderFiles

	// writeMu serializes passing new and modified files on to wfs: ProjFS
	// notifies on its own thread pool, so the closes of two handles that
	// modified one file could otherwise copy into it at once and leave the
	// older content last.
	writeMu sync.Mutex
}

// filePath returns the current path of the file placeholder that ProjFS
// asks for data for, or its FilePathName when it carries no known ID.
func (s *projfsMountServer) filePath(callbackData *prjCallbackData) string {
	if v := callbackData.VersionInfo; v != nil {
		if p, ok := s.files.path(binary.LittleEndian.Uint64(v.ContentID[:])); ok {
			return p
		}
	}
	return projfsPath(callbackData.FilePathName)
}

// notificationMask returns the notifications the mount registers for. A
// read-only mount denies every change it is asked about before it happens:
// deletes, renames, hard links and writes to projected files. ProjFS has no
// notification before a file or directory is created, so on a read-only
// mount those still happen on the host alone. A writable mount passes
// deletes, renames, new files and directories and written file content on
// to the mounted file system.
func notificationMask(writable bool) uint32 {
	// Hard links are refused either way: the second name would only exist
	// on the host, and written content is passed on under one name only.
	mask := uint32(prjNotifyPreDelete | prjNotifyPreRename | prjNotifyPreSetHardlink)
	if !writable {
		return mask | prjNotifyFilePreConvertToFull
	}
	return mask | prjNotifyNewFileCreated | prjNotifyFileOverwritten | prjNotifyFileHandleClosedFileModified
}

var (
	cbStartDirEnum   uintptr
	cbEndDirEnum     uintptr
	cbGetDirEnum     uintptr
	cbGetPlaceholder uintptr
	cbGetFileData    uintptr
	cbQueryFileName  uintptr
	cbNotification   uintptr
	cbCancelCommand  uintptr

	cbOnce sync.Once
)

func initCallbacks() {
	cbOnce.Do(func() {
		cbStartDirEnum = windows.NewCallback(startDirEnumCB)
		cbEndDirEnum = windows.NewCallback(endDirEnumCB)
		cbGetDirEnum = windows.NewCallback(getDirEnumCB)
		cbGetPlaceholder = windows.NewCallback(getPlaceholderCB)
		cbGetFileData = windows.NewCallback(getFileDataCB)
		cbQueryFileName = windows.NewCallback(queryFileNameCB)
		cbNotification = windows.NewCallback(notificationCB)
		cbCancelCommand = windows.NewCallback(cancelCommandCB)
	})
}

// projfsServers maps the instance context that ProjFS passes to every
// callback to its server. ProjFS keeps the context in memory Go does not
// manage, where a Go pointer must not be stored (and turning it back into one
// fails checkptr), so the context is an ID instead.
var (
	projfsServers      sync.Map // uintptr → *projfsMountServer
	projfsLastServerID atomic.Uintptr
)

// serverFromContext returns the server of a callback, or nil once it is
// closed.
func serverFromContext(callbackData *prjCallbackData) *projfsMountServer {
	v, ok := projfsServers.Load(callbackData.InstanceContext)
	if !ok {
		slog.Error("projfs: callback for an unknown or closed mount", cbDataAttrs(callbackData)...)
		return nil
	}
	return v.(*projfsMountServer)
}

func startDirEnumCB(callbackData *prjCallbackData, enumerationID *windows.GUID) uintptr {
	s := serverFromContext(callbackData)
	if s == nil {
		return hresultFail
	}
	p := projfsPath(callbackData.FilePathName)
	slog.Debug("projfs: StartDirEnum", append(cbDataAttrs(callbackData), "enumId", enumerationID)...)
	s.enumSessions.Store(*enumerationID, &projfsEnumSession{path: p})
	slog.Debug("projfs: StartDirEnum complete", "path", p, "result", "S_OK")
	return 0
}

func endDirEnumCB(callbackData *prjCallbackData, enumerationID *windows.GUID) uintptr {
	s := serverFromContext(callbackData)
	if s == nil {
		return hresultFail
	}
	slog.Debug("projfs: EndDirEnum", append(cbDataAttrs(callbackData), "enumId", enumerationID)...)
	s.enumSessions.Delete(*enumerationID)
	return 0
}

func getDirEnumCB(callbackData *prjCallbackData, enumerationID *windows.GUID, searchExpression *uint16, dirEntryBufferHandle uintptr) uintptr {
	s := serverFromContext(callbackData)
	if s == nil {
		return hresultFail
	}
	v, ok := s.enumSessions.Load(*enumerationID)
	if !ok {
		slog.Error("projfs: GetDirEnum session not found", append(cbDataAttrs(callbackData), "enumId", enumerationID)...)
		return hresultFail
	}
	session := v.(*projfsEnumSession)
	session.mu.Lock()
	defer session.mu.Unlock()

	searchStr := ""
	if searchExpression != nil {
		searchStr = windows.UTF16PtrToString(searchExpression)
	}
	slog.Debug("projfs: GetDirEnum", append(cbDataAttrs(callbackData),
		"enumId", enumerationID,
		"search", searchStr,
		"sessionPath", session.path,
		"sessionIndex", session.index,
		"hasEntries", session.entries != nil,
	)...)

	isRestart := callbackData.Flags&prjCBDataFlagRestartScan != 0
	returnSingleEntry := callbackData.Flags&prjCBDataFlagReturnSingleEntry != 0
	if session.entries == nil || isRestart {
		slog.Debug("projfs: GetDirEnum reading directory", "path", session.path, "isRestart", isRestart, "returnSingleEntry", returnSingleEntry)
		entries, err := s.fsys.ReadDir(session.path)
		if err != nil {
			hr := projfsHRESULT(err)
			slog.Error("projfs: GetDirEnum ReadDir failed", "path", session.path, "error", err, "hresult", hresultName(hr))
			return hr
		}
		slog.Debug("projfs: GetDirEnum ReadDir returned", "path", session.path, "count", len(entries))
		sort.Slice(entries, func(i, j int) bool {
			a, err := windows.UTF16PtrFromString(entries[i].Name())
			if err != nil {
				slog.Warn("projfs: UTF16PtrFromString() failed", "name", entries[i].Name(), "error", err)
			}
			b, err := windows.UTF16PtrFromString(entries[j].Name())
			if err != nil {
				slog.Warn("projfs: UTF16PtrFromString() failed", "name", entries[j].Name(), "error", err)
			}
			return prjFileNameCompare(a, b) < 0
		})
		session.entries = entries
		session.index = 0
	}

	filled := 0
	skippedInfo := 0
	skippedName := 0
	skippedFilter := 0
	for session.index < len(session.entries) {
		e := session.entries[session.index]
		info, err := projectedInfo(s.fsys, session.path, e)
		if err != nil {
			slog.Warn("projfs: GetDirEnum entry Info() failed", "name", e.Name(), "error", err)
			session.index++
			skippedInfo++
			continue
		}

		namePtr, err := windows.UTF16PtrFromString(e.Name())
		if err != nil {
			slog.Warn("projfs: GetDirEnum UTF16 conversion failed", "name", e.Name(), "error", err)
			session.index++
			skippedName++
			continue
		}

		if searchExpression != nil && !prjFileNameMatch(namePtr, searchExpression) {
			session.index++
			skippedFilter++
			continue
		}

		fbi := prjFileBasicInfo{
			FileSize:       info.Size(),
			CreationTime:   goTimeToFiletime(info.ModTime()),
			LastAccessTime: goTimeToFiletime(info.ModTime()),
			LastWriteTime:  goTimeToFiletime(info.ModTime()),
			ChangeTime:     goTimeToFiletime(info.ModTime()),
		}
		if info.IsDir() {
			fbi.IsDirectory = 1
			fbi.FileAttributes = 0x10 // FILE_ATTRIBUTE_DIRECTORY
		} else {
			fbi.FileAttributes = 0x80 // FILE_ATTRIBUTE_NORMAL
		}

		slog.Debug("projfs: GetDirEnum filling entry",
			"name", e.Name(),
			"isDir", info.IsDir(),
			"size", info.Size(),
			"mode", info.Mode(),
			"modTime", info.ModTime(),
			"fileAttributes", fmt.Sprintf("0x%X", fbi.FileAttributes),
		)

		if err := prjFillDirEntryBuffer(namePtr, &fbi, dirEntryBufferHandle); err != nil {
			// A full buffer ends this batch and ProjFS calls again for the
			// rest, unless not even one entry fit, which it must be told.
			if filled > 0 && errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
				slog.Debug("projfs: GetDirEnum buffer full", "filledSoFar", filled, "remaining", len(session.entries)-session.index)
				break
			}
			hr := projfsHRESULT(err)
			slog.Error("projfs: GetDirEnum FillDirEntryBuffer failed", "path", session.path, "name", e.Name(), "error", err, "hresult", hresultName(hr))
			return hr
		}
		filled++
		session.index++
		if returnSingleEntry {
			break
		}
	}
	slog.Debug("projfs: GetDirEnum complete",
		"path", session.path,
		"filled", filled,
		"skippedInfo", skippedInfo,
		"skippedName", skippedName,
		"skippedFilter", skippedFilter,
		"sessionIndex", session.index,
		"totalEntries", len(session.entries),
	)
	return 0
}

func getPlaceholderCB(callbackData *prjCallbackData) uintptr {
	s := serverFromContext(callbackData)
	if s == nil {
		return hresultFail
	}
	p := projfsPath(callbackData.FilePathName)

	slog.Debug("projfs: GetPlaceholder", cbDataAttrs(callbackData)...)

	fi, err := s.fsys.Stat(p)
	if err != nil {
		hr := projfsHRESULT(err)
		slog.Error("projfs: GetPlaceholder Stat failed", "path", p, "error", err, "hresult", hresultName(hr))
		return hr
	}

	slog.Debug("projfs: GetPlaceholder stat result",
		"path", p,
		"isDir", fi.IsDir(),
		"size", fi.Size(),
		"mode", fi.Mode(),
		"modTime", fi.ModTime(),
	)

	info := prjPlaceholderInfo{}
	info.FileBasicInfo.FileSize = fi.Size()
	info.FileBasicInfo.CreationTime = goTimeToFiletime(fi.ModTime())
	info.FileBasicInfo.LastAccessTime = goTimeToFiletime(fi.ModTime())
	info.FileBasicInfo.LastWriteTime = goTimeToFiletime(fi.ModTime())
	info.FileBasicInfo.ChangeTime = goTimeToFiletime(fi.ModTime())
	if fi.IsDir() {
		info.FileBasicInfo.IsDirectory = 1
		info.FileBasicInfo.FileAttributes = 0x10 // FILE_ATTRIBUTE_DIRECTORY
	} else {
		info.FileBasicInfo.FileAttributes = 0x80 // FILE_ATTRIBUTE_NORMAL
		binary.LittleEndian.PutUint64(info.VersionInfo.ContentID[:], s.files.add(p))
	}

	slog.Debug("projfs: GetPlaceholder writing placeholder",
		"path", p,
		"fileAttributes", fmt.Sprintf("0x%X", info.FileBasicInfo.FileAttributes),
		"isDirectory", info.FileBasicInfo.IsDirectory,
		"fileSize", info.FileBasicInfo.FileSize,
		"placeholderInfoSize", unsafe.Sizeof(info),
	)

	if err := prjWritePlaceholderInfo(callbackData.NamespaceVirtualizationContext, callbackData.FilePathName, &info, uint32(unsafe.Sizeof(info))); err != nil {
		hr := projfsHRESULT(err)
		slog.Error("projfs: GetPlaceholder WritePlaceholderInfo failed", "path", p, "error", err, "hresult", hresultName(hr))
		return hr
	}
	slog.Debug("projfs: GetPlaceholder complete", "path", p, "result", "S_OK")
	return 0
}

func getFileDataCB(callbackData *prjCallbackData, byteOffset uint64, length uint32) uintptr {
	s := serverFromContext(callbackData)
	if s == nil {
		return hresultFail
	}
	p := s.filePath(callbackData)

	slog.Debug("projfs: GetFileData", append(cbDataAttrs(callbackData),
		"byteOffset", byteOffset,
		"length", length,
	)...)

	f, err := s.fsys.Open(p)
	if err != nil {
		hr := projfsHRESULT(err)
		slog.Error("projfs: GetFileData Open failed", "path", p, "error", err, "hresult", hresultName(hr))
		return hr
	}
	defer func() {
		if err := f.Close(); err != nil {
			slog.Warn("projfs: GetFileData close failed", "path", p, "error", err)
		}
	}()

	slog.Debug("projfs: GetFileData file opened",
		"path", p,
		"fileType", fmt.Sprintf("%T", f),
		"implementsReaderAt", func() bool { _, ok := f.(io.ReaderAt); return ok }(),
		"implementsSeeker", func() bool { _, ok := f.(io.Seeker); return ok }(),
	)

	buf := prjAllocateAlignedBuffer(callbackData.NamespaceVirtualizationContext, uint64(length))
	if buf == nil {
		slog.Error("projfs: GetFileData AllocateAlignedBuffer returned nil", "path", p, "length", length)
		return hresultOutOfMemory
	}
	defer prjFreeAlignedBuffer(buf)

	// buf holds exactly `length` bytes, so the view is in bounds by construction.
	//nolint:gosec // FFI: interpret the ProjFS-allocated buffer as a byte slice
	dest := unsafe.Slice((*byte)(buf), length)

	var n int
	var readMethod string
	off := clampToInt64(byteOffset)
	if ra, ok := f.(io.ReaderAt); ok {
		readMethod = "ReaderAt"
		n, err = ra.ReadAt(dest, off)
	} else if seeker, ok := f.(io.Seeker); ok {
		readMethod = "Seeker"
		if _, err = seeker.Seek(off, io.SeekStart); err != nil {
			slog.Error("projfs: GetFileData Seek failed", "path", p, "offset", byteOffset, "error", err)
			return projfsHRESULT(err)
		}
		n, err = io.ReadFull(f, dest)
	} else if byteOffset == 0 {
		readMethod = "ReadFull"
		n, err = io.ReadFull(f, dest)
	} else {
		slog.Error("projfs: GetFileData no read method for non-zero offset", "path", p, "offset", byteOffset)
		return hresultFail
	}

	slog.Debug("projfs: GetFileData read result",
		"path", p,
		"method", readMethod,
		"bytesRead", n,
		"requestedLength", length,
		"offset", byteOffset,
		"error", err,
	)

	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		hr := projfsHRESULT(err)
		slog.Error("projfs: GetFileData read failed", "path", p, "error", err, "hresult", hresultName(hr))
		return hr
	}

	if err := prjWriteFileData(callbackData.NamespaceVirtualizationContext, &callbackData.DataStreamID, buf, byteOffset, clampToUint32(n)); err != nil {
		hr := projfsHRESULT(err)
		slog.Error("projfs: GetFileData WriteFileData failed", "path", p, "error", err, "bytesWritten", n, "hresult", hresultName(hr))
		return hr
	}
	slog.Debug("projfs: GetFileData complete", "path", p, "bytesWritten", n, "result", "S_OK")
	return 0
}

func queryFileNameCB(callbackData *prjCallbackData) uintptr {
	s := serverFromContext(callbackData)
	if s == nil {
		return hresultFail
	}
	p := projfsPath(callbackData.FilePathName)
	slog.Debug("projfs: QueryFileName", cbDataAttrs(callbackData)...)
	if _, err := s.fsys.Stat(p); err != nil {
		hr := projfsHRESULT(err)
		slog.Debug("projfs: QueryFileName not found", "path", p, "error", err, "hresult", hresultName(hr))
		return hr
	}
	slog.Debug("projfs: QueryFileName found", "path", p)
	return 0
}

func notificationCB(callbackData *prjCallbackData, isDirectory uint8, notification uint32, destinationFileName utf16Str, _ uintptr) uintptr {
	destName := ""
	if destinationFileName != nil {
		destName = windows.UTF16PtrToString(destinationFileName)
	}
	// Only the notifications registered in mount() reach this callback, so these
	// stay at Info: whether a notification arrived at all is the first thing to
	// check when a denied operation is not denied, and CI does not capture Debug.
	slog.Info("projfs: Notification", append(cbDataAttrs(callbackData),
		"notification", notificationName(notification),
		"notificationRaw", fmt.Sprintf("0x%08X", notification),
		"isDirectory", isDirectory != 0,
		"destinationFileName", destName,
	)...)

	s := serverFromContext(callbackData)
	if s == nil {
		return hresultFail
	}
	hr := s.notify(callbackData.FilePathName, isDirectory != 0, notification, destinationFileName)
	slog.Info("projfs: Notification handled",
		"path", projfsPath(callbackData.FilePathName),
		"notification", notificationName(notification),
		"result", hresultName(hr),
	)
	return hr
}

// notify handles one of the notifications of notificationMask for name.
// Only the result of a pre-operation notification matters: an error denies
// the operation, and ProjFS ignores what a post-operation one returns.
func (s *projfsMountServer) notify(name utf16Str, isDir bool, notification uint32, destinationFileName utf16Str) uintptr {
	switch notification {
	case prjNotificationPreRename:
		return s.preRename(name, destinationFileName)
	case prjNotificationPreDelete:
		return s.preDelete(name)
	case prjNotificationPreSetHardlink:
		return hresultNotSupported
	case prjNotificationFilePreConvertToFull:
		// Registered only on a read-only mount: deny writing a projected
		// file, which would otherwise change it on the host alone.
		return hresultAccessDenied
	case prjNotificationNewFileCreated, prjNotificationFileOverwritten:
		s.created(name, isDir)
	case prjNotificationFileHandleClosedFileModified:
		if !isDir {
			s.modified(name)
		}
	}
	return hresultOK
}

// isOutsideName reports whether name, as ProjFS passes it to a notification,
// is empty, which names something outside the virtualization root. It is
// checked before projfsPath, which maps an empty name to the root.
func isOutsideName(name utf16Str) bool {
	return name == nil || *name == 0
}

// preRename renames oldName to newName, both relative to the virtualization
// root, in the backing file system with [ops.Rename], before ProjFS moves its
// local copy; a failure denies the rename. It is denied when the backing file
// system is read-only and when either name is outside the virtualization root,
// where ProjFS passes an empty name. Like [ops.Rename], it never replaces an
// existing file. The renamed file placeholders are then read from their new
// path (see files).
func (s *projfsMountServer) preRename(oldName, newName utf16Str) uintptr {
	if s.wfs == nil || isOutsideName(oldName) || isOutsideName(newName) {
		return hresultAccessDenied
	}
	oldPath, newPath := projfsPath(oldName), projfsPath(newName)
	if err := ops.Rename(s.wfs, oldPath, newPath); err != nil {
		return projfsHRESULT(err)
	}
	s.files.rename(oldPath, newPath)
	return hresultOK
}

// preDelete removes name from the backing file system before ProjFS deletes
// it on the host, so that a failure, such as a directory that still has
// children in the backing file system, denies the delete. It is denied on a
// read-only mount. A name the backing file system does not have was only on
// the host, and may be deleted. As with a rename, the backing file system is
// changed first because only its answer can deny the delete; should the host
// not delete the name after all (a delete disposition that is taken back),
// the host keeps a copy that the backing file system no longer has.
func (s *projfsMountServer) preDelete(name utf16Str) uintptr {
	if s.wfs == nil || isOutsideName(name) {
		return hresultAccessDenied
	}
	p := projfsPath(name)
	if err := removeFromBacking(s.wfs, p); err != nil {
		return projfsHRESULT(err)
	}
	s.files.remove(p)
	return hresultOK
}

// created makes the file or directory just created on the host at name in
// the backing file system too, or empties the backing file a host overwrite
// (CREATE_ALWAYS, TRUNCATE_EXISTING) emptied. The content the handle writes
// follows when it is closed (see modified). Both are post-operation
// notifications, so a failure cannot undo what the host did and is logged.
func (s *projfsMountServer) created(name utf16Str, isDir bool) {
	if s.wfs == nil || isOutsideName(name) {
		return
	}
	p := projfsPath(name)
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := createInBacking(s.wfs, p, isDir); err != nil {
		slog.Warn("projfs: cannot create the new host file in the mounted file system", "path", p, "isDirectory", isDir, "error", err)
	}
}

// modified copies the file name from the host to the backing file system once
// a handle that changed its content is closed. The file is a full file by
// then, not a placeholder, and ProjFS neither calls back nor notifies for the
// provider's own I/O, so reading it here cannot recurse. A failure is logged,
// as for created.
func (s *projfsMountServer) modified(name utf16Str) {
	if s.wfs == nil || isOutsideName(name) {
		return
	}
	p := projfsPath(name)
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	src, err := osutil.Open(filepath.Join(s.mountPath, filepath.FromSlash(p)))
	if err != nil {
		slog.Warn("projfs: cannot open the modified host file", "path", p, "error", err)
		return
	}
	defer func() {
		if err := src.Close(); err != nil {
			slog.Warn("projfs: cannot close the modified host file", "path", p, "error", err)
		}
	}()
	if err := writeBack(s.wfs, p, src); err != nil {
		slog.Warn("projfs: cannot write the modified host file to the mounted file system", "path", p, "error", err)
	}
}

func cancelCommandCB(callbackData *prjCallbackData) uintptr {
	slog.Debug("projfs: CancelCommand", cbDataAttrs(callbackData)...)
	return 0
}

// volumeLimit is zero because starting ProjFS virtualization runs no helper
// process, so volumes here cannot block on each other.
const volumeLimit = 0

func mount(ctx context.Context, fsys types.ReadFS, mountPath string) (MountServer, error) {
	slog.Info("projfs: mount starting",
		"mountPath", mountPath,
		"fsysType", fmt.Sprintf("%T", fsys),
	)

	// Log mount path state before we touch it — critical for diagnosing "directory inaccessible".
	if fi, err := osutil.Stat(mountPath); err != nil {
		slog.Warn("projfs: mount path Stat failed", "mountPath", mountPath, "error", err)
	} else {
		slog.Info("projfs: mount path exists",
			"mountPath", mountPath,
			"isDir", fi.IsDir(),
			"mode", fi.Mode(),
			"modTime", fi.ModTime(),
		)
	}
	if entries, err := osutil.ReadDir(mountPath); err != nil {
		slog.Warn("projfs: mount path ReadDir failed", "mountPath", mountPath, "error", err)
	} else {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		slog.Info("projfs: mount path contents", "mountPath", mountPath, "count", len(entries), "entries", names)
	}

	// Log struct sizes — a mismatch vs Windows SDK indicates alignment bugs.
	slog.Debug("projfs: struct sizes",
		"prjCallbackData", unsafe.Sizeof(prjCallbackData{}),
		"prjCallbacks", unsafe.Sizeof(prjCallbacks{}),
		"prjPlaceholderInfo", unsafe.Sizeof(prjPlaceholderInfo{}),
		"prjFileBasicInfo", unsafe.Sizeof(prjFileBasicInfo{}),
		"prjNotificationMapping", unsafe.Sizeof(prjNotificationMapping{}),
		"prjStartVirtualizingOptions", unsafe.Sizeof(prjStartVirtualizingOptions{}),
		"prjPlaceholderVersionInfo", unsafe.Sizeof(prjPlaceholderVersionInfo{}),
	)

	if err := projfsAvailable(); err != nil {
		slog.Error("projfs: ProjFS not available", "error", err)
		return nil, err
	}
	slog.Debug("projfs: ProjFS DLL loaded successfully")

	// Log backing FS root listing to verify the FS is functional.
	if rootEntries, err := fsys.ReadDir("."); err != nil {
		slog.Warn("projfs: backing FS ReadDir(\".\") failed", "error", err)
	} else {
		rootNames := make([]string, len(rootEntries))
		for i, e := range rootEntries {
			rootNames[i] = e.Name()
		}
		slog.Info("projfs: backing FS root listing", "count", len(rootEntries), "entries", rootNames)
	}

	initCallbacks()
	slog.Debug("projfs: callbacks initialized",
		"cbStartDirEnum", fmt.Sprintf("0x%X", cbStartDirEnum),
		"cbEndDirEnum", fmt.Sprintf("0x%X", cbEndDirEnum),
		"cbGetDirEnum", fmt.Sprintf("0x%X", cbGetDirEnum),
		"cbGetPlaceholder", fmt.Sprintf("0x%X", cbGetPlaceholder),
		"cbGetFileData", fmt.Sprintf("0x%X", cbGetFileData),
		"cbQueryFileName", fmt.Sprintf("0x%X", cbQueryFileName),
		"cbNotification", fmt.Sprintf("0x%X", cbNotification),
		"cbCancelCommand", fmt.Sprintf("0x%X", cbCancelCommand),
	)

	rootPathPtr, err := windows.UTF16PtrFromString(mountPath)
	if err != nil {
		slog.Error("projfs: UTF16 conversion of mount path failed", "mountPath", mountPath, "error", err)
		return nil, err
	}

	instanceID, err := windows.GenerateGUID()
	if err != nil {
		slog.Error("projfs: GenerateGUID failed", "error", err)
		return nil, err
	}
	slog.Debug("projfs: generated instance GUID", "instanceID", instanceID)

	slog.Debug("projfs: marking directory as placeholder", "mountPath", mountPath)
	if err := prjMarkDirectoryAsPlaceholder(rootPathPtr, nil, nil, &instanceID); err != nil {
		slog.Error("projfs: MarkDirectoryAsPlaceholder failed", "mountPath", mountPath, "error", err, "errorType", fmt.Sprintf("%T", err))
		return nil, fmt.Errorf("cannot mark %q as virtualization root: %w", mountPath, err)
	}
	slog.Debug("projfs: directory marked as placeholder", "mountPath", mountPath)

	s := &projfsMountServer{
		fsys:      fsys,
		mountPath: mountPath,
		id:        projfsLastServerID.Add(1),
		done:      make(chan struct{}),
	}
	// Changes are passed on when fsys is a types.WriteFS, as on FUSE, so a
	// file system without a native Rename stays writable.
	if wfs, ok := fsys.(types.WriteFS); ok {
		s.wfs = wfs
	}

	cbs := prjCallbacks{
		StartDirectoryEnumerationCallback: cbStartDirEnum,
		EndDirectoryEnumerationCallback:   cbEndDirEnum,
		GetDirectoryEnumerationCallback:   cbGetDirEnum,
		GetPlaceholderInfoCallback:        cbGetPlaceholder,
		GetFileDataCallback:               cbGetFileData,
		QueryFileNameCallback:             cbQueryFileName,
		NotificationCallback:              cbNotification,
		CancelCommandCallback:             cbCancelCommand,
	}

	notifRoot, err := windows.UTF16PtrFromString("")
	if err != nil {
		slog.Error("projfs: UTF16PtrFromString('') failed", "error", err)
		return nil, err
	}
	notifMapping := prjNotificationMapping{
		NotificationBitMask: notificationMask(s.wfs != nil),
		NotificationRoot:    notifRoot,
	}

	opts := prjStartVirtualizingOptions{
		NotificationMappings:      &notifMapping,
		NotificationMappingsCount: 1,
	}

	slog.Debug("projfs: starting virtualization",
		"mountPath", mountPath,
		"notificationBitMask", fmt.Sprintf("0x%X", notifMapping.NotificationBitMask),
		"optsFlags", opts.Flags,
		"optsPoolThreadCount", opts.PoolThreadCount,
		"optsConcurrentThreadCount", opts.ConcurrentThreadCount,
		"optsMappingsCount", opts.NotificationMappingsCount,
		"instanceContext", s.id,
	)
	claimed, err := volumes.claim(mountPath)
	if err != nil {
		projfsServers.Delete(s.id)
		return nil, err
	}
	s.volume = claimed
	projfsServers.Store(s.id, s)
	if err := prjStartVirtualizing(rootPathPtr, &cbs, s.id, &opts, &s.nsCtx); err != nil {
		projfsServers.Delete(s.id)
		claimed.release()
		slog.Error("projfs: StartVirtualizing failed", "mountPath", mountPath, "error", err, "errorType", fmt.Sprintf("%T", err))
		return nil, fmt.Errorf("cannot start ProjFS virtualization at %q: %w", mountPath, err)
	}
	claimed.setServer(s)
	slog.Info("projfs: virtualization started successfully",
		"mountPath", mountPath,
		"nsCtx", fmt.Sprintf("0x%X", s.nsCtx),
	)

	go func() {
		<-ctx.Done()
		slog.Info("projfs: context canceled, closing mount", "mountPath", mountPath)
		if err := s.Close(); err != nil {
			slog.Warn("projfs: close on context cancel failed", "mountPath", mountPath, "error", err)
		}
	}()

	return s, nil
}

func (s *projfsMountServer) Close() error {
	s.closeOnce.Do(func() {
		slog.Info("projfs: stopping virtualization", "nsCtx", fmt.Sprintf("0x%X", s.nsCtx))
		// PrjStopVirtualizing waits for running callbacks, so none can use
		// the server once it is unregistered.
		prjStopVirtualizing(s.nsCtx)
		projfsServers.Delete(s.id)
		s.volume.release()
		close(s.done)
		slog.Info("projfs: virtualization stopped")
	})
	return nil
}

func (s *projfsMountServer) Wait() {
	<-s.done
}
