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

import (
	"io"
)

// WriteAtFile is a file handle that can write at a given offset without moving
// the position of its next Read or Write, as [io.WriterAt] describes: a write
// that reaches past the end extends the file. A handle may answer this on top
// of [File]; callers that need it ask for this interface, the way they ask a
// file system for an optional interface such as [CopyFileFS].
type WriteAtFile interface {
	ReadFile
	io.WriterAt
}
