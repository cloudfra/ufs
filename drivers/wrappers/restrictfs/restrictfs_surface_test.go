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
	"io/fs"
	"reflect"
	"slices"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
)

// surface is every method the wrapper offers. A method that is not here has not
// been checked against the policy, so adding one means adding its refusal.
var surface = []string{
	"Close", "Create", "DeviceInfo", "InnerFS", "IsMountedArchiveDir", "IsSame",
	"Lstat", "MkdirAll", "Open", "OpenFile", "ReadDir", "ReadFile", "ReadLink",
	"Release", "Remove", "RemoveAll", "Rename", "Stat", "String", "URI",
}

// TestSurface keeps an interface of the inner file system from reaching a caller
// around the policy: the wrapper promotes nothing and has no unlisted method.
func TestSurface(t *testing.T) {
	_, inner := newTree(t, nil)
	fsys := reflect.TypeOf(restrict(t, inner, Options{}))
	var got []string
	for method := range fsys.Methods() {
		got = append(got, method.Name)
	}
	if !slices.Equal(got, surface) {
		t.Errorf("the wrapper has the methods %q, want %q", got, surface)
	}
	for _, typ := range []reflect.Type{fsys.Elem(), reflect.TypeFor[guardedEntry]()} {
		for field := range typ.Fields() {
			if field.Anonymous || field.IsExported() {
				t.Errorf("%v exposes its field %s", typ, field.Name)
			}
		}
	}
}

// TestInnerHandlesAreNotListed checks that neither an entry nor a folder handle
// gives a caller the inner one to assert more interfaces on.
func TestInnerHandlesAreNotListed(t *testing.T) {
	_, inner := newTree(t, treeFiles)
	fsys := restrict(t, inner, Options{})
	entries, err := fsys.ReadDir("keys")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if _, ok := entry.(fs.FileInfo); ok {
			t.Errorf("the entry %q answers as its own fs.FileInfo", entry.Name())
		}
	}
	dir, err := fsys.Open("keys")
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close() //nolint:errcheck // Read only.
	if _, ok := dir.(interface {
		Readdir(count int) ([]fs.FileInfo, error)
	}); ok {
		t.Error("the handle of a folder lists around the policy with Readdir")
	}
	if _, ok := fsys.(types.Watcher); ok {
		t.Error("the wrapper claims to watch, which nothing here checks")
	}
}
