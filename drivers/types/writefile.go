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

// WriteFile is a file handle that can write at the position of its next Read
// and advance that position, as [io.Writer] describes: a write that reaches
// past the end extends the file, and a position moved past the end by
// [io.Seeker.Seek] leaves the skipped bytes as zeros. It is embedded in
// [File]. It is a capability of an open handle, not the whole-file write of
// [WriteFileFS], which takes a path and content and needs no handle.
type WriteFile interface {
	ReadFile
	io.Writer
}
