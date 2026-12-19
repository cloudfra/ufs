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

package buffile

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"sync"
	"time"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ File = (*localFile)(nil)

// localFile is a [File] whose content is a temporary file the operating
// system created. Close removes that file, so a driver embedding this handle
// persists the content with TakeDirty before it calls Close.
type localFile struct {
	mu      sync.Mutex
	path    string
	tmp     *os.File
	mode    fs.FileMode
	modTime time.Time

	// dirty marks that content has been written since the file was opened
	// (or since the last TakeDirty). The temporary file itself is always
	// up to date; this flag only says a driver has not persisted it yet.
	dirty bool

	// closed records that Close ran, which for this handle also means the
	// temporary file is gone.
	closed bool
}

// NewLocalFileCopy returns a [File] holding a copy of everything io.Copy reads
// from r in a temporary file, created by [os.CreateTemp] and removed by
// Close. On failure r is left as io.Copy left it and nothing is left behind
// in the temporary directory.
func NewLocalFileCopy(path string, r io.Reader, mode fs.FileMode, modTime time.Time) (File, error) {
	tmp, err := osutil.CreateTemp("", "ufs-buffile-*.tmp")
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(tmp, r); err != nil {
		closeErr := tmp.Close()
		removeErr := osutil.Remove(tmp.Name())
		return nil, ufserrors.Join(err, closeErr, removeErr)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		closeErr := tmp.Close()
		removeErr := osutil.Remove(tmp.Name())
		return nil, ufserrors.Join(err, closeErr, removeErr)
	}
	return &localFile{path: path, tmp: tmp, mode: mode, modTime: modTime}, nil
}

// Close removes the temporary file holding the content and marks the handle
// spent. Closing an already closed File does nothing.
func (f *localFile) Close() error {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return nil
	}
	f.closed = true
	err := f.tmp.Close()
	if rmErr := osutil.Remove(f.tmp.Name()); err == nil {
		err = rmErr
	}
	f.mu.Unlock()
	return err
}

// Path returns the path the file was opened with.
func (f *localFile) Path() string {
	return f.path
}

// Closed reports whether Close has run.
func (f *localFile) Closed() bool {
	f.mu.Lock()
	closed := f.closed
	f.mu.Unlock()
	return closed
}

// checkClosedLocked returns the error a closed handle gives for op, or nil
// while the handle is open. f.mu must be held.
func (f *localFile) checkClosedLocked(op types.OpType) error {
	if !f.closed {
		return nil
	}
	return ufserrors.NewPathError(op, f.path, fs.ErrClosed)
}

// Stat returns the file's current name, size, mode and modification time. It
// keeps answering after Close, like the memory handle's Seek does: the
// embedding driver may still be asking while it persists what the handle
// buffered.
func (f *localFile) Stat() (fs.FileInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return types.NewFileInfo(path.Base(f.path), 0, f.mode, f.modTime), nil
	}
	size, err := f.tmp.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, ufserrors.NewPathError(types.OpStat, f.path, err)
	}
	return types.NewFileInfo(path.Base(f.path), size, f.mode, f.modTime), nil
}

// Read reads from the current offset of the temporary file and advances it.
// [io.EOF] at the end comes back exactly as the temporary file reports it;
// any other error is wrapped with the path the File was opened with.
func (f *localFile) Read(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkClosedLocked(types.OpRead); err != nil {
		return 0, err
	}
	n, err := f.tmp.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		return n, ufserrors.NewPathError(types.OpRead, f.path, err)
	}
	return n, err
}

// ReadAt reads len(p) bytes starting at off without moving the temporary
// file's offset, reporting [io.EOF] only when it came up short and no error
// when a read fills p exactly at the end, exactly as [os.File.ReadAt] does.
// Any error other than [io.EOF] is wrapped with the path the File was opened
// with.
func (f *localFile) ReadAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkClosedLocked(types.OpReadAt); err != nil {
		return 0, err
	}
	n, err := f.tmp.ReadAt(p, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return n, ufserrors.NewPathError(types.OpReadAt, f.path, err)
	}
	return n, err
}

