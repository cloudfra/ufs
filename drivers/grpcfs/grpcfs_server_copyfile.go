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

// CopyFile answers [types.CopyFileFS.CopyFile] through drivers/polyfills, on
// the server.

import (
	"context"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

// CopyFile answers [types.CopyFileFS.CopyFile] on the server, so the content
// moves inside the served file system rather than down to the client and back.
func (s *Server) CopyFile(_ context.Context, req *proto.CopyFileRequest) (*emptypb.Empty, error) {
	return s.empty(func() error {
		return polyfills.CopyFile(s.inner, req.GetSourceName(), req.GetDestinationName())
	})
}
