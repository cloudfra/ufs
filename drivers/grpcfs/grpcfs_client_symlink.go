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

// Symlink is [types.SymlinkFS]: one Symlink rpc.

import (
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/proto"
)

var _ types.SymlinkFS = (*grpcFS)(nil)

// Symlink creates newname as a symbolic link to oldname.
func (fsys *grpcFS) Symlink(oldname string, newname string) error {
	return fsys.pathCall(types.OpSymlink, newname, func() error {
		_, err := fsys.client.Symlink(fsys.ctx, &proto.SymlinkRequest{Target: oldname, Name: newname})
		return err
	})
}
