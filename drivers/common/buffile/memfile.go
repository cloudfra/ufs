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
	"io"
	"io/fs"
	"path"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ File = (*memFile)(nil)

// memFile is a [File] whose content is a memory buffer.
//
// There is no operating system behind the buffer, so some synchronization
// has to live here rather than in one: every method is safe to call at the
// same time as any other, the way each call to an [os.File] is, and the
// order of calls that share one position is left to the caller, the same
// as it is for an *os.File shared between goroutines. Only one lock is held
// and only for as long as a method touches the buffer: the read methods
// (Read, ReadAt, Seek and Stat) take it for reading, so they never wait on
// each other, and only writes and TakeDirty's snapshot run alone.
type memFile struct {
	path string
	mode fs.FileMode

	// contentMu guards content, modTime and dirty.
	contentMu sync.RWMutex
	content   bytes.Buffer
	modTime   time.Time

	// dirty marks that content has been written since the file was opened (or
	// since the last TakeDirty) and has not yet been persisted back to the
	// backing store. Guarded by contentMu.
	dirty bool

	// offset is atomic because Read advances it and Seek moves it while
	// holding only the read lock. The order concurrent callers see is
	// unspecified, as it is for several handles of one OS file sharing a
	// position.
	offset atomic.Int64

	// closed records that Close ran, so a handle the caller finished with
	// cannot keep mutating content its driver already persisted.
	closed atomic.Bool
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
	f.closed.Store(true)
	return nil
}

// Path returns the path the file was opened with.
func (f *memFile) Path() string {
	return f.path
}

// Closed reports whether Close has run.
func (f *memFile) Closed() bool {
	return f.closed.Load()
}

// checkClosed returns the error a closed handle gives for op, or nil while
// the handle is open.
func (f *memFile) checkClosed(op types.OpType) error {
	if !f.closed.Load() {
		return nil
	}
	return ufserrors.NewPathError(op, f.path, fs.ErrClosed)
}

// Stat returns the file's current name, size, mode and modification time. It
// keeps answering after Close, like the memory handle's Seek does: there is
// no closed descriptor behind either, and the embedding driver may still be
// asking while it persists what the handle buffered.
func (f *memFile) Stat() (fs.FileInfo, error) {
	f.contentMu.RLock()
	info := types.NewFileInfo(path.Base(f.path), int64(f.content.Len()), f.mode, f.modTime)
	f.contentMu.RUnlock()
	return info, nil
}

// TakeDirty reports whether the file has been written since it was opened or
// since the last TakeDirty. If it has, TakeDirty stamps the file with
// modTime, clears the dirty flag, and returns a copy of the content and the
// file's mode for the caller to persist. If persisting fails, the caller
// should call [memFile.MarkDirty] so a later attempt retries the write.
func (f *memFile) TakeDirty(modTime time.Time) (content []byte, mode fs.FileMode, ok bool) {
	f.contentMu.Lock()
	if !f.dirty {
		f.contentMu.Unlock()
		return nil, 0, false
	}
	content = bytes.Clone(f.content.Bytes())
	mode = f.mode
	f.modTime = modTime
	f.dirty = false
	f.contentMu.Unlock()
	return content, mode, true
}

// MarkDirty flags the file as modified so the next [memFile.TakeDirty] returns
// its content again.
func (f *memFile) MarkDirty() {
	f.contentMu.Lock()
	f.dirty = true
	f.contentMu.Unlock()
}

// overwritableLocked prepares content for an n-byte write at the current
// offset. It reserves capacity for any growth up front, so the write costs at
// most one allocation, and zero-fills the gap left by a Seek past the end
// (the same sparse-write behavior as os.File). It returns the existing bytes
// in [offset, offset+n) that the caller must overwrite; the caller then
// appends the remainder of its data and advances offset by n. f.contentMu's
// write lock must be held and n must be positive.
func (f *memFile) overwritableLocked(n int) []byte {
	offset := f.offset.Load()
	end := offset + int64(n)
	if grow := end - int64(f.content.Len()); grow > 0 {
		f.content.Grow(int(grow))
	}
	if gap := offset - int64(f.content.Len()); gap > 0 {
		f.writeZerosLocked(gap)
	}
	return f.content.Bytes()[offset:min(end, int64(f.content.Len()))]
}

// writeZerosLocked appends n zero bytes to content, from the buffer's own
// spare capacity when it has been reserved. f.contentMu's write lock must be
// held and n must be positive.
func (f *memFile) writeZerosLocked(n int64) {
	f.content.Grow(int(n))
	zeros := f.content.AvailableBuffer()[:n]
	clear(zeros)
	f.content.Write(zeros)
}
