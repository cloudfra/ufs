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
	"testing"
	"testing/fstest"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
)

// hostPathFS names a host path through the method [github.com/cloudfra/ufs.AbsPathGetter]
// declares, which is what the fallback reads when a file system has no
// [types.ExternalPathGetFS] of its own. The file system below it names no
// place, so the answer can only come from GetAbsPath.
type hostPathFS struct {
	fstest.MapFS
	err error
}

func (fsys hostPathFS) GetAbsPath(name string) (string, error) {
	return "/host/" + name, fsys.err
}

// bothWaysFS answers the same question through both interfaces, so the test can
// see which one the fallback asks.
type bothWaysFS struct {
	hostPathFS
}

func (fsys bothWaysFS) ExternalPath(string) string {
	return "answered directly"
}

func (bothWaysFS) Close() error { return nil }

var _ types.ExternalPathGetFS = bothWaysFS{}

// TestExternalPathPrefersNativeImplementation checks that a file system that
// names its own place is asked for it, even when it also reports a host path
// that would answer the same question differently.
func TestExternalPathPrefersNativeImplementation(t *testing.T) {
	t.Parallel()
	if got := polyfills.ExternalPath(bothWaysFS{}, "file.txt"); got != "answered directly" {
		t.Errorf("ExternalPath() = %q, want the file system's own answer", got)
	}
}

// TestExternalPathFallbackHostPath checks the fallback reads a host path from a
// file system that reports one, and says nothing when that report fails or the
// name is not one a file system accepts.
func TestExternalPathFallbackHostPath(t *testing.T) {
	t.Parallel()
	if got := polyfills.ExternalPath(hostPathFS{}, "sub/file.txt"); got != "/host/sub/file.txt" {
		t.Errorf("ExternalPath() = %q, want the reported host path", got)
	}

	wantErr := errors.New("not on the host")
	if got := polyfills.ExternalPath(hostPathFS{err: wantErr}, "file.txt"); got != "" {
		t.Errorf("ExternalPath() = %q, want no answer when the host path is refused", got)
	}

	for _, name := range []string{"", "/", "..", "../outside", "a/../b"} {
		if got := polyfills.ExternalPath(hostPathFS{}, name); got != "" {
			t.Errorf("ExternalPath(%q) = %q, want no answer", name, got)
		}
	}
}

// TestExternalPathNoAnswer checks that a file system naming no place outside
// itself answers the empty string, which is what [types.ExternalPathGetFS]
// asks of an implementation that cannot answer.
func TestExternalPathNoAnswer(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{"file.txt": &fstest.MapFile{Data: []byte("x")}}
	if got := polyfills.ExternalPath(fsys, "file.txt"); got != "" {
		t.Errorf("ExternalPath() = %q, want no answer", got)
	}
}
