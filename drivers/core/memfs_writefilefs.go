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

package core

import (
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"time"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ types.WriteFileFS = (*memFS)(nil)

// WriteFile replaces the content of name with data in one step: the name holds
// either what it held before or all of data, and a reader never sees the empty
// file that opening it with os.O_TRUNC and then writing would show in between.
// That is what a server answering the grpcfs WriteFile rpc promises its
// readers, and why memFS has a whole-file write of its own rather than leaving
// it to the polyfill.
//
// As [types.WriteFileFS] asks, a missing name is created with perm and an
// existing file keeps its mode, and the parents are not created: a missing
// parent is reported wrapping [fs.ErrNotExist] and a parent that is a file
// wrapping [fs.ErrExist], the answers Create gives under a file. A directory
// is refused. data is copied, so the caller may reuse it.
//
// fsys.mu is the lock on the node map that every operation of the file system
// shares, not a per-handle guard of the kind syncfs now stands in for: memFS
// is safe for concurrent operations, so the map needs it either way, and
// holding it across the lookup and the swap is what makes the write one step.
func (fsys *memFS) WriteFile(name string, data []byte, perm fs.FileMode) error {
	if fsys.isClosed() {
		return ufserrors.NewPathError(types.OpWriteFile, name, fs.ErrClosed)
	}
	if err := pathutil.ValidateFileName(types.OpWriteFile, name); err != nil {
		return err
	}
	content := bytes.Clone(data)
	now := time.Now()

	fsys.mu.Lock()
	defer fsys.mu.Unlock()
	node, existed := fsys.nodes[name]
	switch {
	case existed && node.isDir:
		return ufserrors.NewPathError(types.OpWriteFile, name, fmt.Errorf("is a directory: %w", fs.ErrInvalid))
	case existed:
		node.content = content
		node.modTime = now
	default:
		if dir := path.Dir(name); dir != pathutil.CwdPath {
			parent, ok := fsys.nodes[dir]
			switch {
			case !ok:
				// A level above dir may be a file rather than missing, which
				// is the more useful answer when it is.
				if err := fsys.checkDirsLocked(dir); err != nil {
					return ufserrors.NewPathError(types.OpWriteFile, name, err)
				}
				return ufserrors.NewPathError(types.OpWriteFile, name, fmt.Errorf("parent %q: %w", dir, fs.ErrNotExist))
			case !parent.isDir:
				return ufserrors.NewPathError(types.OpWriteFile, name, fmt.Errorf("%q is not a directory: %w", dir, fs.ErrExist))
			}
		}
		fsys.nodes[name] = &memNode{name: path.Base(name), content: content, mode: perm, modTime: now}
		fsys.notify(types.NotifyCreate, name)
	}
	fsys.notify(types.NotifyWrite, name)
	return nil
}
