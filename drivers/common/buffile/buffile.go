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

// Package buffile provides fully-buffered file handles that hold a file's
// whole content locally. It serves ufs drivers that load content on open and
// persist it back to their own backing store on a schedule of their choosing
// (on Close, for example), and [drivers/polyfills] when a file it adapts has
// to be copied to gain a working Seek and ReadAt.
//
// The content lives in one of two places: an in-memory buffer ([NewMemFile],
// [NewMemFileCopy]) or a temporary file the operating system created, removed by
// Close ([NewLocalFileCopy]). Everything is handed out as the single [File]
// interface, so what a caller sees does not depend on which one it got: the
// methods follow [os.File], including its Read, Seek, ReadAt, WriteAt and
// Truncate semantics, and the dirty-marking pair [File.TakeDirty] and
// [File.MarkDirty] that lets a driver persist what changed.
//
// A single handle is not safe for concurrent use: a caller must not call
// one handle's methods from more than one goroutine at a time, or serialize
// the calls itself. A handle never persists anything itself: how and when
// content reaches the backing store is the driver's decision, always taken
// outside this package.
package buffile

import (
	"io/fs"
	"time"

	"github.com/cloudfra/ufs/drivers/types"
)

// File is a fully-buffered file handle, whatever backs it: the full
// [types.File], its optional capabilities [types.WriteAtFile] and
// [types.TruncateFile], the path it was opened with, and the dirty-marking
// pair a driver uses to persist what was written. [NewMemFile], [NewMemFileCopy] and
// [NewLocalFileCopy] return one; callers outside this package hold nothing
// else. A File is not safe for concurrent use.
type File interface {
	types.File
	types.WriteAtFile
	types.TruncateFile

	// Path returns the path the file represents in the file system that
	// opened it, never the path of a temporary file holding its content.
	Path() string

	// Closed reports whether Close has run. A driver that enforces an access
	// mode on a handle built from a File reads it to decide which refusal a
	// later operation gets, since its own guard runs before this package's.
	Closed() bool

	// TakeDirty reports whether the content has been written since the file
	// was opened, or since the last TakeDirty. If it has, TakeDirty stamps
	// the file with modTime, clears the dirty flag, and returns a copy of
	// the content and the file's mode for the caller to persist. If
	// persisting fails, the caller should call MarkDirty so a later attempt
	// retries the write.
	TakeDirty(modTime time.Time) (content []byte, mode fs.FileMode, ok bool)

	// MarkDirty flags the content as modified so the next TakeDirty returns
	// it again.
	MarkDirty()
}
