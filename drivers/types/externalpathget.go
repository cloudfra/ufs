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
	"fmt"

	"github.com/cloudfra/ufs/internal/ufserrors"
)

// ExternalPathGetFS is an optional interface implemented by file systems whose
// files also exist somewhere a caller can reach without going through them,
// such as a file system backed by a directory on the local disk.
//
// Most file systems have no such path, so returning an error is the normal
// answer rather than a failure: a memory file system has none, and neither has
// a name inside the content directory of an archive, data.zip.d, which is read
// out of the archive and never unpacked.
//
// A file system that presents the names of another one, such as a decorator,
// reports what the one below reports: what a decorator changes is what a caller
// may do with a name, not where it is. One that presents a file system with no
// host path answers [ExternalPathNotSupported] rather than making a path up.
type ExternalPathGetFS interface {
	// ExternalPath returns the absolute host path of name. It returns an
	// [fs.PathError] with [OpExternalPath] when name is not a valid path
	// ([fs.ValidPath]) and when name has no location outside the file system,
	// which says nothing about whether name exists.
	ExternalPath(name string) (string, error)
}

// ExternalPathNotSupported is the answer that says a file system keeps its names
// inside the virtual file system and so has no host path for name. fsys is
// named in the message, so a caller can tell which file system refused. A
// wrapper that answers for a file system that does not claim
// [ExternalPathGetFS] returns this rather than an empty path.
func ExternalPathNotSupported(name string, fsys any) error {
	return ufserrors.NewPathError(OpExternalPath, name,
		fmt.Errorf("%q is not accessible outside of the virtual file system, %q", name, fsys))
}
