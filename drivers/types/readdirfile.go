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

// ReadDirFile is a handle for a directory that can be listed, as
// [fs.ReadDirFile] describes it: one call with n <= 0 lists the whole
// directory, calls with n > 0 walk it in batches. Unlike the capabilities
// embedded in [File] this one is not for [File] handles: the file-system
// interfaces hand it out for a directory, and a caller that wants to list a
// handle it opened asks for this interface.
type ReadDirFile interface {
	ReadFile
	fs.ReadDirFile
}
