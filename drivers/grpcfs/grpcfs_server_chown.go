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

// Chown answers [types.ChownFS.Chown] and [types.LchownFS.Lchown] through
// drivers/polyfills.

import (
	"context"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

// Chown answers [types.ChownFS.Chown], or [types.LchownFS.Lchown] when the
// request asks that a trailing symbolic link not be followed.
func (s *Server) Chown(_ context.Context, req *proto.ChownRequest) (*emptypb.Empty, error) {
	return s.empty(func() error {
		uid, gid := int(req.GetUid()), int(req.GetGid())
		if req.GetSymlinkHandling() == proto.SymlinkHandling_SYMLINK_HANDLING_NO_FOLLOW {
			return polyfills.Lchown(s.inner, req.GetName(), uid, gid)
		}
		return polyfills.Chown(s.inner, req.GetName(), uid, gid)
	})
}