// Seek sets the offset of the temporary file for the next Read or Write.
// Seeking past the end is allowed; seeking before the start or seeking after
// Close returns the error [os.File.Seek] gives for the same case. An unknown
// whence is refused here rather than left to the OS, whose seek validates it
// unevenly across platforms: this keeps both buffile implementations answering
// the same way.
func (f *localFile) Seek(offset int64, whence int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkClosedLocked(types.OpSeek); err != nil {
		return 0, err
	}
	switch whence {
	case io.SeekStart, io.SeekCurrent, io.SeekEnd:
	default:
		return 0, ufserrors.NewPathError(types.OpSeek, f.path, fmt.Errorf("offset=%d whence=%d: invalid whence: %w", offset, whence, fs.ErrInvalid))
	}
	newOffset, err := f.tmp.Seek(offset, whence)
	if err != nil {
		return 0, ufserrors.NewPathError(types.OpSeek, f.path, err)
	}
	return newOffset, nil
}

// Write writes p at the current offset of the temporary file, overwriting
// existing bytes or extending the file (zero-filling any gap left by a Seek
// past the end), and marks the file dirty.
func (f *localFile) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkClosedLocked(types.OpWrite); err != nil {
		return 0, err
	}
	n, err := f.tmp.Write(p)
	if err != nil {
		return n, ufserrors.NewPathError(types.OpWrite, f.path, err)
	}
	if n > 0 {
		f.dirty = true
	}
	return n, nil
}

// WriteString is like [localFile.Write] but takes a string.
func (f *localFile) WriteString(s string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkClosedLocked(types.OpWrite); err != nil {
		return 0, err
	}
	n, err := f.tmp.WriteString(s)
	if err != nil {
		return n, ufserrors.NewPathError(types.OpWrite, f.path, err)
	}
	if n > 0 {
		f.dirty = true
	}
	return n, nil
}

// WriteAt writes p starting at off of the temporary file without moving its
// offset, extending the file and zero-filling any gap before off, as
// [os.File.WriteAt] does.
func (f *localFile) WriteAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkClosedLocked(types.OpWrite); err != nil {
		return 0, err
	}
	n, err := f.tmp.WriteAt(p, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return n, ufserrors.NewPathError(types.OpWrite, f.path, err)
	}
	if n > 0 {
		f.dirty = true
	}
	return n, err
}

// Truncate changes the temporary file to size bytes, extending it with zeros
// when size reaches past the end, and leaves its offset where it stands, as
// [os.File.Truncate] does.
func (f *localFile) Truncate(size int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkClosedLocked(types.OpTruncate); err != nil {
		return err
	}
	if err := f.tmp.Truncate(size); err != nil {
		return ufserrors.NewPathError(types.OpTruncate, f.path, err)
	}
	f.dirty = true
	return nil
}

// TakeDirty reports whether the file has been written since it was opened or
// since the last TakeDirty. If it has, TakeDirty stamps the file with
// modTime, clears the dirty flag, and returns a copy of the temporary file's
// content and the file's mode for the caller to persist. Reading the
// temporary file does not move its offset.
func (f *localFile) TakeDirty(modTime time.Time) (content []byte, mode fs.FileMode, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.dirty {
		return nil, 0, false
	}
	content, err := f.contentLocked()
	if err != nil {
		return nil, 0, false
	}
	mode = f.mode
	f.modTime = modTime
	f.dirty = false
	return content, mode, true
}

// MarkDirty flags the file as modified so the next [localFile.TakeDirty]
// returns its content again.
func (f *localFile) MarkDirty() {
	f.mu.Lock()
	f.dirty = true
	f.mu.Unlock()
}

// contentLocked reads the whole temporary file without disturbing its
// offset. f.mu must be held.
func (f *localFile) contentLocked() (content []byte, err error) {
	offset, err := f.tmp.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, ufserrors.NewPathError(types.OpSeek, f.path, err)
	}
	defer func() {
		if _, seekErr := f.tmp.Seek(offset, io.SeekStart); err == nil && seekErr != nil {
			err = ufserrors.NewPathError(types.OpSeek, f.path, seekErr)
		}
	}()
	if _, err := f.tmp.Seek(0, io.SeekStart); err != nil {
		return nil, ufserrors.NewPathError(types.OpSeek, f.path, err)
	}
	content, err = io.ReadAll(f.tmp)
	if err != nil {
		return nil, ufserrors.NewPathError(types.OpRead, f.path, err)
	}
	return content, nil
}
