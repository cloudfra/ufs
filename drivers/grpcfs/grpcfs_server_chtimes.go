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

// Chtimes answers [types.ChtimesFS.Chtimes] through drivers/polyfills.

import (
	"context"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

// Chtimes answers [types.ChtimesFS.Chtimes]. A time the request leaves unset is
// the zero time, which leaves that time as it is.
func (s *Server) Chtimes(_ context.Context, req *proto.ChtimesRequest) (*emptypb.Empty, error) {
	return s.empty(func() error {
		return polyfills.Chtimes(s.inner, req.GetName(),
			fromTimestamp(req.GetAccessTime()), fromTimestamp(req.GetModificationTime()))
	})
}
