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
	"errors"
	"fmt"
	"io/fs"
	"path"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// Rsync copies all files under dir from srcFS into destFS, preserving the
// relative path structure. Parent directories in destFS are created with
// [fs.ModePerm] as needed. Existing files in destFS are overwritten. The copy
// is not atomic: if an error occurs mid-walk, destFS may be partially written.
//
// The contents of an auto-mounted archive are traversed like any other
// directory, so they are written to destFS as a directory tree named after the
// mount point, such as "data.zip.d", not as the archive file itself. The archive
// file at "data.zip" is copied as an opaque file in addition to its contents.
//
// Links are treated as cp -r treats them. A symbolic link is copied as a link
// with the same target, which is neither followed nor checked, and replaces a
// file of its name. A destFS that cannot hold one, because it is no
// [types.SymlinkFS], and a name where a directory is in the way, are errors for
// that entry, as is any other file without content to copy, such as a device or
// a named pipe. The rest is still copied and these errors are returned together
// at the end. Any other error ends the copy.
//
// dir must satisfy [fs.ValidPath]; use "." to copy the entire file system.
func Rsync(srcFS fs.FS, destFS types.WriteFS, dir string) error {
	// TODO: Prevent archive traversal; see
	// https://github.com/cloudfra/ufs/issues/46.
	if !fs.ValidPath(dir) {
		return ufserrors.NewPathError(types.OpForEachFilename, dir, fs.ErrInvalid)
	}
	var skipped []error
	err := fs.WalkDir(srcFS, dir, func(name string, d fs.DirEntry, err error) error {
		if skip, err := excludeDirs(name, d, err); skip {
			return err
		}
		if err := destFS.MkdirAll(path.Dir(name), fs.ModePerm); err != nil {
			return err
		}
		switch d.Type() {
		case 0:
			return Copy(srcFS, name, destFS, name)
		case fs.ModeSymlink:
			if err := copyLink(srcFS, destFS, name); err != nil {
				skipped = append(skipped, err)
			}
		default:
			skipped = append(skipped, ufserrors.NewPathError(types.OpCopy, name, fmt.Errorf("cannot copy a file of type %s: %w", d.Type(), errors.ErrUnsupported)))
		}
		return nil
	})
	return ufserrors.Join(append(skipped, err)...)
}
