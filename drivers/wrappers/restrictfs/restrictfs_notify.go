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

package restrictfs

// Watch is [types.Watcher], held by [watchRestrictFS] so that the wrapper only
// claims to watch when the inner file system does.

import (
	"context"
	"io"

	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.Watcher = (*watchRestrictFS)(nil)

// watchRestrictFS is the wrapper of a file system that watches.
type watchRestrictFS struct {
	*restrictFS
	watcher types.Watcher
}

// Watch reports no change of a restricted entry, and refuses to watch a
// restricted folder.
func (fsys *watchRestrictFS) Watch(ctx context.Context, name string, hook types.NotifyHook) (io.Closer, error) {
	if _, err := fsys.admit(types.OpWatch, name); err != nil {
		return nil, err
	}

	return fsys.watcher.Watch(ctx, name, func(op types.NotifyOp, changed string) {
		if _, err := fsys.admit(types.OpWatch, changed); err == nil {
			hook(op, changed)
		}
	})
}
