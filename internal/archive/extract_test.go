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

package archive

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	ufsTesting "github.com/cloudfra/ufs/testing"
)

func TestExtractRoundTrip(t *testing.T) {
	t.Parallel()
	archiveExts := []string{".tar", ".tar.gz", ".zip"}
	for _, ext := range archiveExts {
		t.Run(ext, func(t *testing.T) {
			t.Parallel()
			srcDir, want := makeTree(t)
			name := filepath.Join(t.TempDir(), "out"+ext)
			file, err := os.Create(filepath.Clean(name))
			if err != nil {
				t.Fatalf("cannot create %s, %v", name, err)
			}
			if err := Create(t.Context(), name, srcDir, file); err != nil {
				t.Fatalf("Create(%q) failed, %v, %v", name, err, file.Close())
			}
			if err := file.Close(); err != nil {
				t.Fatalf("cannot close %s, %v", name, err)
			}
			extractDir := t.TempDir()
			if err := Extract(t.Context(), name, extractDir); err != nil {
				t.Fatalf("Extract(%q) failed, %v", name, err)
			}
			got := walkTree(t, extractDir)
			compareArchiveTrees(t, want, got)
		})
	}
}

// TestExtractZipSlip asserts an entry whose name points outside the target
// directory fails Extract instead of writing there.
func TestExtractZipSlip(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "evil.zip")
	file, err := os.Create(filepath.Clean(name))
	if err != nil {
		t.Fatalf("cannot create %s, %v", name, err)
	}
	zw := zip.NewWriter(file)
	w, err := zw.Create("../escaped.txt")
	if err != nil {
		t.Fatalf("cannot write evil entry, %v", err)
	}
	if _, err := w.Write([]byte("nope")); err != nil {
		t.Fatalf("cannot write evil contents, %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("cannot close zip writer, %v", err)
	}
	ufsTesting.ValidateClose(t, file)()

	extractDir := t.TempDir()
	if err := Extract(t.Context(), name, extractDir); err == nil {
		t.Error("Extract of an escaping entry succeeded, want an error")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(extractDir), "escaped.txt")); err == nil {
		t.Error("escaping entry wrote outside the target directory")
	}
}

// walkTree lists a directory tree by path the way readArchiveTree lists an
// archive: the contents of a file, empty for a directory or a symlink.
func walkTree(t *testing.T, dir string) createRoundTripTree {
	t.Helper()
	tree := createRoundTripTree{}
	err := filepath.WalkDir(dir, func(full string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		path, err := filepath.Rel(dir, full)
		if err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			tree[filepath.ToSlash(path)] = ""
			return nil
		}
		contents, err := os.ReadFile(full) //nolint:gosec // a path this test built from its own temp dir
		if err != nil {
			return err
		}
		tree[filepath.ToSlash(path)] = string(contents)
		return nil
	})
	if err != nil {
		t.Fatalf("cannot walk %s, %v", dir, err)
	}
	return tree
}
