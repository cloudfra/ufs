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

package polyfills_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

// TestExternalPathAsksTheFileSystem checks that a file system reporting where its
// names sit answers for itself, and that its answer is not wrapped or rewritten.
func TestExternalPathAsksTheFileSystem(t *testing.T) {
	t.Parallel()

	fsys := hostPathFS{dir: filepath.Join(string(filepath.Separator), "host")}
	got, err := polyfills.ExternalPath(fsys, "dir/file.txt")
	if err != nil {
		t.Fatalf("ExternalPath(dir/file.txt) = %v, want nil", err)
	}
	if want := filepath.Join(fsys.dir, "dir", "file.txt"); got != want {
		t.Errorf("ExternalPath(dir/file.txt) = %q, want %q", got, want)
	}
}

// TestExternalPathOSRoot checks the one file system that has a host path without
// reporting one: an open directory on the host answers below itself.
func TestExternalPathOSRoot(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})

	for _, name := range []string{".", "dir/file.txt"} {
		got, err := polyfills.ExternalPath(root, name)
		if err != nil {
			t.Fatalf("ExternalPath(%q) = %v, want nil", name, err)
		}
		if want := filepath.Join(dir, filepath.FromSlash(name)); got != want {
			t.Errorf("ExternalPath(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestExternalPathOSRootOpenedRelatively checks that a root opened by a path
// relative to the working directory is still answered with an absolute path:
// os.Root.Name reports the path os.OpenRoot was given, unchanged.
func TestExternalPathOSRootOpenedRelatively(t *testing.T) {
	t.Parallel()

	dir, err := os.MkdirTemp(".", "externalpath-osroot-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Errorf("RemoveAll(%s) = %v, want nil", dir, err)
		}
	})
	absDir, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatalf("os.OpenRoot(%q) = %v, want nil", dir, err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})

	for _, name := range []string{".", "sub/dir/file.txt"} {
		got, err := polyfills.ExternalPath(root, name)
		if err != nil {
			t.Fatalf("ExternalPath(%q) = %v, want nil", name, err)
		}
		if !filepath.IsAbs(got) {
			t.Errorf("ExternalPath(%q) = %q, want an absolute path", name, got)
		}
		if want := filepath.Join(absDir, filepath.FromSlash(name)); got != want {
			t.Errorf("ExternalPath(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestExternalPathNoHostPath checks that a file system with nothing on the host is
// refused with an error naming it, and that a name that is not a valid path is
// refused before any path is put together, so the answer never points above the
// root.
func TestExternalPathNoHostPath(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{"dir/file.txt": &fstest.MapFile{Data: []byte("x")}}
	for _, name := range []string{".", "dir/file.txt"} {
		got, err := polyfills.ExternalPath(fsys, name)
		if err == nil {
			t.Errorf("ExternalPath(%q) = %q, want an error", name, got)
			continue
		}
		if got != "" {
			t.Errorf("ExternalPath(%q) = %q, want the empty string beside an error", name, got)
		}
		if !strings.Contains(err.Error(), "not accessible outside") {
			t.Errorf("ExternalPath(%q) = %v, want it to say the name is not accessible outside of the virtual file system", name, err)
		}
	}

	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	hostLess := []any{fsys, root}
	for _, name := range []string{"", "..", "a/../b", "/absolute"} {
		for _, store := range hostLess {
			got, err := polyfills.ExternalPath(store, name)
			if !errors.Is(err, fs.ErrInvalid) {
				t.Errorf("ExternalPath(%T, %q) = %q, %v, want an error wrapping fs.ErrInvalid", store, name, got, err)
			}
			if got != "" {
				t.Errorf("ExternalPath(%T, %q) = %q, want the empty string beside an error", store, name, got)
			}
		}
	}
}

// hostPathFS is a file system that reports where its names sit: below the
// directory it names.
type hostPathFS struct {
	dir string
}

var _ types.ExternalPathGetFS = hostPathFS{}

// ExternalPath is [types.ExternalPathGetFS].
func (fsys hostPathFS) ExternalPath(name string) (string, error) {
	return filepath.Join(fsys.dir, filepath.FromSlash(name)), nil
}
