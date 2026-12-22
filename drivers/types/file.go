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

package types

// File is a read-write file handle. It composes the read-only handle
// [ReadFile] with the single-method capabilities that make a handle a full one:
// it can move its own position ([SeekFile]), read at any offset without moving
// that position ([ReadAtFile]), and write at its position ([WriteFile],
// [WriteStringFile]). It is the handle the file-system interfaces here return
// from Open, Create and OpenFile, so the composition also says what a driver
// owes a caller: all methods are safe to call at any time after the file is
// opened and, unlike bare [fs.File], no method returns a "not supported" error.
//
// A handle may answer more than this, and a caller that needs one of the extra
// capabilities asks for it, the way it asks a file system for an optional
// interface such as [CopyFileFS]: [WriteAtFile] writes at an offset and
// [TruncateFile] changes the length. A handle opened on a directory is
// described by [ReadDirFile] instead.
type File interface {
	ReadFile
	SeekFile
	ReadAtFile
	WriteFile
	WriteStringFile
}
