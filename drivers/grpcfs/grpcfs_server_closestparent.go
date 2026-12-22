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

// ClosestParent answers [types.ClosestParentFS.ClosestParent] through
// drivers/polyfills.

import (
	"context"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/proto"
)

// ClosestParent answers [types.ClosestParentFS.ClosestParent].
func (s *Server) ClosestParent(_ context.Context, req *proto.ClosestParentRequest) (*proto.ClosestParentResponse, error) {
	if !s.life.Enter() {
		return nil, errShutdown
	}
	defer s.life.Exit()
	parent, isDir, err := polyfills.ClosestParent(s.inner, req.GetName())
	if err != nil {
		return nil, toStatus(err)
	}
	return &proto.ClosestParentResponse{Name: parent, IsDir: isDir}, nil
}
