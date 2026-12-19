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
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sync"
	"time"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ File = (*memFile)(nil)

// memFile is a [File] whose content is a memory buffer.
type memFile struct {
	mu      sync.Mutex
	path    string
	content bytes.Buffer
	offset  int64
	mode    fs.FileMode
	modTime time.Time

	// dirty marks that content has been written since the file was opened (or
	// since the last TakeDirty) and has not yet been persisted back to the
	// backing store.
	dirty bool

	// closed records that Close ran, so a handle the caller finished with
	// cannot keep mutating content its driver already persisted.
	closed bool
}

// NewMemFile returns a [File] whose content is populated with path, content, mode
// and modTime. The File takes ownership of content; callers must not modify
// it afterwards.
func NewMemFile(path string, content []byte, mode fs.FileMode, modTime time.Time) File {
	return &memFile{
		path:    path,
		content: *bytes.NewBuffer(content),
		mode:    mode,
		modTime: modTime,
	}
}

// NewMemFileCopy returns a [File] holding a copy of everything ReadAll reads from r.
// On failure r is left as ReadAll left it: the caller still owns it and its
// Close.
func NewMemFileCopy(path string, r io.Reader, mode fs.FileMode, modTime time.Time) (File, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return &memFile{
		path:    path,
		content: *bytes.NewBuffer(data),
		mode:    mode,
		modTime: modTime,
	}, nil
}

// Close marks the handle spent so that its later reads and writes are refused.
// It keeps no content: the embedding driver persists what the handle buffered
// before calling Close. Closing an already closed File does nothing.
func (f *memFile) Close() error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

// Path returns the path the file was opened with.
func (f *memFile) Path() string {
	return f.path
}

// Closed reports whether Close has run.
func (f *memFile) Closed() bool {
	f.mu.Lock()
	closed := f.closed
	f.mu.Unlock()
	return closed
}

// checkClosedLocked returns the error a closed handle gives for op, or nil
// while the handle is open. f.mu must be held.
func (f *memFile) checkClosedLocked(op types.OpType) error {
	if !f.closed {
		return nil
	}
	return ufserrors.NewPathError(op, f.path, fs.ErrClosed)
}

// Stat returns the file's current name, size, mode and modification time. It
// keeps answering after Close, like the memory handle's Seek does: there is
// no closed descriptor behind either, and the embedding driver may still be
// asking while it persists what the handle buffered.
func (f *memFile) Stat() (fs.FileInfo, error) {
	f.mu.Lock()
	info := types.NewFileInfo(path.Base(f.path), int64(f.content.Len()), f.mode, f.modTime)
	f.mu.Unlock()
	return info, nil
}

// Read reads from the current offset and advances it, returning [io.EOF]
// once the offset reaches the end of the content.
func (f *memFile) Read(p []byte) (int, error) {
	f.mu.Lock()
	if err := f.checkClosedLocked(types.OpRead); err != nil {
		f.mu.Unlock()
		return 0, err
	}
	if f.offset >= int64(f.content.Len()) {
		f.mu.Unlock()
		return 0, io.EOF
	}
	n := copy(p, f.content.Bytes()[f.offset:])
	f.offset += int64(n)
	f.mu.Unlock()
	return n, nil
}

// ReadAt reads len(p) bytes starting at off without moving the offset. It
// reports [io.EOF] only when it came up short, and no error when a read
// fills p exactly at the end, as [os.File.ReadAt] does.
func (f *memFile) ReadAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	if err := f.checkClosedLocked(types.OpReadAt); err != nil {
		f.mu.Unlock()
		return 0, err
	}
	if off < 0 {
		f.mu.Unlock()
		return 0, ufserrors.NewPathError(types.OpReadAt, f.path, fmt.Errorf("offset %d is negative: %w", off, fs.ErrInvalid))
	}
	if off >= int64(f.content.Len()) {
		f.mu.Unlock()
		return 0, io.EOF
	}
	n := copy(p, f.content.Bytes()[off:])
	f.mu.Unlock()
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// Seek sets the offset for the next Read or Write. Seeking past the end is
// allowed; seeking before the start returns an error wrapping [fs.ErrInvalid].
// It keeps answering after Close for the reason [memFile.Stat] does.
func (f *memFile) Seek(offset int64, whence int) (int64, error) {
	f.mu.Lock()
	var newOffset int64
	switch whence {
	case io.SeekStart:
		newOffset = offset
	case io.SeekCurrent:
		newOffset = f.offset + offset
	case io.SeekEnd:
		newOffset = int64(f.content.Len()) + offset
	default:
		f.mu.Unlock()
		return 0, ufserrors.NewPathError(types.OpSeek, f.path, fmt.Errorf("offset=%d whence=%d: invalid whence: %w", offset, whence, fs.ErrInvalid))
	}
	if newOffset < 0 {
		f.mu.Unlock()
		return 0, ufserrors.NewPathError(types.OpSeek, f.path, fmt.Errorf("offset=%d whence=%d: position %d is before start of file: %w", offset, whence, newOffset, fs.ErrInvalid))
	}
	f.offset = newOffset
	f.mu.Unlock()
	return newOffset, nil
}

