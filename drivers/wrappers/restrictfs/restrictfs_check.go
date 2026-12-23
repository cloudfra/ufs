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

package restrictfs

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
)

// Check returns nil when fsys, a wrapper from [New], lets a caller open name, and
// an [ErrProtected] when it does not. It is for a server that works on the same
// files by another way, such as a WebDAV handler with a folder of its own. A name
// that does not exist may be created when the result is nil.
func Check(fsys fs.FS, name string) error {
	restricted, err := asRestrictFS(fsys)
	if err != nil {
		return err
	}
	if _, err := restricted.admit(types.OpOpen, name); err != nil {
		return err
	}

	return restricted.admitContent(types.OpOpen, name)
}

// CheckTree is Check for an operation that moves, replaces or removes name with
// everything below it. It reads no content, because none is given away.
func CheckTree(fsys fs.FS, name string) error {
	restricted, err := asRestrictFS(fsys)
	if err != nil {
		return err
	}

	return restricted.admitTree(types.OpRemoveAll, name)
}

// asRestrictFS returns the wrapper that fsys is.
func asRestrictFS(fsys fs.FS) (*restrictFS, error) {
	switch wrapper := fsys.(type) {
	case *restrictFS:
		return wrapper, nil
	case *watchRestrictFS:
		return wrapper.restrictFS, nil
	default:
		return nil, fmt.Errorf("restrictfs: %T is not a file system from New: %w", fsys, errors.ErrUnsupported)
	}
}
