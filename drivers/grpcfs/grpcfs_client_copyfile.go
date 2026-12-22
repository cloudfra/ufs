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

// CopyFile is [types.CopyFileFS]: one CopyFile rpc, which copies on the server,
// so the content does not travel to the client and back.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"github.com/cloudfra/ufs/proto"
)

var _ types.CopyFileFS = (*grpcFS)(nil)

// CopyFile copies srcPath to dstPath on the server, so the content does not
// travel to the client and back. Either end being the root is refused with
// [fs.ErrPermission], as [types.CopyFileFS] asks.
func (fsys *grpcFS) CopyFile(srcPath string, dstPath string) error {
	if err := fsys.closedErr(types.OpCopy, srcPath); err != nil {
		return err
	}
	for _, name := range []string{srcPath, dstPath} {
		if err := pathutil.Validate(types.OpCopy, name); err != nil {
			return err
		}
		if name == pathutil.CwdPath {
			return ufserrors.NewPathError(types.OpCopy, name, fs.ErrPermission)
		}
	}
	_, err := fsys.client.CopyFile(fsys.ctx, &proto.CopyFileRequest{SourceName: srcPath, DestinationName: dstPath})
	if err != nil {
		return pathError(types.OpCopy, srcPath, err)
	}
	return nil
}
