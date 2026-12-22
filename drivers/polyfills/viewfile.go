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
	"errors"
	"fmt"
	"io"
	"io/fs"
	"time"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// viewFile is the position a [bufferedFile] tracks itself over a file that
// reads at an offset but cannot seek: it reads through the first size bytes of
// readerAt without copying any of them, the way [io.SectionReader] bounds a
// reader. Bytes past size are hidden, and a readerAt holding fewer than size
// comes up short with [io.EOF].
//
// The readerAt stays the caller's file: a view holds nothing to release, and a
// handle that outlives the wrapped file reads a closed source. A view takes no
// writes, because the content it reads belongs to whoever opened the file;
// [bufferedFile] never routes a write here.
type viewFile struct {
	name     string
	readerAt io.ReaderAt
	size     int64
	pos      int64
	mode     fs.FileMode
	modTime  time.Time
}

// Stat describes the view: the size it is bounded to, and the name, mode and
// modification time of the file it reads.
func (v *viewFile) Stat() (fs.FileInfo, error) {
	return types.NewFileInfo(v.name, v.size, v.mode, v.modTime), nil
}

// Read reads from the view's own position and advances it, coming up against
// [io.EOF] at the bound even when the file behind holds more. An empty read
// answers like [bytes.Reader]'s: nil while the bound is not reached.
func (v *viewFile) Read(p []byte) (int, error) {
	if v.pos >= v.size {
		return 0, io.EOF
	}
	if avail := int(v.size - v.pos); len(p) > avail {
		p = p[:avail]
	}
	n, err := v.readerAt.ReadAt(p, v.pos)
	v.pos += int64(n)
	if n == 0 && len(p) > 0 {
		if err != nil && !errors.Is(err, io.EOF) {
			return 0, err
		}
		return 0, io.EOF
	}
	return n, nil
}

// Seek sets the view's position for the next Read. Seeking past the bound is
// allowed, and reads there report [io.EOF]; seeking before the start returns
// an error wrapping [fs.ErrInvalid].
func (v *viewFile) Seek(offset int64, whence int) (int64, error) {
	var newPos int64
	switch whence {
	case io.SeekStart:
		newPos = offset
	case io.SeekCurrent:
		newPos = v.pos + offset
	case io.SeekEnd:
		newPos = v.size + offset
	default:
		return 0, ufserrors.NewPathError(types.OpSeek, v.name, fmt.Errorf("offset=%d whence=%d: invalid whence: %w", offset, whence, fs.ErrInvalid))
	}
	if newPos < 0 {
		return 0, ufserrors.NewPathError(types.OpSeek, v.name, fmt.Errorf("offset=%d whence=%d: position %d is before start of file: %w", offset, whence, newPos, fs.ErrInvalid))
	}
	v.pos = newPos
	return newPos, nil
}

// ReadAt reads at off without moving the view's position, bounded like Read:
// it reports [io.EOF] only when it comes up short, and no error when a read
// fills its buffer exactly at the bound.
func (v *viewFile) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, ufserrors.NewPathError(types.OpReadAt, v.name, fmt.Errorf("offset %d is negative: %w", off, fs.ErrInvalid))
	}
	if off >= v.size {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	requested := len(p)
	if avail := int(v.size - off); requested > avail {
		p = p[:avail]
	}
	n, err := v.readerAt.ReadAt(p, off)
	if n == requested {
		return n, nil
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return n, err
	}
	return n, io.EOF
}
