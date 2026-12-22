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

package grpcfs

// Rename is the [types.RenameFS] half of [types.FS]: one Rename rpc, which
// moves the content on the server, never over the network.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"github.com/cloudfra/ufs/proto"
)

var _ types.RenameFS = (*grpcFS)(nil)

// Rename moves oldPath to newPath on the server, which never moves the content
// over the network even when the served file system has no rename of its own.
func (fsys *grpcFS) Rename(oldPath string, newPath string) error {
	if err := pathutil.ValidateRename(types.OpRename, oldPath, newPath); err != nil {
		return err
	}
	if fsys.closed.Load() {
		return ufserrors.NewLinkError(types.OpRename, oldPath, newPath, fs.ErrClosed)
	}
	_, err := fsys.client.Rename(fsys.ctx, &proto.RenameRequest{OldName: oldPath, NewName: newPath})
	if err != nil {
		return ufserrors.NewLinkError(types.OpRename, oldPath, newPath, fromStatus(err))
	}
	return nil
}
