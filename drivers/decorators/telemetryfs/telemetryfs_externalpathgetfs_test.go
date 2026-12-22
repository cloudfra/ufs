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

import (
	"path/filepath"
	"testing"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/types"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// TestExternalPathUsesTheWrappedFileSystem checks that reporting a file system
// does not hide where its names sit: the path a caller reads to hand a file to a
// host tool is the wrapped file system's.
func TestExternalPathUsesTheWrappedFileSystem(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	host, err := ufs.New(t.Context(), "file://"+dir)
	if err != nil {
		t.Fatalf("New(file://%s) = %v, want nil", dir, err)
	}

	fsys, err := wrap(t.Context(), host, Options{Traces: true, Metrics: true})
	if err != nil {
		t.Fatalf("wrap() = %v, want nil", err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	hostFS, ok := fsys.(types.ExternalPathGetFS)
	if !ok {
		t.Fatalf("%T over a file system with host paths does not implement ExternalPathGetFS", fsys)
	}
	for _, name := range []string{".", "dir/file.txt"} {
		got, err := hostFS.ExternalPath(name)
		if err != nil {
			t.Fatalf("ExternalPath(%q) = %v, want nil", name, err)
		}
		if want := filepath.Join(dir, filepath.FromSlash(name)); got != want {
			t.Errorf("ExternalPath(%q) = %q, want %q", name, got, want)
		}
	}
}
