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

// OpenFile is the [types.OpenFileFS] half of [types.FS]. The service holds no
// handle open, so it has no rpc: the handle is built from Open and Create.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.OpenFileFS = (*grpcFS)(nil)

// OpenFile opens name with the generalized flags of [os.OpenFile]. The service
// carries no handle the server holds open, so this is the polyfill over Open
// and Create: a read-only open reads through the ReadFile rpc, a create or a
// truncating write uploads through the WriteFile rpc, and a write that would
// keep the existing content (no O_TRUNC) is refused with an error wrapping
// [errors.ErrUnsupported], because the service has no partial write.
func (fsys *grpcFS) OpenFile(name string, flag int, perm fs.FileMode) (types.File, error) {
	if err := fsys.closedErr(types.OpOpenFile, name); err != nil {
		return nil, err
	}
	return polyfills.OpenFile(writeFSOnly{fsys}, name, flag, perm)
}

// writeFSOnly hides every method of grpcFS but those of types.WriteFS, so the
// polyfill OpenFile is handed builds the handle from Open and Create rather
// than calling back into grpcFS.OpenFile.
type writeFSOnly struct{ types.WriteFS }
