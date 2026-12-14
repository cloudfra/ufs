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
	"os"
	"path/filepath"
	"strings"
	"testing"

	ufsTesting "github.com/cloudfra/ufs/testing"
)

func TestExternalPath(t *testing.T) {
	t.Parallel()

	supportedFS := map[string]bool{
		"localFS":            true,
		"tempMountFS":        true,
		"nestFS.localFS":     true,
		"nestFS.tempMountFS": true,
	}

	for _, tc := range getAllExceptAngryTestCaseList() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fsys := tc.createFS(t)
			defer ufsTesting.ValidateClose(t, fsys)()

			got, err := ExternalPath(fsys, "file.txt")
			if supportedFS[tc.name] {
				if err != nil {
					t.Fatalf("ExternalPath() returned unexpected error: %v", err)
				}
				if !filepath.IsAbs(got) {
					t.Errorf("ExternalPath() = %q, want absolute path", got)
				}

				baseDir, err := ExternalPath(fsys, ".")
				if err != nil {
					t.Fatalf("ExternalPath(., ) = %v", err)
				}
				want := baseDir + string(filepath.Separator) + "file.txt"
				if got != want {
					t.Errorf("ExternalPath() = %q, want %q", got, want)
				}

				subPath, err := ExternalPath(fsys, "sub/dir/deep.txt")
				if err != nil {
					t.Fatalf("ExternalPath(sub/dir/deep.txt) = %v", err)
				}
				wantSub := baseDir + string(filepath.Separator) + "sub" + string(filepath.Separator) + "dir" + string(filepath.Separator) + "deep.txt"
				if subPath != wantSub {
					t.Errorf("ExternalPath(sub/dir/deep.txt) = %q, want %q", subPath, wantSub)
				}
			} else {
				if err == nil {
					t.Fatalf("ExternalPath() = %q, want error for unsupported FS", got)
				}
				if !strings.Contains(err.Error(), "not accessible outside") {
					t.Errorf("error = %q, want it to mention 'not accessible outside'", err)
				}
			}
		})
	}
}

// TestExternalPathRejectsInvalidNames checks that ExternalPath does not turn a name that
// is not a valid path, such as one with "..", into a host path outside of the
// file system's root.
func TestExternalPathRejectsInvalidNames(t *testing.T) {
	t.Parallel()

	for _, tc := range getAllExceptAngryTestCaseList() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fsys := tc.createFS(t)
			defer ufsTesting.ValidateClose(t, fsys)()

			for _, name := range []string{"..", "../outside.txt", "a/../../outside.txt", "/etc/passwd", ""} {
				if got, err := ExternalPath(fsys, name); err == nil {
					t.Errorf("ExternalPath(%q) = %q, want an error", name, got)
				}
			}
		})
	}
}

func TestExternalPathOSRootRejectsInvalidNames(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, root)()

	if got, err := ExternalPath(root, "../outside.txt"); err == nil {
		t.Errorf("ExternalPath(../outside.txt) = %q, want an error", got)
	}
	if _, err := ExternalPath(root, "inside.txt"); err != nil {
		t.Errorf("ExternalPath(inside.txt) = %v, want nil", err)
	}
}

// TestExternalPathOSRootOpenedRelatively checks that a root opened by a path
// relative to the working directory answers an absolute path through this
// package, which is what [types.ExternalPathGetFS] promises.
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
	defer ufsTesting.ValidateClose(t, root)()

	for _, name := range []string{".", "sub/dir/deep.txt"} {
		got, err := ExternalPath(root, name)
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
