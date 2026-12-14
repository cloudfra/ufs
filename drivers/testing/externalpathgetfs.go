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

package testing

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// externalPathTestFS is the file system the ExternalPath suite needs: one to
// close, and the interface under test.
type externalPathTestFS interface {
	types.SimpleFS
	types.ExternalPathGetFS
}

// externalPathGetFS runs the [types.ExternalPathGetFS] conformance suite.
//
// Nothing here branches on Args.ReadOnly or Args.Bucket: where a name sits
// outside the file system is settled by what the file system is rooted in, not
// by whether it takes writes or stores explicit directories. Nor does anything
// seed a tree, because a host path names where a file would be rather than
// claiming it exists.
//
// A file system that gives no answer for a name is a passing answer, so a
// driver can claim the interface for the part of its tree it can name and leave
// the rest unclaimed. What is pinned is the shape of both answers: a path is
// absolute, carries no "." or ".." element, and sits under the path reported for
// the root, and an error is the [fs.PathError] the interface documents.
func externalPathGetFS(t *testing.T, args Args, createFSFunc func(t *testing.T) types.SimpleFS) {
	t.Run("externalPathGetFS", func(t *testing.T) {
		requireType[types.ExternalPathGetFS](t, args)
		t.Parallel()
		createFS := requireFSTypeFunc[externalPathTestFS](t, createFSFunc)

		externalPathInvalidNames(t, createFS)
		externalPathBelowRoot(t, createFS)
	})
}

// externalPathInvalidNames checks that ExternalPath refuses every invalid name
// with an [fs.PathError] for externalPath, which is what [pathutil.Validate]
// returns before a file system looks anything up. Refusing them is what keeps a
// name like "../outside.txt" from naming a place outside the root.
func externalPathInvalidNames(t *testing.T, createFSFunc func(t *testing.T) externalPathTestFS) {
	t.Run("externalPathInvalidNames", func(t *testing.T) {
		t.Parallel()
		fsys := createFSFunc(t)
		t.Cleanup(ufsTesting.ValidateClose(t, fsys))

		for _, name := range invalidPaths {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				got, err := fsys.ExternalPath(name)
				ufsTesting.AssertInvalidPathError(t, name, err, types.OpExternalPath)
				// AssertInvalidPathError checks the shape of the error only, so
				// the sentinel is checked here too.
				if !errors.Is(err, fs.ErrInvalid) {
					t.Errorf("ExternalPath(%q) = %v, want an error wrapping %v", name, err, fs.ErrInvalid)
				}
				if got != "" {
					t.Errorf("ExternalPath(%q) = %q, want the empty string beside an error", name, got)
				}
			})
		}
	})
}

// externalPathBelowRoot checks what ExternalPath reports for names below the
// root against what it reports for the root itself, which is the pair a caller
// compares when it wants to know whether it may hand a name to a tool that
// reads the host.
func externalPathBelowRoot(t *testing.T, createFSFunc func(t *testing.T) externalPathTestFS) {
	t.Run("externalPathBelowRoot", func(t *testing.T) {
		t.Parallel()
		fsys := createFSFunc(t)
		t.Cleanup(ufsTesting.ValidateClose(t, fsys))

		root, rootErr := fsys.ExternalPath(".")
		if rootErr != nil {
			assertExternalPathError(t, ".", rootErr)
		} else if !filepath.IsAbs(root) || root != filepath.Clean(root) {
			t.Errorf(`ExternalPath(".") = %q, want an absolute path with no "." or ".." element`, root)
		}

		for _, name := range []string{"file.txt", "dir/file.txt", "dir/sub/deep.txt"} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				got, err := fsys.ExternalPath(name)
				if err != nil {
					assertExternalPathError(t, name, err)
					return
				}
				if got == "" {
					t.Errorf("ExternalPath(%q) = %q, want a path or an error", name, got)
					return
				}
				if rootErr != nil {
					t.Errorf("ExternalPath(%q) = %q, want an error: the root has no host path, so nothing below it has one", name, got)
					return
				}
				want := filepath.Join(root, filepath.FromSlash(name))
				if got != want {
					t.Errorf("ExternalPath(%q) = %q, want %q, the path below what ExternalPath reports for the root", name, got, want)
				}
			})
		}
	})
}

// assertExternalPathError requires an error that a file system with a host path
// for some of its names reports for one it cannot name to be the [fs.PathError]
// [types.ExternalPathGetFS] documents, so a caller can read which operation and
// which name the failure is about, and unwrap whatever the backend said.
func assertExternalPathError(t *testing.T, name string, err error) {
	t.Helper()

	pathErr, ok := errors.AsType[*fs.PathError](err)
	if !ok {
		t.Errorf("ExternalPath(%q) = %v, want an *fs.PathError", name, err)
		return
	}
	if pathErr.Op != string(types.OpExternalPath) {
		t.Errorf("ExternalPath(%q) = %v, want an *fs.PathError whose Op is %q", name, err, types.OpExternalPath)
	}
	if pathErr.Path != name {
		t.Errorf("ExternalPath(%q) = %v, want an *fs.PathError whose Path is %q", name, err, name)
	}
}
