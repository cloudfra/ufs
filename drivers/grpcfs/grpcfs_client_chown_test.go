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

package grpcfs_test

import (
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
)

// TestClientChownUnsupported checks that Chown and Lchown over a served file
// system without them are reported as unsupported.
func TestClientChownUnsupported(t *testing.T) {
	t.Parallel()
	client := clientOver(t, servedFS(t))
	mustWrite(t, client, "a.txt", "alpha")
	wantUnsupported(t, "Chown", client.(types.ChownFS).Chown("a.txt", 0, 0))
	wantUnsupported(t, "Lchown", client.(types.LchownFS).Lchown("a.txt", 0, 0))
}
