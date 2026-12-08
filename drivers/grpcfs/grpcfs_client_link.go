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

// Link is [types.LinkFS]: one Link rpc.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"github.com/cloudfra/ufs/proto"
)

var _ types.LinkFS = (*grpcFS)(nil)

// Link creates newname as a hard link to oldname.
func (fsys *grpcFS) Link(oldname string, newname string) error {
	if err := pathutil.ValidateNamePair(types.OpLink, oldname, newname); err != nil {
		return err
	}
	if fsys.closed.Load() {
		return ufserrors.NewLinkError(types.OpLink, oldname, newname, fs.ErrClosed)
	}
	if _, err := fsys.client.Link(fsys.ctx, &proto.LinkRequest{OldName: oldname, NewName: newname}); err != nil {
		return ufserrors.NewLinkError(types.OpLink, oldname, newname, fromStatus(err))
	}
	return nil
}
