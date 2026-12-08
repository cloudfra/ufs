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

// ReadLink is the [fs.ReadLinkFS] half of [types.ReadFS]. Making a link is
// not on the wire at all, so reading one is the only link method here.

import (
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/proto"
)

// ReadLink reports the target stored in the symbolic link at name.
func (fsys *grpcFS) ReadLink(name string) (string, error) {
	if err := fsys.closedErr(types.OpReadLink, name); err != nil {
		return "", err
	}
	if err := pathutil.Validate(types.OpReadLink, name); err != nil {
		return "", err
	}
	resp, err := fsys.client.ReadLink(fsys.ctx, &proto.ReadLinkRequest{Name: name})
	if err != nil {
		return "", pathError(types.OpReadLink, name, err)
	}
	return resp.GetTarget(), nil
}
