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

// SeekFile is a file handle that can move the position of its next Read, as
// [io.Seeker] describes: a negative position is an error, and a position past
// the end of the content is allowed. It is embedded in [File], and a handle
// returned by an operation that only promises reading may still implement it:
// [io/fs.File] says nothing about position, so a caller that seeks asks for
// this interface.
type SeekFile interface {
	ReadFile
	io.Seeker
}
