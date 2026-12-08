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

// Chtimes is [types.ChtimesFS]: one Chtimes rpc.

import (
	"time"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/proto"
)

var _ types.ChtimesFS = (*grpcFS)(nil)

// Chtimes changes the access and modification times of name. A zero time
// leaves that time alone, and travels as an unset one.
func (fsys *grpcFS) Chtimes(name string, atime time.Time, mtime time.Time) error {
	return fsys.pathCall(types.OpChtimes, name, func() error {
		_, err := fsys.client.Chtimes(fsys.ctx, &proto.ChtimesRequest{
			Name: name, AccessTime: toTimestamp(atime), ModificationTime: toTimestamp(mtime),
		})
		return err
	})
}
