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
	"io/fs"
)

// ReadFile is the smallest file handle this package describes: an [fs.File]
// that can be read from the position it was opened at and closed. Every other
// file-handle interface here embeds it, the way [SimpleFS] is embedded in every
// file-system interface, so a caller holding any of them can read what it
// opened and release it.
//
// A handle that implements more than this reports the extra methods as extra
// interfaces rather than by failing here: [fs.File] promises nothing about
// Seek, ReadAt or Write, so a caller that needs one of them asks for the
// matching interface.
type ReadFile interface {
	fs.File
}
