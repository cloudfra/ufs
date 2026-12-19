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

package core

import (
	"io"
	"io/fs"
	"sync"
	"time"

	"github.com/cloudfra/ufs/drivers/common/buffile"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ types.File = (*memNodeFile)(nil)

// memNodeFile is an open read-write handle for a regular file. Its content,
// position and dirty state live entirely in the embedded buffile.File; what
// this type adds is the driver's half of the job, pushing every write back
// to the file system node at once so other handles and later Opens observe
// it, and notifying subscribers.
type memNodeFile struct {
	buffile.File
	fsys *memFS

	// syncMu serializes a write with its sync to the node, so concurrent
	// writes on one handle reach the node in the order they were buffered.
	syncMu sync.Mutex
}

func (f *memNodeFile) Write(p []byte) (int, error) {
	f.syncMu.Lock()
	n, err := f.File.Write(p)
	if err == nil {
		f.syncToFS()
	}
	f.syncMu.Unlock()
	if err != nil {
		return n, err
	}

	f.notifyWrite()
	return n, err
}

func (f *memNodeFile) WriteString(s string) (int, error) {
	f.syncMu.Lock()
	n, err := f.File.WriteString(s)
	if err == nil {
		f.syncToFS()
	}
	f.syncMu.Unlock()
	if err != nil {
		return n, err
	}

	f.notifyWrite()
	return n, err
}

// WriteAt writes at off without moving the handle's position. Like Write it
// pushes the new content to the node right away, so that a caller writing at
// offsets, as the FUSE adapter does, keeps the file system in step.
func (f *memNodeFile) WriteAt(p []byte, off int64) (int, error) {
	f.syncMu.Lock()
	n, err := f.File.WriteAt(p, off)
	if err == nil {
		f.syncToFS()
	}
	f.syncMu.Unlock()
	if err != nil {
		return n, err
	}

	f.notifyWrite()
	return n, err
}

// Truncate sets the handle's content to size and, like Write, pushes the
// result to the node right away and notifies.
func (f *memNodeFile) Truncate(size int64) error {
	f.syncMu.Lock()
	err := f.File.Truncate(size)
	if err == nil {
		f.syncToFS()
	}
	f.syncMu.Unlock()
	if err != nil {
		return err
	}

	f.notifyWrite()
	return nil
}

// syncToFS stamps modTime and, if the file is backed by a live memFS, pushes
// a snapshot of content to the corresponding node so that other open handles
// and future Opens observe the write. f.syncMu must be held.
func (f *memNodeFile) syncToFS() {
	now := time.Now()
	f.MarkDirty()
	content, _, _ := f.TakeDirty(now)
	if f.fsys != nil {
		f.fsys.mu.Lock()
		if node, ok := f.fsys.nodes[f.Path()]; ok {
			node.content = content
			node.modTime = now
		}
		f.fsys.mu.Unlock()
	}
}

func (f *memNodeFile) notifyWrite() {
	if f.fsys != nil {
		f.fsys.notify(types.NotifyWrite, f.Path())
	}
}

// Close marks the handle closed so that its later reads and writes are
// refused. A memFS handle pushes each write to its node as it lands, so Close
// has nothing left to persist.
func (f *memNodeFile) Close() error {
	return f.File.Close()
}

// memOpenFile is the handle OpenFile gives back, so it knows the access mode
// the flags asked for and whether a write belongs at the end of the file.
//
// A file system that answers OpenFile itself enforces the mode on its own
// handle. The access wrapper in the polyfills package stands in only for the
// ones whose handle comes back from Open or Create without a mode attached.
type memOpenFile struct {
	*memNodeFile
	reads   bool
	writes  bool
	appends bool
}

// checkRead refuses a read the access mode does not allow. Package os reports
// the bare EBADF here, which matches no io/fs sentinel; memFS reports
// [fs.ErrPermission] the way the polyfill wrapper does, which is a choice issue
// #548 still holds open. A closed handle is refused first, because a closed
// handle of any mode answers with [fs.ErrClosed] rather than claiming the mode
// was the reason.
func (f *memOpenFile) checkRead(op types.OpType) error {
	if f.Closed() {
		return ufserrors.NewPathError(op, f.Path(), fs.ErrClosed)
	}
	if !f.reads {
		return ufserrors.NewPathError(op, f.Path(), fs.ErrPermission)
	}
	return nil
}

// checkWrite refuses a write the access mode does not allow, and moves an
// appending handle to the end of its own content first. The error sentinel is
// the same choice checkRead documents, and a closed handle is refused ahead of
// the mode for the same reason.
func (f *memOpenFile) checkWrite() error {
	if f.Closed() {
		return ufserrors.NewPathError(types.OpWrite, f.Path(), fs.ErrClosed)
	}
	if !f.writes {
		return ufserrors.NewPathError(types.OpWrite, f.Path(), fs.ErrPermission)
	}
	if f.appends {
		if _, err := f.Seek(0, io.SeekEnd); err != nil {
			return err
		}
	}
	return nil
}

func (f *memOpenFile) Read(p []byte) (int, error) {
	if err := f.checkRead(types.OpRead); err != nil {
		return 0, err
	}
	return f.memNodeFile.Read(p)
}

// ReadAt reports the read operation, the name package os gives a failed read
// through any method of an open file.
func (f *memOpenFile) ReadAt(p []byte, off int64) (int, error) {
	if err := f.checkRead(types.OpRead); err != nil {
		return 0, err
	}
	return f.memNodeFile.ReadAt(p, off)
}

func (f *memOpenFile) Write(p []byte) (int, error) {
	if err := f.checkWrite(); err != nil {
		return 0, err
	}
	return f.memNodeFile.Write(p)
}

func (f *memOpenFile) WriteString(s string) (int, error) {
	if err := f.checkWrite(); err != nil {
		return 0, err
	}
	return f.memNodeFile.WriteString(s)
}

// WriteAt writes at off without moving the position, refused on a handle that
// was not opened for writing. The append move of checkWrite does not apply:
// the caller already named the offset.
func (f *memOpenFile) WriteAt(p []byte, off int64) (int, error) {
	if f.Closed() {
		return 0, ufserrors.NewPathError(types.OpWrite, f.Path(), fs.ErrClosed)
	}
	if !f.writes {
		return 0, ufserrors.NewPathError(types.OpWrite, f.Path(), fs.ErrPermission)
	}
	return f.memNodeFile.WriteAt(p, off)
}

// Truncate sets the content size. It is a write, so a handle not opened for
// writing is refused the way Write is; the append move of checkWrite does not
// apply, because Truncate takes its own size.
func (f *memOpenFile) Truncate(size int64) error {
	if f.Closed() {
		return ufserrors.NewPathError(types.OpTruncate, f.Path(), fs.ErrClosed)
	}
	if !f.writes {
		return ufserrors.NewPathError(types.OpTruncate, f.Path(), fs.ErrPermission)
	}
	return f.memNodeFile.Truncate(size)
}

// Close marks the handle closed so its later reads and writes are refused, and
// reports [fs.ErrClosed] for a second Close the way a closed os.File does. The
// shared buffered handle keeps the closed state and refuses reads and writes on
// its own; only the second Close is refused here, because the handles from Open
// and Create keep Close idempotent. The content a write reached before Close
// stays in the file system.
func (f *memOpenFile) Close() error {
	if f.Closed() {
		return ufserrors.NewPathError(types.OpClose, f.Path(), fs.ErrClosed)
	}
	return f.memNodeFile.Close()
}
