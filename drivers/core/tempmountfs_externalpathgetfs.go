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

package core

// ExternalPath is [types.ExternalPathGetFS], which the temporary directory
// answers through the local file system behind it.

import (
	"github.com/cloudfra/ufs"
)

func (fsys *tempMountFS) ExternalPath(name string) (string, error) {
	return ufs.ExternalPath(fsys.lfs, name)
}
