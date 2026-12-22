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

// A local file system opened with ufs.localfs.trash=true deletes by moving the
// entry into the trash can of the operating system instead of unlinking it: the
// freedesktop can on Linux, ~/.Trash and /.Trashes on macOS, the Recycle Bin on
// Windows. Every delete resolves its can again, because a mount inside the root
// can sit on another volume. An entry that cannot reach a can reports an error
// rather than being deleted, and a Linux entry whose record cannot be written
// reports one too even though it has left the file system, since without the
// record it cannot be put back where it came from. The parameter
// ufs.localfs.trashUnavailable=delete takes the entries that cannot reach a can
// out of that rule and unlinks them instead.

import (
	"errors"
	"io/fs"
	"os"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// trashRemove moves the entry name into the trash can of the volume holding it.
// The trash can lives outside the root, so the move works on the absolute path
// and cannot inherit the checks [os.Root] makes on name.
func (fsys *localFS) trashRemove(op types.OpType, name string) error {
	if pathutil.IsCwd(name) {
		// The root is the boundary of the file system rather than one of its
		// entries: moving it away would take every other entry with it.
		return ufserrors.NewPathError(op, name, fs.ErrInvalid)
	}
	// This is what proves that no element of name leads out of the root before
	// the absolute path built from it is handed to the operating system.
	if _, err := fsys.osFS.Lstat(name); err != nil {
		return trashPathError(op, name, err)
	}
	src, err := fsys.ExternalPath(name)
	if err != nil {
		return err
	}
	if err := localFSTrashMove(src); err != nil {
		if !fsys.opts.trashFallsBack(err) {
			return trashPathError(op, name, err)
		}
		// The caller asked for a delete rather than an error where there is no
		// trash can for the entry, so the entry is unlinked the way a file
		// system opened without ufs.localfs.trash unlinks it, and only what
		// that itself could not do is reported.
		if err := fsys.trashUnlink(op, name); err != nil {
			return trashPathError(op, name, err)
		}
		return nil
	}
	return nil
}

// trashFallsBack reports whether a move that failed has to be carried out as a
// plain unlink. Only a move that reported there is no trash can for the entry
// does: ufs.localfs.trashUnavailable=delete answers the trash being missing,
// not the move going wrong partway, because an entry the move has already taken
// is not there to be unlinked again and its error must reach the caller.
func (opts localFSOptions) trashFallsBack(err error) bool {
	return opts.trashUnavailable == trashOnUnavailableDelete && errors.Is(err, errors.ErrUnsupported)
}

// trashUnlink erases the entry name without a trash can, one name for a caller
// of Remove and the tree under it for a caller of RemoveAll.
func (fsys *localFS) trashUnlink(op types.OpType, name string) error {
	if op == types.OpRemoveAll {
		return fsys.osFS.RemoveAll(name)
	}
	return fsys.osFS.Remove(name)
}

// trashPathError reports a failed move as one of op on name. The operating
// system's error names paths beyond the root, which mean nothing to a caller of
// the file system, so only the reason it holds is kept.
func trashPathError(op types.OpType, name string, err error) error {
	switch e := err.(type) {
	case *fs.PathError:
		err = e.Err
	case *os.LinkError:
		err = e.Err
	}
	return ufserrors.NewPathError(op, name, err)
}
