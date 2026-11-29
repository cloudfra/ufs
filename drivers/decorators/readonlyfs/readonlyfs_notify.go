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

package readonlyfs

// Watch is [types.Watcher], held by [watchReadOnlyFS] so that the view only
// claims to watch when the file system it wraps does; observing changes is a
// read, so it is passed through.

import (
	"context"
	"io"

	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.Watcher = (*watchReadOnlyFS)(nil)

// watchReadOnlyFS is the read-only view of a file system that implements
// [types.Watcher]. It is a separate type so that the view only claims to watch
// when the file system it wraps does.
type watchReadOnlyFS struct {
	*readOnlyFS
	watcher types.Watcher
}

// Watch forwards to the wrapped file system: observing changes made by others
// is a read.
func (fsys *watchReadOnlyFS) Watch(ctx context.Context, name string, hook types.NotifyHook) (io.Closer, error) {
	return fsys.watcher.Watch(ctx, name, hook)
}
