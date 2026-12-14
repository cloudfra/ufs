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

package ufs_test

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/decorators/readonlyfs"
	"github.com/cloudfra/ufs/drivers/types"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// TestExternalPathDecoratedMount checks that a mount wrapped in a decorator
// reports where its names sit, the way the mount would unwrapped: what a
// decorator changes is what a caller may do, not where the files are.
func TestExternalPathDecoratedMount(t *testing.T) {
	t.Parallel()

	mount, mountDir := newHostFS(t)
	fsys := newNest(t, t.TempDir(), map[string]types.WriteFS{
		"ro": readonlyfs.New(mount),
	})

	got, err := ufs.ExternalPath(fsys, "ro/file.txt")
	if err != nil {
		t.Fatalf("ExternalPath(ro/file.txt) = %v, want nil", err)
	}
	if want := filepath.Join(mountDir, "file.txt"); got != want {
		t.Errorf("ExternalPath(ro/file.txt) = %q, want %q", got, want)
	}
}

// TestExternalPathDecoratedMountWithoutHostPath checks that a decorator cannot
// lend a host path to a name that never had one: wrapping a memory file system
// keeps its names inside the virtual file system.
func TestExternalPathDecoratedMountWithoutHostPath(t *testing.T) {
	t.Parallel()

	mem, err := ufs.New(t.Context(), "memory://")
	if err != nil {
		t.Fatalf("New(memory://) = %v, want nil", err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, mem))

	fsys := newNest(t, t.TempDir(), map[string]types.WriteFS{
		"mem": readonlyfs.New(mem),
	})

	got, err := ufs.ExternalPath(fsys, "mem/file.txt")
	if err == nil {
		t.Fatalf("ExternalPath(mem/file.txt) = %q, want an error", got)
	}
	if got != "" {
		t.Errorf("ExternalPath(mem/file.txt) = %q, want the empty string beside an error", got)
	}
	if !strings.Contains(err.Error(), "not accessible outside") {
		t.Errorf("error = %v, want it to say the name is not accessible outside of the virtual file system", err)
	}
}

// TestExternalPathDecoratedNest checks that wrapping a whole nest answers for the
// names the nest answers for, rather than for none of them: the decorator asks
// the nest, and the nest asks the file system that holds the name.
func TestExternalPathDecoratedNest(t *testing.T) {
	t.Parallel()

	host, hostDir := newHostFS(t)
	mem, err := ufs.New(t.Context(), "memory://")
	if err != nil {
		t.Fatalf("New(memory://) = %v, want nil", err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, mem))

	nest := newNest(t, t.TempDir(), map[string]types.WriteFS{
		"host": readonlyfs.New(host),
		"mem":  mem,
	})
	guarded := readonlyfs.New(nest)

	got, err := ufs.ExternalPath(guarded, "host/file.txt")
	if err != nil {
		t.Fatalf("ExternalPath(host/file.txt) = %v, want nil", err)
	}
	if want := filepath.Join(hostDir, "file.txt"); got != want {
		t.Errorf("ExternalPath(host/file.txt) = %q, want %q", got, want)
	}

	if got, err := ufs.ExternalPath(guarded, "mem/file.txt"); err == nil {
		t.Errorf("ExternalPath(mem/file.txt) = %q, want the nest's error for a name with no host path", got)
	}
}

// newHostFS returns a file system over its own directory on the host, and that
// directory, so that what a caller is told about a name can be checked against
// where the file really is.
func newHostFS(t *testing.T) (types.WriteFS, string) {
	t.Helper()

	dir := t.TempDir()
	fsys, err := ufs.New(t.Context(), "file://"+dir)
	if err != nil {
		t.Fatalf("New(file://%s) = %v, want nil", dir, err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	return fsys, dir
}

// newNest returns the file system NewFSBuilder builds for a base directory with
// one file system mounted under each key of mounts.
func newNest(t *testing.T, baseDir string, mounts map[string]types.WriteFS) types.WriteFS {
	t.Helper()

	builder := ufs.NewFSBuilder(baseDir)
	for _, mountPath := range slices.Sorted(maps.Keys(mounts)) {
		builder = builder.MountFS(mountPath, mounts[mountPath])
	}
	fsys, err := builder.Build(t.Context())
	if err != nil {
		t.Fatalf("Build() = %v, want nil", err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	return fsys
}
