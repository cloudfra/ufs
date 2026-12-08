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

// Mkdir is [types.MkdirFS]: one Mkdir rpc.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/proto"
)

var _ types.MkdirFS = (*grpcFS)(nil)

// Mkdir creates the directory name, whose parent must exist.
func (fsys *grpcFS) Mkdir(name string, perm fs.FileMode) error {
	return fsys.pathCall(types.OpMkdir, name, func() error {
		_, err := fsys.client.Mkdir(fsys.ctx, &proto.MkdirRequest{Name: name, Mode: uint32(perm)})
		return err
	})
}
