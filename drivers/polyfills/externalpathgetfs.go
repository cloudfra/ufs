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

package polyfills

import (
	"os"
	"path/filepath"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// ExternalPath returns the absolute path that name has outside of fsys, keeping
// the contract of [types.ExternalPathGetFS].
//
// fsys's own [types.ExternalPathGetFS] implementation is used when it has one.
// Otherwise an [*os.Root] answers below the directory it opened, since that
// directory is where its names are, and every other file system is refused with
// an error naming it: nothing is on the host to point at. When the answer comes
// from here the name is checked first, so no path is put together for a name
// that could point above the root.
func ExternalPath(fsys any, name string) (string, error) {
	if rFS, ok := fsys.(types.ExternalPathGetFS); ok {
		return rFS.ExternalPath(name)
	}
	if err := pathutil.Validate(types.OpExternalPath, name); err != nil {
		return "", err
	}
	if rFS, ok := fsys.(*os.Root); ok {
		// os.OpenRoot keeps the path it was given, so a root opened by a
		// relative name reports one, and the interface promises an absolute path.
		hostPath, err := filepath.Abs(filepath.Join(rFS.Name(), name))
		if err != nil {
			return "", ufserrors.NewPathError(types.OpExternalPath, name, err)
		}
		return hostPath, nil
	}
	return "", types.ExternalPathNotSupported(name, fsys)
}
