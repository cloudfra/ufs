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

// ReadAtFile is a file handle that can be read at an offset without moving the
// position of its next Read, as [io.ReaderAt] describes. It is embedded in
// [File], and a handle that only promises reading may still implement it, so a
// caller that reads at an offset asks for this interface. Whether a read that
// fills p exactly at the end of the content also reports [io.EOF] is the
// handle's choice, so callers that care check the count.
type ReadAtFile interface {
	ReadFile
	io.ReaderAt
}
