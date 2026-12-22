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

// Rename answers [types.RenameFS.Rename] through drivers/polyfills, so a file
// system without a rename of its own has it emulated on the server, beside the
// data.

import (
	"context"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

// Rename answers [types.RenameFS.Rename].
func (s *Server) Rename(_ context.Context, req *proto.RenameRequest) (*emptypb.Empty, error) {
	return s.empty(func() error {
		return polyfills.Rename(s.inner, req.GetOldName(), req.GetNewName())
	})
}
