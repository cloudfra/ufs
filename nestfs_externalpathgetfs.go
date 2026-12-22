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

package ufs

// ExternalPath is [types.ExternalPathGetFS], answered by the file system that
// holds name once the mounts of the nest are worked out.

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

func (fsys *nestFS) ExternalPath(name string) (string, error) {
	if err := fsys.validPath(types.OpExternalPath, name); err != nil {
		return "", err
	}
	// This stays out of the read section below: it reaches Stat and
	// mountArchive, which take the locks of this same nest.
	mountFS, subName, err := fsys.getFSAndSubpath(name)
	if err != nil {
		return "", err
	}
	hostFS, ok := mountFS.fsys.(types.ExternalPathGetFS)
	if !ok {
		return "", types.ExternalPathNotSupported(name, fsys)
	}
	// The closed check and the call into the file system are one critical
	// section with respect to that nest's Close.
	mountFS.mu.RLock()
	if mountFS.closed.Load() {
		mountFS.mu.RUnlock()
		return "", ufserrors.NewPathError(types.OpExternalPath, name, fs.ErrClosed)
	}
	hostPath, err := hostFS.ExternalPath(subName)
	mountFS.mu.RUnlock()
	if err != nil {
		return "", rewritePathError(err, name, subName)
	}
	return hostPath, nil
}
