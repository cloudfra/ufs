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

package telemetryfs

// ExternalPath is [types.ExternalPathGetFS], reported around the call it passes
// to the wrapped file system through drivers/polyfills, as Chmod is; a refusal
// from a wrapped file system that keeps nothing on the host is reported as the
// refusal it is.

import (
	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

var _ types.ExternalPathGetFS = (*telemetryFS)(nil)

// ExternalPath is [types.ExternalPathGetFS].
func (fsys *telemetryFS) ExternalPath(name string) (string, error) {
	span, start := fsys.begin(opExternalPath)
	hostPath, err := polyfills.ExternalPath(fsys.inner, name)
	fsys.end(opExternalPath, name, span, start, err)
	return hostPath, err
}
