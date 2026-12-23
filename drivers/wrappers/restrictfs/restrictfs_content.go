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

package restrictfs

import (
	"errors"
	"io"
	"io/fs"
	"sync"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// defaultScanBytes is the size up to which the content of a file is judged when
// [Options.ScanBytes] names none. Text that holds a key is far smaller, and
// beyond it are the media files that a chance match would cut off.
const defaultScanBytes = 64 << 10

// scanner judges the content of files up to a size.
type scanner struct {
	policy  Policy
	limit   int
	buffers sync.Pool
}

// newScanner returns a scanner for the size in [Options.ScanBytes], or nil when
// no content is to be judged.
func newScanner(policy Policy, limit int) *scanner {
	if limit < 0 || policy == FilesOnly {
		return nil
	}
	if limit == 0 {
		limit = defaultScanBytes
	}
	s := &scanner{policy: policy, limit: limit}
	s.buffers.New = func() any {
		buffer := make([]byte, limit)

		return &buffer
	}

	return s
}

// judges reports whether the content of the file that info describes is looked
// at. The size of a pipe or a device says nothing, and reading one may wait.
func (s *scanner) judges(info fs.FileInfo) bool {
	return s != nil && info.Mode().IsRegular() && info.Size() <= int64(s.limit)
}

// sensitive reports whether the policy restricts what read fills a buffer with.
func (s *scanner) sensitive(read func(p []byte) (int, error)) (bool, error) {
	buffer := s.buffers.Get().(*[]byte)
	defer s.buffers.Put(buffer)
	n, err := read(*buffer)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}

	return s.policy.Sensitive((*buffer)[:n]), nil
}

// refuseContent refuses file, the handle opened at name, when its content is
// restricted. It leaves the position of the handle alone, and looks through a
// second handle when this one cannot be read at an offset.
func (fsys *restrictFS) refuseContent(op types.OpType, name string, file types.File, reads bool) error {
	err := errors.ErrUnsupported
	var sensitive bool
	if reads {
		sensitive, err = fsys.scan.sensitive(func(p []byte) (int, error) { return file.ReadAt(p, 0) })
	}
	if errors.Is(err, errors.ErrUnsupported) {
		var second fs.File
		if second, err = fsys.inner.Open(name); errors.Is(err, fs.ErrNotExist) {
			return nil // An object store shows a new file once it is closed.
		}
		if err != nil {
			return err
		}
		sensitive, err = fsys.scan.sensitive(func(p []byte) (int, error) { return io.ReadFull(second, p) })
		err = ufserrors.Join(err, second.Close())
	}
	if err != nil {
		return opError(op, name, err)
	}
	if sensitive {
		return ufserrors.NewPathError(op, name, ErrProtected)
	}

	return nil
}
