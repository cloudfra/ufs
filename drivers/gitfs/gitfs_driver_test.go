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

//go:build !aix && !wasip1

package gitfs

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	ufsdriversTesting "github.com/cloudfra/ufs/drivers/testing"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
)

// TestGitFSDriver runs the read-only conformance suite: gitfs refuses every
// write (#560), so it is held to the read suites and the refusals. The source
// repository is built once for the whole run rather than once per fixture, and
// each fixture clones it, which is the part of New under test.
func TestGitFSDriver(t *testing.T) {
	srcDir, err := osutil.MkdirTemp("", "gitfssrc*.git")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := osutil.RemoveAll(srcDir); err != nil {
			t.Errorf("osutil.RemoveAll(%q) = %v", srcDir, err)
		}
	})
	if err := initTestGitRepo(t, srcDir, map[string]string{
		"hello.txt":     "hello world",
		"readme.md":     "# Test Repo",
		"docs/guide.md": "a nested file",
	}); err != nil {
		t.Fatalf("initTestGitRepo: %v", err)
	}
	// Use a file:// URI so String() reports a URI rather than a bare path.
	srcURI := (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(srcDir), "/")}).String()

	ufsdriversTesting.FS(t, ufsdriversTesting.Args{ReadOnly: true, Bucket: true}, func(t *testing.T) types.SimpleFS {
		fsys, err := New(t.Context(), srcURI)
		if err != nil {
			t.Fatalf("cannot create gitFS %q, %s", srcURI, err)
		}
		return fsys
	})
}
