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

package restrictfs

import (
	"path/filepath"
	"testing"

	"github.com/cloudfra/ufs"
)

func TestMountPointsKeepTheirName(t *testing.T) {
	root, _ := newTree(t, map[string]string{"notes.txt": "a note", "other/secrets/a.txt": "a"})
	served, _ := newTree(t, map[string]string{
		"plain.txt": "plain", "id_rsa": "a key", "secrets/b.txt": "b", "own.txt": "mine",
	})
	open := func(opts Options) func(name string) error {
		secrets, err := ufs.NewFSBuilder(served).Mount(".ssh", served).Build(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		tree, err := ufs.NewFSBuilder(root).MountFS("secrets", secrets).Mount("docs", served).Build(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		fsys := restrict(t, tree, opts)

		return func(name string) error { return closing(fsys.Open(name)) }
	}

	assertRefused(t, "Open without the option", open(Options{})("secrets/plain.txt"))

	exempt := open(Options{
		MountPoints: []string{"secrets", "docs", "secrets/.ssh"},
		Files:       []string{filepath.Join(served, "own.txt")},
	})
	for _, name := range []string{"secrets", "secrets/plain.txt", "docs/plain.txt", "secrets/.ssh", "secrets/.ssh/plain.txt"} {
		if err := exempt(name); err != nil {
			t.Errorf("Open(%q) = %v, want nil", name, err)
		}
	}
	for _, name := range []string{
		"secrets/id_rsa", "docs/id_rsa", "secrets/.ssh/id_rsa", "secrets/secrets/b.txt",
		"other/secrets/a.txt", "docs/secrets/b.txt", "secrets/own.txt", "SECRETS/plain.txt",
	} {
		assertRefused(t, "Open "+name, exempt(name))
	}

	// A mount point that no pattern marks does not change what a path means.
	whole := open(Options{Patterns: []string{"docs/plain.txt"}, MountPoints: []string{"docs"}})
	assertRefused(t, "Open docs/plain.txt", whole("docs/plain.txt"))
}

func TestNewRejectsBadMountPoints(t *testing.T) {
	_, inner := newTree(t, nil)
	for _, name := range []string{"", "/secrets", "a/../b"} {
		if _, err := New(inner, Options{MountPoints: []string{name}}); err == nil {
			t.Errorf("New() with the mount point %q = nil, want an error", name)
		}
	}
}
