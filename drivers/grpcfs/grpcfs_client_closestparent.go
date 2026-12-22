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

// ClosestParent is [types.ClosestParentFS]: one ClosestParent rpc.

import (
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/proto"
)

var _ types.ClosestParentFS = (*grpcFS)(nil)

// ClosestParent returns the closest node at or above name that exists, in one
// round trip.
func (fsys *grpcFS) ClosestParent(name string) (string, bool, error) {
	if err := fsys.closedErr(types.OpClosestParent, name); err != nil {
		return "", false, err
	}
	if err := pathutil.ValidateFileName(types.OpClosestParent, name); err != nil {
		return "", false, err
	}
	resp, err := fsys.client.ClosestParent(fsys.ctx, &proto.ClosestParentRequest{Name: name})
	if err != nil {
		return "", false, pathError(types.OpClosestParent, name, err)
	}
	return resp.GetName(), resp.GetIsDir(), nil
}