// Write writes p at the current offset, overwriting existing bytes or
// extending the file (zero-filling any gap left by a Seek past the end), and
// marks the file dirty. It never touches the backing store.
func (f *memFile) Write(p []byte) (int, error) {
	f.mu.Lock()
	if err := f.checkClosedLocked(types.OpWrite); err != nil {
		f.mu.Unlock()
		return 0, err
	}
	if len(p) == 0 {
		f.mu.Unlock()
		return 0, nil
	}
	n := copy(f.overwritableLocked(len(p)), p)
	f.content.Write(p[n:])
	f.offset += int64(len(p))
	f.dirty = true
	f.mu.Unlock()
	return len(p), nil
}

// WriteString is like [memFile.Write] but takes a string, avoiding a []byte
// conversion.
func (f *memFile) WriteString(s string) (int, error) {
	f.mu.Lock()
	if err := f.checkClosedLocked(types.OpWrite); err != nil {
		f.mu.Unlock()
		return 0, err
	}
	if len(s) == 0 {
		f.mu.Unlock()
		return 0, nil
	}
	n := copy(f.overwritableLocked(len(s)), s)
	f.content.WriteString(s[n:])
	f.offset += int64(len(s))
	f.dirty = true
	f.mu.Unlock()
	return len(s), nil
}

// WriteAt writes p starting at off without moving the offset, extending the
// file and zero-filling any gap before off, as [os.File.WriteAt] does.
func (f *memFile) WriteAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	if err := f.checkClosedLocked(types.OpWrite); err != nil {
		f.mu.Unlock()
		return 0, err
	}
	if off < 0 {
		f.mu.Unlock()
		return 0, ufserrors.NewPathError(types.OpWrite, f.path, fmt.Errorf("offset %d is negative: %w", off, fs.ErrInvalid))
	}
	if len(p) == 0 {
		f.mu.Unlock()
		return 0, nil
	}
	if off > int64(f.content.Len()) {
		f.writeZerosLocked(off - int64(f.content.Len()))
	}
	n := copy(f.content.Bytes()[off:], p)
	f.content.Write(p[n:])
	f.dirty = true
	f.mu.Unlock()
	return len(p), nil
}

// Truncate changes the content to size bytes, extending it with zeros when
// size reaches past the end, and leaves the offset where it stands, as
// [os.File.Truncate] does.
func (f *memFile) Truncate(size int64) error {
	f.mu.Lock()
	if err := f.checkClosedLocked(types.OpTruncate); err != nil {
		f.mu.Unlock()
		return err
	}
	if size < 0 {
		f.mu.Unlock()
		return ufserrors.NewPathError(types.OpTruncate, f.path, fmt.Errorf("size %d is negative: %w", size, fs.ErrInvalid))
	}
	current := int64(f.content.Len())
	switch {
	case size < current:
		f.content = *bytes.NewBuffer(bytes.Clone(f.content.Bytes()[:size]))
	case size > current:
		f.writeZerosLocked(size - current)
	}
	f.dirty = true
	f.mu.Unlock()
	return nil
}

// TakeDirty reports whether the file has been written since it was opened or
// since the last TakeDirty. If it has, TakeDirty stamps the file with
// modTime, clears the dirty flag, and returns a copy of the content and the
// file's mode for the caller to persist. If persisting fails, the caller
// should call [memFile.MarkDirty] so a later attempt retries the write.
func (f *memFile) TakeDirty(modTime time.Time) (content []byte, mode fs.FileMode, ok bool) {
	f.mu.Lock()
	if !f.dirty {
		f.mu.Unlock()
		return nil, 0, false
	}
	content = bytes.Clone(f.content.Bytes())
	mode = f.mode
	f.modTime = modTime
	f.dirty = false
	f.mu.Unlock()
	return content, mode, true
}

// MarkDirty flags the file as modified so the next [memFile.TakeDirty] returns
// its content again.
func (f *memFile) MarkDirty() {
	f.mu.Lock()
	f.dirty = true
	f.mu.Unlock()
}

// overwritableLocked prepares content for an n-byte write at the current
// offset. It reserves capacity for any growth up front, so the write costs at
// most one allocation, and zero-fills the gap left by a Seek past the end
// (the same sparse-write behavior as os.File). It returns the existing bytes
// in [offset, offset+n) that the caller must overwrite; the caller then
// appends the remainder of its data and advances offset by n. f.mu must be
// held and n must be positive.
func (f *memFile) overwritableLocked(n int) []byte {
	end := f.offset + int64(n)
	if grow := end - int64(f.content.Len()); grow > 0 {
		f.content.Grow(int(grow))
	}
	if gap := f.offset - int64(f.content.Len()); gap > 0 {
		f.writeZerosLocked(gap)
	}
	return f.content.Bytes()[f.offset:min(end, int64(f.content.Len()))]
}

// writeZerosLocked appends n zero bytes to content, from the buffer's own
// spare capacity when it has been reserved. f.mu must be held and n must be
// positive.
func (f *memFile) writeZerosLocked(n int64) {
	f.content.Grow(int(n))
	zeros := f.content.AvailableBuffer()[:n]
	clear(zeros)
	f.content.Write(zeros)
}
