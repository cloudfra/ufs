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
	"path/filepath"
	"sync"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
)

// TestConcurrentUse shares one wrapper between goroutines, as a server does, for
// the race detector to watch.
func TestConcurrentUse(t *testing.T) {
	dir, inner := newTree(t, map[string]string{
		"plain.txt": "a note", "id_rsa": "a key", "own.txt": "mine",
		"notes.txt": privateKeyPEM(t, "PRIVATE KEY"),
	})
	fsys := restrict(t, inner, Options{Files: []string{filepath.Join(dir, "own.txt")}})

	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			for range 50 {
				if got, err := fsys.ReadFile("plain.txt"); err != nil || string(got) != "a note" {
					t.Errorf("ReadFile(plain.txt) = %q, %v, want its body", got, err)
				}
				if err := closing(fsys.Open("plain.txt")); err != nil {
					t.Errorf("Open(plain.txt) = %v, want nil", err)
				}
				for _, name := range []string{"id_rsa", "own.txt", "notes.txt"} {
					if err := closing(fsys.Open(name)); !errors.Is(err, ErrProtected) {
						t.Errorf("Open(%s) = %v, want ErrProtected", name, err)
					}
				}
				if err := listAll(fsys); err != nil {
					t.Error(err)
				}
			}
		})
	}
	group.Wait()
}

// listAll describes every entry of the root.
func listAll(fsys types.FS) error {
	entries, err := fsys.ReadDir(".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if _, err := entry.Info(); err != nil {
			return err
		}
	}

	return nil
}
