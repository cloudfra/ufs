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

package host

import (
	"io"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/pathutil"
)

func validateClose(tb testing.TB, closer io.Closer) func() {
	return func() {
		tb.Helper()
		if closer != nil {
			if err := closer.Close(); err != nil {
				tb.Errorf("failed to close %s, %s", closer, err)
			}
		}
	}
}

// writeFile creates name in fsys holding content.
func writeFile(fsys types.WriteFS, name, content string) (err error) {
	f, err := fsys.Create(name)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
	}()
	_, err = f.WriteString(content)
	return err
}

// testAssetsFilesDir is the directory of files that were archived into
// testassets.tar.gz by the test asset generation step.
var testAssetsFilesDir = filepath.Join("..", "testing", "testassets", "files")

// loadTestAssets walks testAssetsFilesDir and returns a path→content map for every file.
func loadTestAssets(tb testing.TB) map[string][]byte {
	tb.Helper()
	src := osutil.DirFS(testAssetsFilesDir)
	result := make(map[string][]byte)
	err := fs.WalkDir(src, pathutil.CwdPath, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		result[p] = data
		return nil
	})
	if err != nil {
		tb.Fatalf("loadTestAssets: %v", err)
	}
	return result
}

// newMemFS returns a memory file system opened as ufs.New opens one, closed and
// checked when the test ends. The FUSE node tests and the ProjFS tests both
// use it, so it lives here, in a file every platform builds.
func newMemFS(t *testing.T) types.WriteFS {
	t.Helper()
	fsys, err := ufs.New(t.Context(), "memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(validateClose(t, fsys))
	return fsys
}
