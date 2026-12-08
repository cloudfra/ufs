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

// Chown and Lchown are [types.ChownFS] and [types.LchownFS]: one Chown rpc,
// whose symlink_handling says which of the two it is.

import (
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/proto"
)

var (
	_ types.ChownFS  = (*grpcFS)(nil)
	_ types.LchownFS = (*grpcFS)(nil)
)

// Chown changes the owner of name, following a trailing symbolic link.
func (fsys *grpcFS) Chown(name string, uid int, gid int) error {
	return fsys.chown(types.OpChown, name, uid, gid, proto.SymlinkHandling_SYMLINK_HANDLING_FOLLOW)
}

// Lchown changes the owner of name without following a trailing symbolic link.
func (fsys *grpcFS) Lchown(name string, uid int, gid int) error {
	return fsys.chown(types.OpLchown, name, uid, gid, proto.SymlinkHandling_SYMLINK_HANDLING_NO_FOLLOW)
}

func (fsys *grpcFS) chown(op types.OpType, name string, uid int, gid int, links proto.SymlinkHandling) error {
	return fsys.pathCall(op, name, func() error {
		_, err := fsys.client.Chown(fsys.ctx, &proto.ChownRequest{
			Name: name, Uid: int64(uid), Gid: int64(gid), SymlinkHandling: links,
		})
		return err
	})
}
