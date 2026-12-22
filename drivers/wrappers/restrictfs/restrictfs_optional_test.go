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
	"maps"
	"os"
	"path"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

func TestOptionalOperationsOnPlainNames(t *testing.T) {
	dir, inner := newTree(t, treeFiles)
	fsys := restrict(t, inner, Options{})
	when := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, step := range []struct {
		what string
		call func() error
	}{
		{"Mkdir", func() error { return fsys.(types.MkdirFS).Mkdir("made", 0o750) }},
		{"WriteFile", func() error { return fsys.(types.WriteFileFS).WriteFile("made/a.txt", []byte("a"), 0o600) }},
		{"CopyFile", func() error { return fsys.(types.CopyFileFS).CopyFile("made/a.txt", "made/b.txt") }},
		{"Chmod", func() error { return fsys.(types.ChmodFS).Chmod("made/a.txt", 0o600) }},
		{"Chtimes", func() error { return fsys.(types.ChtimesFS).Chtimes("made/a.txt", when, when) }},
		{"BatchCreate", func() error {
			return ops.BatchCreate(fsys, types.BatchFile{Name: "made/c.txt", Data: []byte("c")})
		}},
	} {
		if err := step.call(); err != nil {
			t.Errorf("%s = %v, want nil", step.what, err)
		}
	}
	// The disk below has neither, which the wrapper has to say as it is.
	for what, err := range map[string]error{
		"Chown":  fsys.(types.ChownFS).Chown("notes.txt", -1, -1),
		"Lchown": fsys.(types.LchownFS).Lchown("notes.txt", -1, -1),
	} {
		if err != nil && !errors.Is(err, errors.ErrUnsupported) {
			t.Errorf("%s = %v, want nil or errors.ErrUnsupported", what, err)
		}
	}
	for name, want := range map[string]string{"made/a.txt": "a", "made/b.txt": "a", "made/c.txt": "c"} {
		if got, err := fs.ReadFile(os.DirFS(dir), name); err != nil || string(got) != want {
			t.Errorf("%s holds %q, %v, want %q", name, got, err, want)
		}
	}
	if got, err := fsys.(types.ExternalPathGetFS).ExternalPath("notes.txt"); err != nil || path.Base(got) != "notes.txt" && got == "" {
		t.Errorf("ExternalPath(notes.txt) = %q, %v, want its host path", got, err)
	}
	if parent, isDir, err := fsys.(types.ClosestParentFS).ClosestParent("sub/absent/file.txt"); err != nil || parent != "sub" || !isDir {
		t.Errorf("ClosestParent = %q, %v, %v, want the folder sub", parent, isDir, err)
	}
}

// TestBatchStopsAtARestrictedName puts the restricted name last. A batch is best
// effort, so the files before it may well be written.
func TestBatchStopsAtARestrictedName(t *testing.T) {
	dir, inner := newTree(t, treeFiles)
	fsys := restrict(t, inner, Options{})
	err := ops.BatchCreate(fsys, types.BatchFile{Name: "first.txt"}, types.BatchFile{Name: "keys/server.key"})
	assertRefused(t, "BatchCreate", err)
	assertTreeUnchanged(t, dir)
}

// TestListingsKeepEveryName goes through each way of listing a tree. Restricted
// names are visible in all of them, and described by none.
func TestListingsKeepEveryName(t *testing.T) {
	_, inner := newTree(t, treeFiles)
	fsys := restrict(t, inner, Options{})

	matches, err := fs.Glob(fsys, "*/*")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".ssh/config", "deploy/prod", "keys/server.key", "sub/deep", "sub/plain.txt"}
	if !slices.Equal(matches, want) {
		t.Errorf("Glob(*/*) = %q, want %q", matches, want)
	}
	if _, err := fs.Glob(fsys, "["); !errors.Is(err, path.ErrBadPattern) {
		t.Errorf("Glob([) = %v, want path.ErrBadPattern", err)
	}

	var names []string
	if err := ops.ForEachFilename(fsys, ".", func(name string) error {
		names = append(names, name)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(names)
	if all := slices.Sorted(maps.Keys(treeFiles)); !slices.Equal(names, all) {
		t.Errorf("ForEachFilename = %q, want %q", names, all)
	}
	if err := ops.ForEachFileInfo(fsys, ".", func(info fs.FileInfo) error {
		plain := slices.Contains([]string{"notes.txt", "plain.txt", "two.txt"}, path.Base(info.Name()))
		if plain == (info.Size() == 0) {
			t.Errorf("ForEachFileInfo reports %q with size %d", info.Name(), info.Size())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestWatchDropsRestrictedNames writes a restricted and a plain file and expects
// to hear of the plain one alone.
func TestWatchDropsRestrictedNames(t *testing.T) {
	dir, inner := newTree(t, treeFiles)
	fsys := restrict(t, inner, Options{})
	var mu sync.Mutex
	var seen []string
	watch, err := fsys.(types.Watcher).Watch(t.Context(), ".", func(_ types.NotifyOp, name string) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, name)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close() //nolint:errcheck // The test is over.
	writeHost(t, dir+"/keys/server.key", "changed")
	writeHost(t, dir+"/keys/new.key", "new")
	writeHost(t, dir+"/notes.txt", "changed")
	ufsTesting.WaitFor(t, 10*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()

		return slices.Contains(seen, "notes.txt")
	})
	mu.Lock()
	defer mu.Unlock()
	for _, name := range seen {
		if path.Ext(name) == ".key" {
			t.Errorf("the watch reports %q", name)
		}
	}
}

// notWatching is a file system that offers no more than [types.FS].
type notWatching struct{ types.FS }

func TestWatchIsClaimedOnlyWhenItWorks(t *testing.T) {
	_, inner := newTree(t, nil)
	if _, ok := restrict(t, notWatching{inner}, Options{}).(types.Watcher); ok {
		t.Error("the wrapper claims to watch over a file system that does not")
	}
}
