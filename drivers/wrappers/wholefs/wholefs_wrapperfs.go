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

package wholefs

// The [types.WrapperFS] half, with what describes the wrapper and tells it from
// others: [types.ComparableFS] and [fmt.Stringer].

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/fsutil"
)

// InnerFS returns the wrapped file system, see [types.WrapperFS].
func (fsys *wholeFS) InnerFS() fs.FS {
	return fsys.WriteFS
}

// IsSame reports whether other holds the inner file system's data, since the
// wrapper stores none of its own, see [types.ComparableFS].
func (fsys *wholeFS) IsSame(other fs.FS) bool {
	return types.SameFS(fsys.WriteFS, other)
}

func (fsys *wholeFS) String() string {
	return types.Description(map[string]any{
		"wholeFS": map[string]any{"inner": types.Nested(fsutil.String(fsys.WriteFS))},
	})
}
