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

package ufs

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// ExternalPath returns the path that name has outside of fsys, when it has one.
//
// Most file systems have no such path, and fsys then returns an error saying
// so: use [types.ExternalPathGetFS] to know whether it can have one at all, and
// read that error to find out why this name does not. A file system that reads
// an archive and reports a content directory like data.zip.d returns an error
// for the names below it, because nothing is unpacked on the host.
//
// name must be a valid path of the file system ([fs.ValidPath]); any other
// name, such as one that contains "..", is an error, so that the result is
// always at or below the root of the file system.
func ExternalPath(fsys any, name string) (string, error) {
	if err := pathutil.Validate(types.OpExternalPath, name); err != nil {
		return "", err
	}
	if rfs, ok := fsys.(types.ExternalPathGetFS); ok {
		return rfs.ExternalPath(name)
	}
	if rfs, ok := fsys.(*os.Root); ok {
		return filepath.Join(rfs.Name(), name), nil
	}

	return "", externalPathNotSupported(fsys, name)
}

func externalPathNotSupported(fsys any, name string) error {
	return ufserrors.NewPathError(types.OpExternalPath, name, fmt.Errorf("%q is not accessible outside of the virtual file system, %q", name, fsys))
}
