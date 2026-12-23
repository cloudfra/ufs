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

package verifyfs

import (
	"fmt"
	"io"
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/hashutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// file verifies the content of inner as it is read. It has no way to seek,
// because only content read from start to end can be verified.
type file struct {
	inner   fs.File
	name    string
	sum     *hashutil.Checksum
	maxSize int64
	size    int64
	// verdict is what every Read returns once the file has been judged.
	verdict error
}

func (f *file) Stat() (fs.FileInfo, error) { return f.inner.Stat() }

func (f *file) Close() error { return f.inner.Close() }

func (f *file) Read(p []byte) (int, error) {
	if f.verdict != nil {
		return 0, f.verdict
	}
	n, err := f.inner.Read(p)
	f.size += int64(n)
	if f.maxSize > 0 && f.size > f.maxSize {
		f.verdict = ufserrors.NewPathError(types.OpRead, f.name, fmt.Errorf("the content is larger than %d bytes", f.maxSize))
		return 0, f.verdict
	}
	if f.sum == nil {
		return n, err
	}
	if _, err := f.sum.Write(p[:n]); err != nil {
		return n, err
	}
	if err == io.EOF {
		f.verdict = err
		if err := f.sum.Verify(); err != nil {
			f.verdict = ufserrors.NewPathError(types.OpRead, f.name, err)
		}
		return n, f.verdict
	}
	return n, err
}
