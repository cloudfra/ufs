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

package restrictfs_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/drivers/wrappers/restrictfs"
)

// A server gives out a folder without the keys in it and without its own
// configuration, whatever that is called.
func ExampleNew() {
	dir, err := os.MkdirTemp("", "restrictfs")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir) //nolint:errcheck // A folder for this example.
	for _, name := range []string{"notes.txt", "server.key", "settings.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("content"), 0o600); err != nil {
			log.Panic(err)
		}
	}

	tree, err := ufs.New(context.Background(), dir)
	if err != nil {
		log.Panic(err)
	}
	fsys, err := restrictfs.New(tree.(types.FS), restrictfs.Options{
		Files: []string{filepath.Join(dir, "settings.yaml")},
	})
	if err != nil {
		log.Panic(err)
	}
	defer fsys.Close() //nolint:errcheck // Nothing was written.

	for _, name := range []string{"notes.txt", "server.key", "settings.yaml"} {
		_, err := fsys.ReadFile(name)
		fmt.Println(name, errors.Is(err, fs.ErrPermission))
	}
	// Output:
	// notes.txt false
	// server.key true
	// settings.yaml true
}
