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

package ops

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

// BatchCreate writes the files in files to fsys, replacing any that already
// exist, and does nothing for an empty batch. It uses fsys's own
// [types.BatchCreateFS] when it has one, which writes the whole batch as one
// operation, and otherwise writes the files one at a time through
// [polyfills.BatchCreate].
//
// fsys may be any file system: whether the fallback can write it depends only on
// which optional interfaces it implements, so one that has neither [types.OpenFileFS]
// nor [types.CreateFileFS] gets an unimplemented error. A file that names no
// [types.BatchFile.Perm] asks for 0o600, and a file system that cannot take a
// mode keeps the mode its own write gave. BatchCreate is best effort and may
// partially succeed: an error leaves behind whatever the writes so far
// committed.
func BatchCreate(fsys fs.FS, files ...types.BatchFile) error {
	return polyfills.BatchCreate(fsys, files)
}
