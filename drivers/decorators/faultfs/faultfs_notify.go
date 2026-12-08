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

package faultfs

// Watch is [types.Watcher], held by [watchFaultFS] so that the decorator only
// claims to watch when the file system it wraps does; a fault is injected when
// the watch starts.

import (
	"context"
	"io"

	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.Watcher = (*watchFaultFS)(nil)

// watchFaultFS is the decorator for a file system that implements
// [types.Watcher]. It is a separate type so that the decorator only claims to
// watch when the file system it wraps does.
type watchFaultFS struct {
	*faultFS
	watcher types.Watcher
}

// Watch injects a fault when the watch starts, then forwards. The changes the
// watch reports are not faulted: they are the wrapped file system's report of
// what happened, not an operation that could fail.
func (fsys *watchFaultFS) Watch(ctx context.Context, name string, hook types.NotifyHook) (io.Closer, error) {
	if err := fsys.maybeInjectFault(types.OpWatch, name); err != nil {
		return nil, err
	}
	return fsys.watcher.Watch(ctx, name, hook)
}
