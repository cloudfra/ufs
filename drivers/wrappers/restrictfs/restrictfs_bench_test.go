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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
)

// benchTree is a folder on disk with a listing of the size a photo library has.
func benchTree(b *testing.B) (types.FS, Options) {
	b.Helper()
	dir, inner := newTree(b, map[string]string{
		"a/b/c/small.txt": strings.Repeat("x", 4<<10),
		"a/b/c/limit.txt": strings.Repeat("x", defaultScanBytes),
		"a/b/c/large.bin": strings.Repeat("x", 1<<20),
		"own.key":         "mine",
		"own.yaml":        "mine",
	})
	if err := os.Mkdir(filepath.Join(dir, "many"), 0o700); err != nil {
		b.Fatal(err)
	}
	for i := range 5000 {
		if err := os.WriteFile(filepath.Join(dir, "many", fmt.Sprintf("photo-%04d.jpg", i)), nil, 0o600); err != nil {
			b.Fatal(err)
		}
	}

	return inner, Options{Files: []string{filepath.Join(dir, "own.key"), filepath.Join(dir, "own.yaml")}}
}

// BenchmarkCost measures what a web server does with a tree on disk, with and
// without the wrapper around it.
func BenchmarkCost(b *testing.B) {
	inner, opts := benchTree(b)
	fsys, err := New(inner, opts)
	if err != nil {
		b.Fatal(err)
	}
	for _, test := range []struct {
		name string
		call func(fsys types.FS) error
	}{
		{"ListNames5000", func(fsys types.FS) error { _, err := fsys.ReadDir("many"); return err }},
		{"ListInfos5000", listInfos},
		{"Stat", func(fsys types.FS) error { _, err := fsys.Stat("a/b/c/small.txt"); return err }},
		{"Read4KiB", func(fsys types.FS) error { return readAll(fsys, "a/b/c/small.txt") }},
		{"Read64KiB", func(fsys types.FS) error { return readAll(fsys, "a/b/c/limit.txt") }},
		{"Read1MiB", func(fsys types.FS) error { return readAll(fsys, "a/b/c/large.bin") }},
	} {
		for _, side := range []struct {
			name string
			fsys types.FS
		}{{"inner", inner}, {"restricted", fsys}} {
			b.Run(test.name+"/"+side.name, func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if err := test.call(side.fsys); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// listInfos lists a folder the way an index page with sizes does.
func listInfos(fsys types.FS) error {
	entries, err := fsys.ReadDir("many")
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

// readAll opens name and reads it to its end.
func readAll(fsys types.FS, name string) error {
	file, err := fsys.Open(name)
	if err != nil {
		return err
	}
	if _, err := io.Copy(io.Discard, file); err != nil {
		return err
	}

	return file.Close()
}
