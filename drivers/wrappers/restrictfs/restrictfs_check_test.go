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
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
)

func TestCheck(t *testing.T) {
	dir, inner := newTree(t, map[string]string{
		"plain.txt": "a note", "id_rsa": "a key", "own.txt": "mine",
		"notes.txt":   privateKeyPEM(t, "PRIVATE KEY"),
		"clean/a.txt": "a", "holds/deep/id_rsa": "a key",
	})
	symlink(t, dir, "id_rsa", "link.txt")
	fsys := restrict(t, inner, Options{Files: []string{filepath.Join(dir, "own.txt")}})

	for _, name := range []string{".", "plain.txt", "missing.txt", "clean", "holds"} {
		if err := Check(fsys, name); err != nil {
			t.Errorf("Check(%q) = %v, want nil", name, err)
		}
	}
	for _, name := range []string{"id_rsa", "ID_RSA", "link.txt", "own.txt", "notes.txt", "holds/deep/id_rsa", "missing/id_rsa"} {
		assertRefused(t, "Check "+name, Check(fsys, name))
	}

	for _, name := range []string{"plain.txt", "missing.txt", "clean", "notes.txt"} {
		if err := CheckTree(fsys, name); err != nil {
			t.Errorf("CheckTree(%q) = %v, want nil", name, err)
		}
	}
	for _, name := range []string{".", "id_rsa", "holds", "holds/deep", "own.txt"} {
		assertRefused(t, "CheckTree "+name, CheckTree(fsys, name))
	}
}

func TestCheckNeedsTheWrapper(t *testing.T) {
	_, inner := newTree(t, map[string]string{"plain.txt": "a note"})
	for call, err := range map[string]error{
		"Check": Check(inner, "plain.txt"), "CheckTree": CheckTree(inner, "plain.txt"),
	} {
		if !errors.Is(err, errors.ErrUnsupported) {
			t.Errorf("%s() of an unguarded file system = %v, want ErrUnsupported", call, err)
		}
	}
	if err := Check(restrict(t, inner, Options{}), "../plain.txt"); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("Check(../plain.txt) = %v, want ErrInvalid", err)
	}
}
