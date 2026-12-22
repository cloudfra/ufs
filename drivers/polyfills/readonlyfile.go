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
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
)

// ToReadOnlyFile returns f, the handle of a file that was opened for reading, as
// a [types.File] that cannot write: its Write and WriteString always report
// [fs.ErrInvalid], the error the other file polyfills use for a read-only
// handle. Read, Seek, ReadAt, Stat and Close still reach the handle underneath,
// and the optional interfaces of it that would write anyway are hidden.
//
// A handle backed by an OS file is returned as is, because the OS already
// rejects writes to a file it opened for reading. The check is for an Fd method
// rather than for *os.File because localFS wraps its files on Windows, where a
// wrapper would hide the other methods of the handle as well.
//
// The handles of backends such as memFS and boltFS stay read-write whatever way
// the file was opened, so [ToBufferedFile] needs this to honour its readOnly
// argument for a handle it does not have to buffer.
func ToReadOnlyFile(f types.File) types.File {
	if _, ok := f.(interface{ Fd() uintptr }); ok {
		return f
	}
	return &readOnlyFile{File: f}
}

// readOnlyFile is the [types.File] returned by [ToReadOnlyFile]. It embeds the
// interface rather than a concrete handle, so an optional interface of the handle
// underneath is not promoted and offers no way around Write.
type readOnlyFile struct {
	types.File
}

// Write always reports [fs.ErrInvalid].
func (f *readOnlyFile) Write(_ []byte) (int, error) {
	return 0, fs.ErrInvalid
}

// WriteString always reports [fs.ErrInvalid].
func (f *readOnlyFile) WriteString(_ string) (int, error) {
	return 0, fs.ErrInvalid
}
