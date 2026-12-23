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

import (
	"testing"

	ufsdriversTesting "github.com/cloudfra/ufs/drivers/testing"
	"github.com/cloudfra/ufs/drivers/types"
)

// noMatch is a policy that marks nothing the shared suites create: they need
// every name they list to open, which a restricted one never does.
var noMatch = Options{Patterns: []string{"no-such-name"}}

// TestDriver runs the shared write suites over a wrapped nest in memory and on
// the local disk. What happens to a restricted entry is in the other tests.
func TestDriver(t *testing.T) {
	for name, open := range map[string]func(t *testing.T) types.FS{
		"memory": func(t *testing.T) types.FS { return openTree(t, "memory:") },
		"local":  func(t *testing.T) types.FS { return openTree(t, t.TempDir()) },
	} {
		t.Run(name, func(t *testing.T) {
			ufsdriversTesting.FS(t, ufsdriversTesting.Args{}, func(t *testing.T) types.SimpleFS {
				fsys, err := New(open(t), noMatch)
				if err != nil {
					t.Fatalf("New() = %v, want nil", err)
				}

				return fsys
			})
		})
	}
}
