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

package polyfills

import (
	"io"
	"io/fs"
	"time"

	"github.com/cloudfra/ufs/drivers/common/buffile"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ types.File = (*bufferedFile)(nil)

// BufferMode selects how the content of a buffered file is kept.
type BufferMode int

const (
	// BufferMemory keeps the content in memory. It is the zero value.
	BufferMemory BufferMode = iota
	// BufferDisk keeps the content in a temporary file, removed on Close.
	BufferDisk
)

// ToBufferedFile adapts f to [types.File], giving it a working Seek and ReadAt.
// A file that already is a [types.File] is returned as is, except a read-only
// one, which goes through [ToReadOnlyFile] so that it cannot write.
//
// What the file lacks is derived from what it provides, so its content is
// copied only when it has neither Seek nor ReadAt, into a [buffile.File] the
// mode selects: an in-memory copy ([BufferMemory]) or a copy in a temporary
// file ([BufferDisk]). A file open for writing is never copied because the
// wrapper writes through to it: a ReadAt it lacks is derived through its own
// Seek, which reads the live file and moves its offset, and a method that
// cannot be derived at all reports [fs.ErrInvalid]. A file that only reads at
// an offset is given a Seek over a view of it, bounded by a length of its Stat
// that was checked against its content, and no copy. See
// https://github.com/cloudfra/ufs/issues/451.
//
// A ReadAt that fills its buffer exactly at the end of the content reports a
// nil error when it reaches a copy, a view or a read derived through the
// file's own Seek, the way [os.File.ReadAt] does; when it reaches the file's
// own ReadAt it reports what that file reports. [io.ReaderAt] allows either
// choice at an exact end, so callers must not rely on it; [io.EOF] comes only
// with a short read in every case. A temporary file is created in the
// operating system's temporary directory and is removed only by Close. Like
// the file it wraps, the result is not safe for concurrent use.
//
// When readOnly is true, Write and WriteString always report [fs.ErrInvalid],
// whether the file was adapted here or already was a [types.File]. Unlike
// [ToFile], which guesses from the interfaces f happens to implement, this one
// needs the caller's read or write intent to decide whether copying the
// content is allowed.
func ToBufferedFile(f fs.File, readOnly bool, mode BufferMode) (types.File, error) {
	if cFile, ok := f.(types.File); ok {
		// The handle of a backend such as memFS can write even though the file
		// was opened for reading, so a read-only caller cannot have it back
		// unchanged.
		if readOnly {
			return ToReadOnlyFile(cFile), nil
		}
		return cFile, nil
	}

	bf := &bufferedFile{file: f}
	if err := bf.polyfillSeekReadAt(!readOnly, mode); err != nil {
		return nil, err
	}

	if readOnly {
		bf.writeFunc = func(_ []byte) (int, error) {
			return 0, fs.ErrInvalid
		}
		bf.writeStringFunc = func(_ string) (int, error) {
			return 0, fs.ErrInvalid
		}
	} else {
		bf.setWrites(f)
	}
	return bf, nil
}

// bufferedFile is the [types.File] returned by [ToBufferedFile]. It emulates
// the methods its [fs.File] lacks: a handle whose content this polyfill
// copied answers Read, Seek and ReadAt from the [buffile.File] holding the
// copy, one that only reads at an offset answers them from a [viewFile] over
// the file, and one that kept its own position delegates to closures over the
// file's own methods.
type bufferedFile struct {
	// file is the handle being wrapped. It stays set after a copy is made,
	// because Close still has to hand the handle back.
	file fs.File

	// buf is that private copy, nil when no content was copied.
	buf buffile.File

	// view is the bounded view taken over a file that reads at an offset but
	// cannot seek, nil otherwise.
	view *viewFile

	// closed records that Close has run, after which every method reports
	// [fs.ErrClosed].
	closed bool

	// seekFunc and readAtFunc reach the file's own positional methods, and are
	// nil when f.buf or f.view answers them.
	seekFunc   func(int64, int) (int64, error)
	readAtFunc func([]byte, int64) (int, error)

	// writeFunc and writeStringFunc are how Write and WriteString reach the
	// file, which is refusing them when the file cannot take what it was not
	// opened for.
	writeFunc       func([]byte) (int, error)
	writeStringFunc func(string) (int, error)
}

// setWrites points the write methods at the wrapped file, falling back to a
// refusal for a file that takes no bytes and routing WriteString through Write
// for one that takes bytes but not strings.
func (f *bufferedFile) setWrites(rw fs.File) {
	if w, ok := rw.(io.Writer); ok {
		f.writeFunc = w.Write
	} else {
		f.writeFunc = func(_ []byte) (int, error) {
			return 0, fs.ErrInvalid
		}
	}
	if sw, ok := rw.(io.StringWriter); ok {
		f.writeStringFunc = sw.WriteString
	} else if _, ok := rw.(io.Writer); ok {
		f.writeStringFunc = func(s string) (int, error) {
			return f.writeFunc([]byte(s))
		}
	} else {
		f.writeStringFunc = func(_ string) (int, error) {
			return 0, fs.ErrInvalid
		}
	}
}

func (f *bufferedFile) Stat() (fs.FileInfo, error) {
	if f.closed {
		return nil, fs.ErrClosed
	}
	if f.buf != nil {
		return f.buf.Stat()
	}
	if f.view != nil {
		return f.view.Stat()
	}
	return f.file.Stat()
}

// Read reads the underlying file, the copy the polyfill made of it, or the
// view it took over it.
func (f *bufferedFile) Read(p []byte) (int, error) {
	if f.closed {
		return 0, fs.ErrClosed
	}
	if f.buf != nil {
		return f.buf.Read(p)
	}
	if f.view != nil {
		return f.view.Read(p)
	}
	return f.file.Read(p)
}

// Close releases the buffered content along with the closures that reached it.
// The view releases nothing in the file it reads, and a copy held in a
// temporary file removes that file. A second Close reports [fs.ErrClosed],
// like [os.File.Close].
func (f *bufferedFile) Close() error {
	if f.closed {
		return fs.ErrClosed
	}
	f.closed = true
	f.seekFunc = nil
	f.readAtFunc = nil
	f.writeFunc = nil
	f.writeStringFunc = nil
	var bufErr error
	if f.buf != nil {
		bufErr = f.buf.Close()
		f.buf = nil
	}
	f.view = nil
	return ufserrors.Join(bufErr, f.file.Close())
}

func (f *bufferedFile) Write(p []byte) (int, error) {
	if f.closed {
		return 0, fs.ErrClosed
	}
	return f.writeFunc(p)
}

// Seek moves the position of the next Read, and of a ReadAt derived from it.
func (f *bufferedFile) Seek(off int64, whence int) (int64, error) {
	if f.closed {
		return 0, fs.ErrClosed
	}
	if f.seekFunc != nil {
		return f.seekFunc(off, whence)
	}
	if f.buf != nil {
		return f.buf.Seek(off, whence)
	}
	return f.view.Seek(off, whence)
}

// ReadAt reads at off without moving the position of the next Read.
func (f *bufferedFile) ReadAt(p []byte, off int64) (int, error) {
	if f.closed {
		return 0, fs.ErrClosed
	}
	if f.readAtFunc != nil {
		return f.readAtFunc(p, off)
	}
	if f.buf != nil {
		return f.buf.ReadAt(p, off)
	}
	return f.view.ReadAt(p, off)
}

func (f *bufferedFile) WriteString(s string) (int, error) {
	if f.closed {
		return 0, fs.ErrClosed
	}
	return f.writeStringFunc(s)
}

// polyfillSeekReadAt decides how f answers Seek and ReadAt, and takes over the
// file's position with a [buffile.File] copy or a [viewFile] when the file
// cannot answer them itself.
func (f *bufferedFile) polyfillSeekReadAt(writable bool, mode BufferMode) error {
	seeker, hasSeek := f.file.(io.Seeker)
	readerAt, hasReadAt := f.file.(io.ReaderAt)
	switch {
	case hasSeek && hasReadAt:
		f.seekFunc = seeker.Seek
		f.readAtFunc = readerAt.ReadAt
		return nil
	case hasSeek:
		f.seekFunc = seeker.Seek
		f.readAtFunc = func(p []byte, off int64) (int, error) {
			return seekReadAt(seeker, f.file, p, off)
		}
		return nil
	case hasReadAt:
		// A file open for writing gets no position of its own: the wrapper
		// writes through the file, so a view bounded by the size Stat reported
		// could hide those writes. Reading at an offset still reaches the file
		// directly, and Seek is left to bufferContent, which refuses it.
		if writable {
			f.readAtFunc = readerAt.ReadAt
			break
		}
		// Tracking a position needs a length to seek relative to, so a file
		// that reports none, or reports one shorter than its own content, has to
		// fall back to a copy: a view bounded by that length would hide bytes
		// the file still has.
		info := fileStat(f.file)
		if info != nil && info.Size() >= 0 && !hasContentBeyond(readerAt, info.Size()) {
			f.view = &viewFile{
				name:     info.Name(),
				readerAt: readerAt,
				size:     info.Size(),
				mode:     info.Mode(),
				modTime:  info.ModTime(),
			}
			return nil
		}
	}
	return f.bufferContent(writable, mode)
}

// bufferContent gives f a private copy of its file's content, held by a
// [buffile.File] the mode selects, so that Seek and ReadAt work at any
// position. A file open for writing is not copied at all; see
// https://github.com/cloudfra/ufs/issues/451.
func (f *bufferedFile) bufferContent(writable bool, mode BufferMode) error {
	if writable {
		if f.seekFunc == nil {
			f.seekFunc = func(int64, int) (int64, error) {
				return 0, fs.ErrInvalid
			}
		}
		if f.readAtFunc == nil {
			f.readAtFunc = func([]byte, int64) (int, error) {
				return 0, fs.ErrInvalid
			}
		}
		return nil
	}
	info := fileStat(f.file)
	if info == nil {
		info = types.NewFileInfo("", -1, 0, time.Time{})
	}
	var buf buffile.File
	var err error
	if mode == BufferDisk {
		buf, err = buffile.NewLocalFileCopy(info.Name(), f.file, info.Mode(), info.ModTime())
	} else {
		buf, err = buffile.NewMemFileCopy(info.Name(), f.file, info.Mode(), info.ModTime())
	}
	if err != nil {
		return ufserrors.Join(err, f.file.Close())
	}
	f.buf = buf
	return nil
}

// fileStat returns the metadata a file reports about itself, or nil if it
// reports an error or none at all.
func fileStat(f fs.File) fs.FileInfo {
	info, err := f.Stat()
	if err != nil || info == nil {
		return nil
	}
	return info
}

// hasContentBeyond reports whether readerAt still holds bytes at or past size,
// which is what a view bounded by size would hide.
func hasContentBeyond(readerAt io.ReaderAt, size int64) bool {
	var probe [1]byte
	// Only the byte count counts: a file that ends at size reports io.EOF with
	// no bytes, and any other error there says nothing about its length.
	n, _ := readerAt.ReadAt(probe[:], size) //nolint:errcheck // see above
	return n > 0
}
