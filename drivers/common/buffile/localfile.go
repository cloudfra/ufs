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
	"io"
	"io/fs"
	"os"
	"path"
	"sync/atomic"
	"time"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ File = (*localFile)(nil)

// localFile is a [File] whose content is a temporary file the operating
// system created. Close removes that file, so a driver embedding this handle
// persists the content with TakeDirty before it calls Close.
//
// The handle holds no lock of its own: every method makes a single call to
// the temporary file, which is exactly as safe against concurrent calls as
// an [os.File] is, and the order of the calls that share the file's offset
// is the caller's to decide, the same as it is for an *os.File shared
// between goroutines.
type localFile struct {
	path string
	tmp  *os.File
	mode fs.FileMode

	// dirty marks that content has been written since the file was opened
	// (or since the last TakeDirty). The temporary file itself is always
	// up to date; this flag only says a driver has not persisted it yet.
	dirty atomic.Bool

	// closed records that Close ran, which for this handle also means the
	// temporary file is gone.
	closed atomic.Bool

	// modTime is the modification time TakeDirty stamped the file with,
	// or the one the constructor was given before the first stamp.
	modTime atomic.Pointer[time.Time]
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
	f := &localFile{path: path, tmp: tmp, mode: mode}
	f.modTime.Store(&modTime)
	return f, nil
}

// Close removes the temporary file holding the content and marks the handle
// spent. Closing an already closed File does nothing.
func (f *localFile) Close() error {
	if !f.closed.CompareAndSwap(false, true) {
		return nil
	}
	err := f.tmp.Close()
	if rmErr := osutil.Remove(f.tmp.Name()); err == nil {
		err = rmErr
	}
	return err
}

// Path returns the path the file was opened with.
func (f *localFile) Path() string {
	return f.path
}

// Closed reports whether Close has run.
func (f *localFile) Closed() bool {
	return f.closed.Load()
}

// checkClosed returns the error a closed handle gives for op, or nil while
// the handle is open.
func (f *localFile) checkClosed(op types.OpType) error {
	if !f.closed.Load() {
		return nil
	}
	return ufserrors.NewPathError(op, f.path, fs.ErrClosed)
}

// Stat returns the file's current name, size, mode and modification time,
// asking the temporary file for the size so the handle's offset stays where
// it stands. It keeps answering after Close, like the memory handle's Seek
// does: the embedding driver may still be asking while it persists what the
// handle buffered.
func (f *localFile) Stat() (fs.FileInfo, error) {
	size := int64(0)
	if !f.closed.Load() {
		info, err := f.tmp.Stat()
		if err != nil {
			return nil, ufserrors.NewPathError(types.OpStat, f.path, err)
		}
		size = info.Size()
	}
	return types.NewFileInfo(path.Base(f.path), size, f.mode, *f.modTime.Load()), nil
}

// TakeDirty reports whether the file has been written since it was opened or
// since the last TakeDirty. If it has, TakeDirty stamps the file with
// modTime, clears the dirty flag, and returns a copy of the temporary file's
// content and the file's mode for the caller to persist. Reading the
// temporary file positionally does not move its offset.
func (f *localFile) TakeDirty(modTime time.Time) (content []byte, mode fs.FileMode, ok bool) {
	if !f.dirty.Swap(false) {
		return nil, 0, false
	}
	info, err := f.tmp.Stat()
	if err != nil {
		return nil, 0, false
	}
	content = make([]byte, info.Size())
	if _, err := f.tmp.ReadAt(content, 0); err != nil {
		return nil, 0, false
	}
	mode = f.mode
	f.modTime.Store(&modTime)
	return content, mode, true
}

// MarkDirty flags the file as modified so the next [localFile.TakeDirty]
// returns its content again.
func (f *localFile) MarkDirty() {
	f.dirty.Store(true)
}
