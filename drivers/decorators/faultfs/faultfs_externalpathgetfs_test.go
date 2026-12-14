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

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/core"
	"github.com/cloudfra/ufs/drivers/types"
)

// TestExternalPathUsesTheWrappedFileSystem checks that a faulted file system
// reports the host paths of the file system it wraps, which is what lets a
// caller of a decorated store read a file with a host tool.
func TestExternalPathUsesTheWrappedFileSystem(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	host, err := ufs.New(t.Context(), "file://"+dir)
	if err != nil {
		t.Fatalf("New(file://%s) = %v, want nil", dir, err)
	}
	t.Cleanup(func() {
		if err := host.Close(); err != nil {
			t.Errorf("Close() = %v, want nil", err)
		}
	})

	fsys, err := newFaultFS(host, Options{})
	if err != nil {
		t.Fatal(err)
	}

	hostFS, ok := fsys.(types.ExternalPathGetFS)
	if !ok {
		t.Fatalf("%T over a file system with host paths does not implement ExternalPathGetFS", fsys)
	}
	got, err := hostFS.ExternalPath("dir/file.txt")
	if err != nil {
		t.Fatalf("ExternalPath(dir/file.txt) = %v, want nil", err)
	}
	if want := filepath.Join(dir, "dir", "file.txt"); got != want {
		t.Errorf("ExternalPath(dir/file.txt) = %q, want %q", got, want)
	}
}

// TestExternalPathWrappedWithoutHostPath checks that faulting a file system with
// no host path keeps that answer rather than making one up, and names the file
// system that has none.
func TestExternalPathWrappedWithoutHostPath(t *testing.T) {
	t.Parallel()

	fsys, err := newFaultFS(core.MakeMemFS("memory://inner"), Options{})
	if err != nil {
		t.Fatal(err)
	}

	hostFS, ok := fsys.(types.ExternalPathGetFS)
	if !ok {
		t.Fatalf("%T over a file system with no host paths does not implement ExternalPathGetFS", fsys)
	}
	got, err := hostFS.ExternalPath("file.txt")
	if got != "" {
		t.Errorf("ExternalPath(file.txt) = %q, want the empty string beside an error", got)
	}
	pathErr, ok := errors.AsType[*fs.PathError](err)
	if !ok {
		t.Fatalf("ExternalPath(file.txt) = %v, want an *fs.PathError", err)
	}
	if pathErr.Op != string(types.OpExternalPath) || pathErr.Path != "file.txt" {
		t.Errorf("ExternalPath(file.txt) = %v, want an *fs.PathError for %s file.txt", err, types.OpExternalPath)
	}
	if !strings.Contains(err.Error(), "memory://inner") {
		t.Errorf("error = %v, want it to name the wrapped file system that has no host path", err)
	}
}
