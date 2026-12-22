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

package wholefs

// The optional interfaces that do not write a file's content, which are for the
// inner file system to answer: [types.RenameFS], [types.SymlinkFS],
// [types.ChmodFS] and [types.ChtimesFS].

import (
	"io/fs"
	"time"

	"github.com/cloudfra/ufs/drivers/polyfills"
)

func (fsys *wholeFS) Rename(oldPath, newPath string) error {
	return polyfills.Rename(fsys.WriteFS, oldPath, newPath)
}

func (fsys *wholeFS) Symlink(oldname, newname string) error {
	return polyfills.Symlink(fsys.WriteFS, oldname, newname)
}

func (fsys *wholeFS) Chmod(name string, mode fs.FileMode) error {
	return polyfills.Chmod(fsys.WriteFS, name, mode)
}

func (fsys *wholeFS) Chtimes(name string, atime, mtime time.Time) error {
	return polyfills.Chtimes(fsys.WriteFS, name, atime, mtime)
}
