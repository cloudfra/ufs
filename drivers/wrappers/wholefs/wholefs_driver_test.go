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

package wholefs_test

import (
	"testing"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/core"
	ufsdriversTesting "github.com/cloudfra/ufs/drivers/testing"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/drivers/wrappers/wholefs"
)

// TestWholeFSDriver covers an inner file system that cannot stage a file itself.
func TestWholeFSDriver(t *testing.T) {
	ufsdriversTesting.FS(t, ufsdriversTesting.Args{}, func(*testing.T) types.SimpleFS {
		return wholefs.New(core.MakeMemFS("memory://test"), wholefs.Options{})
	})
}

// TestWholeFSNativeDriver covers an inner file system that stages files itself.
func TestWholeFSNativeDriver(t *testing.T) {
	ufsdriversTesting.FS(t, ufsdriversTesting.Args{}, func(t *testing.T) types.SimpleFS {
		inner, err := ufs.New(t.Context(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return wholefs.New(inner, wholefs.Options{})
	})
}
