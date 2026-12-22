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

// WriteStringFile is a file handle that can write a string, as
// [io.StringWriter] describes: it puts the bytes of s at the position of the
// next Read or Write exactly as [WriteFile] would, without the byte-slice
// conversion one costs. It is embedded in [File].
type WriteStringFile interface {
	ReadFile
	io.StringWriter
}
