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

package ufs

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// TestNestFSExternalPathUsesTheMountHoldingTheName checks that a name under a
// mount is answered by the file system that holds it, so the path reported is
// below that mount's root and not below the base file system's.
func TestNestFSExternalPathUsesTheMountHoldingTheName(t *testing.T) {
	t.Parallel()

	baseDir := t.TempDir()
	mountDir := t.TempDir()

	fsys := makeNestFS(t.Context(), mustBaseFS(t, "file://"+baseDir))
	defer ufsTesting.ValidateClose(t, fsys)()

	if err := fsys.addMount("mnt", makeNestFS(t.Context(), mustBaseFS(t, "file://"+mountDir))); err != nil {
		t.Fatalf("addMount(mnt) = %v, want nil", err)
	}

	testCases := []struct {
		name string
		want string
	}{
		{name: "file.txt", want: filepath.Join(baseDir, "file.txt")},
		{name: "mnt/file.txt", want: filepath.Join(mountDir, "file.txt")},
		{name: "mnt/sub/deep.txt", want: filepath.Join(mountDir, "sub", "deep.txt")},
	}
	for _, tc := range testCases {
		got, err := fsys.ExternalPath(tc.name)
		if err != nil {
			t.Fatalf("ExternalPath(%q) = %v, want nil", tc.name, err)
		}
		if got != tc.want {
			t.Errorf("ExternalPath(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestNestFSExternalPathMountWithoutHostPath checks that a name held by a mount
// with no host path reports an error, rather than the path the base file system
// would give the same name.
func TestNestFSExternalPathMountWithoutHostPath(t *testing.T) {
	t.Parallel()

	baseDir := t.TempDir()
	fsys := makeNestFS(t.Context(), mustBaseFS(t, "file://"+baseDir))
	defer ufsTesting.ValidateClose(t, fsys)()

	if err := fsys.addMount("mem", makeNestFS(t.Context(), mustBaseFS(t, "memory:"))); err != nil {
		t.Fatalf("addMount(mem) = %v, want nil", err)
	}

	got, err := fsys.ExternalPath("mem/file.txt")
	if err == nil {
		t.Fatalf("ExternalPath(mem/file.txt) = %q, want an error", got)
	}
	if got != "" {
		t.Errorf("ExternalPath(mem/file.txt) = %q, want the empty string", got)
	}
	if !strings.Contains(err.Error(), "not accessible outside") {
		t.Errorf("error = %v, want it to say the name is not accessible outside of the virtual file system", err)
	}
}

// TestNestFSExternalPathArchiveContentDir checks that the content directory of
// an archive has no host path even when the archive file does: nothing inside
// the archive is unpacked, so a caller cannot reach it on the host.
func TestNestFSExternalPathArchiveContentDir(t *testing.T) {
	t.Parallel()

	fsys := makeNestFS(t.Context(), mustBaseFS(t, "file://"+testAssetsArchivesDir))
	defer ufsTesting.ValidateClose(t, fsys)()

	got, err := fsys.ExternalPath("single-testassets.zip")
	if err != nil {
		t.Fatalf("ExternalPath(single-testassets.zip) = %v, want nil", err)
	}
	if !filepath.IsAbs(got) {
		t.Errorf("ExternalPath(single-testassets.zip) = %q, want an absolute path", got)
	}

	got, err = fsys.ExternalPath("single-testassets.zip.d/index.html")
	if err == nil {
		t.Errorf("ExternalPath(single-testassets.zip.d/index.html) = %q, want an error", got)
	}
}

// TestNestFSExternalPathReportsTheNestPath checks that an error from a mounted
// file system names the path the caller used, the way every other pass-through
// of a mount does.
func TestNestFSExternalPathReportsTheNestPath(t *testing.T) {
	t.Parallel()

	fsys := makeNestFS(t.Context(), mustBaseFS(t, "memory:"))
	defer ufsTesting.ValidateClose(t, fsys)()

	leaf := &relativePathErrFS{WriteFS: mustBaseFS(t, "memory:")}
	if err := fsys.addMount("mnt", makeNestFS(t.Context(), leaf)); err != nil {
		t.Fatalf("addMount(mnt) = %v, want nil", err)
	}

	_, err := fsys.ExternalPath("mnt/sub/file.txt")
	var pathErr *fs.PathError
	if !errors.As(err, &pathErr) {
		t.Fatalf("ExternalPath(mnt/sub/file.txt) = %v, want a *fs.PathError", err)
	}
	if pathErr.Path != "mnt/sub/file.txt" {
		t.Errorf("fs.PathError.Path = %q, want %q", pathErr.Path, "mnt/sub/file.txt")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error = %v, want it to wrap fs.ErrNotExist", err)
	}
}

// relativePathErrFS is a file system with no host path whose ExternalPath
// reports the name it was given, which is relative to its own root.
type relativePathErrFS struct {
	types.WriteFS
}

func (fsys *relativePathErrFS) ExternalPath(name string) (string, error) {
	return "", &fs.PathError{Op: string(types.OpExternalPath), Path: name, Err: fs.ErrNotExist}
}

// TestNestFSExternalPathRejectsInvalidNames checks that a name that is not a
// valid path never becomes a host path outside of the root of the file system.
func TestNestFSExternalPathRejectsInvalidNames(t *testing.T) {
	t.Parallel()

	fsys := makeNestFS(t.Context(), mustBaseFS(t, "file://"+t.TempDir()))
	defer ufsTesting.ValidateClose(t, fsys)()

	for _, name := range []string{"..", "../outside.txt", "a/../../outside.txt", "/etc/passwd", ""} {
		got, err := fsys.ExternalPath(name)
		if got != "" {
			t.Errorf("ExternalPath(%q) = %q, want the empty string", name, got)
		}
		ufsTesting.AssertInvalidPathError(t, name, err, types.OpExternalPath)
	}
}

// TestNestFSExternalPathWhenClosed checks that a closed nest reports that it is
// closed instead of asking the file system below it, which may be gone.
func TestNestFSExternalPathWhenClosed(t *testing.T) {
	t.Parallel()

	refusedWhenClosed(t, func(fsys FS) error {
		_, err := fsys.(types.ExternalPathGetFS).ExternalPath("file.txt")
		return err
	})
}
