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
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"path"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// copyLink makes name in destFS the symbolic link it is in srcFS, replacing a
// file or link that is there. A directory there is kept and reported.
func copyLink(srcFS fs.FS, destFS types.WriteFS, name string) error {
	target, err := fs.ReadLink(srcFS, name)
	if err != nil {
		return err
	}
	err = polyfills.Symlink(destFS, target, name)
	if err == nil {
		return nil
	}
	// Windows does not report a directory in the way as fs.ErrExist.
	if info, statErr := fs.Lstat(destFS, name); statErr == nil && info.IsDir() {
		return ufserrors.NewPathError(types.OpSymlink, name, fmt.Errorf("a directory is in the way: %w", fs.ErrExist))
	}
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	// The old file is kept until the link is there.
	replaced := path.Join(path.Dir(name), ".ufs-replaced-"+rand.Text())
	if err := polyfills.Rename(destFS, name, replaced); err != nil {
		return err
	}
	if err := polyfills.Symlink(destFS, target, name); err != nil {
		return ufserrors.Join(err, polyfills.Rename(destFS, replaced, name))
	}
	return destFS.Remove(replaced)
}
