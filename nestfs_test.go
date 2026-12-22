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

package ufs

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/pathutil"
	ufsTesting "github.com/cloudfra/ufs/testing"
	"github.com/google/go-cmp/cmp"
)

func TestNewNestFSInvalid(t *testing.T) {
	_, err := newNestFS(t.Context(), "invalid://scheme")
	if err == nil {
		t.Fatal("newNestFS with invalid scheme should return an error")
	}
}

func TestMountMap(t *testing.T) {
	mm := makeMountMap("test")
	defer ufsTesting.WantCloseError(t, mm)()
	mfs := mustBaseFS(t, "memory:///")
	afs := mustBaseFS(t, "angry:")
	nfs := mustBaseFS(t, "null:")

	ufsTesting.Must(t, mm.put("mounts/null", makeNestFS(t.Context(), nfs)))
	ufsTesting.Must(t, mm.put("mounts/mem", makeNestFS(t.Context(), mfs)))
	ufsTesting.Must(t, mm.put("mounts/angry", makeNestFS(t.Context(), afs)))
	ufsTesting.Must(t, mm.put("null", makeNestFS(t.Context(), nfs)))
	ufsTesting.Must(t, mm.put("mem", makeNestFS(t.Context(), mfs)))
	ufsTesting.Must(t, mm.put("angry", makeNestFS(t.Context(), afs)))
	ufsTesting.Must(t, mm.put("mounts/level2/a/null", makeNestFS(t.Context(), nfs)))
	ufsTesting.Must(t, mm.put("mounts/level2/a/mem", makeNestFS(t.Context(), mfs)))
	ufsTesting.Must(t, mm.put("mounts/level2/angry", makeNestFS(t.Context(), afs)))
	if err := mm.put("mounts/level2/angry/angry", makeNestFS(t.Context(), afs)); err == nil {
		t.Fatal("'mounts/level2/angry/angry' should not be mountable because of 'mounts/level2/angry'")
	}
	if err := mm.put("mounts", makeNestFS(t.Context(), afs)); err == nil {
		t.Fatal("'mounts' should not be mountable because of 'mounts/null'")
	}

	testCases := []struct {
		input                   string
		wantDirectoryList       []string
		wantGetMatchesBySubPath []string
		wantMountPath           string
		wantMountSubPath        string
	}{
		{
			input:                   "",
			wantDirectoryList:       []string{"angry", "mem", "mounts", "null"},
			wantGetMatchesBySubPath: []string{"angry", "mem", "mounts/angry", "mounts/level2/a/mem", "mounts/level2/a/null", "mounts/level2/angry", "mounts/mem", "mounts/null", "null"},
			wantMountPath:           "",
			wantMountSubPath:        "",
		},
		{
			input:                   pathutil.CwdPath,
			wantDirectoryList:       []string{"angry", "mem", "mounts", "null"},
			wantGetMatchesBySubPath: []string{"angry", "mem", "mounts/angry", "mounts/level2/a/mem", "mounts/level2/a/null", "mounts/level2/angry", "mounts/mem", "mounts/null", "null"},
			wantMountPath:           "",
			wantMountSubPath:        "",
		},
		{
			input:                   "mounts",
			wantDirectoryList:       []string{"angry", "level2", "mem", "null"},
			wantGetMatchesBySubPath: []string{"angry", "level2/a/mem", "level2/a/null", "level2/angry", "mem", "null"},
			wantMountPath:           "",
			wantMountSubPath:        "",
		},
		{
			input:                   "mounts/level2",
			wantDirectoryList:       []string{"a", "angry"},
			wantGetMatchesBySubPath: []string{"a/mem", "a/null", "angry"},
			wantMountPath:           "",
			wantMountSubPath:        "",
		},
		{
			input:                   "./mounts/level2",
			wantDirectoryList:       []string{"a", "angry"},
			wantGetMatchesBySubPath: []string{"a/mem", "a/null", "angry"},
			wantMountPath:           "",
			wantMountSubPath:        "",
		},
		{
			input:                   "mounts/level2/a",
			wantDirectoryList:       []string{"mem", "null"},
			wantGetMatchesBySubPath: []string{"mem", "null"},
			wantMountPath:           "",
			wantMountSubPath:        "",
		},
		{
			input:                   "mounts/level2/a/null",
			wantDirectoryList:       []string{},
			wantGetMatchesBySubPath: []string{""},
			wantMountPath:           "mounts/level2/a/null",
			wantMountSubPath:        pathutil.CwdPath,
		},
		{
			input:                   "mounts/level2/a/null/more",
			wantDirectoryList:       []string{},
			wantGetMatchesBySubPath: []string{},
			wantMountPath:           "mounts/level2/a/null",
			wantMountSubPath:        "more",
		},
		{
			input:                   "mounts/level2/a/null/.",
			wantDirectoryList:       []string{},
			wantGetMatchesBySubPath: []string{""},
			wantMountPath:           "mounts/level2/a/null",
			wantMountSubPath:        pathutil.CwdPath,
		},
		{
			input:                   "./mounts/level2/a/mem/./more/stuff",
			wantDirectoryList:       []string{},
			wantGetMatchesBySubPath: []string{},
			wantMountPath:           "mounts/level2/a/mem",
			wantMountSubPath:        "more/stuff",
		},
		{
			input:                   "./mounts/level2/a/null/.",
			wantDirectoryList:       []string{},
			wantGetMatchesBySubPath: []string{""},
			wantMountPath:           "mounts/level2/a/null",
			wantMountSubPath:        pathutil.CwdPath,
		},
		{
			input:                   "mounts/level3",
			wantDirectoryList:       []string{},
			wantGetMatchesBySubPath: []string{},
			wantMountPath:           "",
			wantMountSubPath:        "",
		},
		{
			input:                   "mount",
			wantDirectoryList:       []string{},
			wantGetMatchesBySubPath: []string{},
			wantMountPath:           "",
			wantMountSubPath:        "",
		},
		{
			input:                   "does-not-exist",
			wantDirectoryList:       []string{},
			wantGetMatchesBySubPath: []string{},
			wantMountPath:           "",
			wantMountSubPath:        "",
		},
	}

	for _, tc := range testCases {
		t.Run(fmt.Sprintf("getDirectoryList/%s", tc.input), func(t *testing.T) {
			got := mm.getDirectoryList(tc.input)
			if diff := cmp.Diff(got, tc.wantDirectoryList); diff != "" {
				t.Errorf("got: %q, want: %q, diff: %q", got, tc.wantDirectoryList, diff)
			}
		})
	}

	for _, tc := range testCases {
		t.Run(fmt.Sprintf("getMatchesBySubPath/%s", tc.input), func(t *testing.T) {
			matches := mm.getMatchesBySubPath(tc.input)
			got := ufsTesting.ToMapKeys(matches)
			if diff := cmp.Diff(got, tc.wantGetMatchesBySubPath); diff != "" {
				t.Errorf("got: %q, want: %q, diff: %q", got, tc.wantGetMatchesBySubPath, diff)
			}
		})
	}

	for _, tc := range testCases {
		t.Run(fmt.Sprintf("getClosestMount/%s", tc.input), func(t *testing.T) {
			gotMountPath, gotSubPath, gotFS, ok := mm.getClosestMount(tc.input)
			wantOk := tc.wantMountPath != ""
			if ok != wantOk {
				t.Errorf("getClosestMount(%q) ok got: %t, want: %t, fsys: %v", tc.input, ok, wantOk, gotFS)
			}
			if diff := cmp.Diff(gotMountPath, tc.wantMountPath); diff != "" {
				t.Errorf("got: %q, want: %q, diff: %q", gotSubPath, tc.wantMountSubPath, diff)
			}
			if diff := cmp.Diff(gotSubPath, tc.wantMountSubPath); diff != "" {
				t.Errorf("got: %q, want: %q, diff: %q", gotSubPath, tc.wantMountSubPath, diff)
			}
		})
	}
}

func TestNestFSFull(t *testing.T) {
	fsys, err := newNestFS(t.Context(), pathutil.CwdPath)
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	ufsTesting.AssertContains(t, fsys, "testing/testassets/files/index.html", "testing/testassets/files/index.html")
	ufsTesting.AssertContains(t, fsys, "testing/testassets/archives/nested-testassets.zip.d/site.js", "testing/testassets/files/site.js")
	ufsTesting.AssertContains(t, fsys, "testing/testassets/archives/nested-testassets.zip.d/single-testassets.zip.d/index.html", "testing/testassets/files/index.html")
	ufsTesting.AssertContains(t, fsys, "testing/testassets/archives/nested-testassets.zip.d/testassets.7z.d/assets/four/4.txt", "testing/testassets/files/assets/four/4.txt")
	ufsTesting.AssertDir(t, fsys, "testing/testassets/archives/nested-testassets.zip.d", []string{
		"assets",
		"index.html",
		"single-testassets.zip",
		"single-testassets.zip.d",
		"site.js",
		"testassets.7z",
		"testassets.7z.d",
		"weird #.txt",
		"weird #1.txt",
		"weird$.txt",
	})
	ufsTesting.AssertDir(t, fsys, "testing/testassets/archives/nested-testassets.zip.d/testassets.7z.d", []string{
		"assets",
		"index.html",
		"site.js",
		"weird #.txt",
		"weird #1.txt",
		"weird$.txt",
	})
	ufsTesting.AssertDir(t, fsys, "testing/testassets/archives", []string{
		"nested-testassets.zip",
		"nested-testassets.zip.d",
		"nodir-deep-testassets.zip",
		"nodir-deep-testassets.zip.d",
		"nodir-testassets.zip",
		"nodir-testassets.zip.d",
		"single-testassets.zip",
		"single-testassets.zip.d",
		"testassets.7z",
		"testassets.7z.d",
		"testassets.tar",
		"testassets.tar.bz2",
		"testassets.tar.bz2.d",
		"testassets.tar.d",
		"testassets.tar.gz",
		"testassets.tar.gz.d",
		"testassets.tar.lz4",
		"testassets.tar.lz4.d",
		"testassets.tar.xz",
		"testassets.tar.xz.d",
	})
	ufsTesting.AssertDir(t, fsys, "testing/testassets/archives/nodir-testassets.zip.d", []string{
		"1.txt",
		"2.txt",
		"onetwothree",
		"sixseven",
	})
	ufsTesting.AssertDir(t, fsys, "testing/testassets/archives/nodir-testassets.zip.d/onetwothree", []string{
		"1.txt",
		"2.txt",
		"3.txt",
	})
	ufsTesting.AssertDir(t, fsys, "testing/testassets/archives/nodir-testassets.zip.d/sixseven", []string{
		"6.txt",
		"7.txt",
	})
}

func TestNestedFS(t *testing.T) {
	fsys, err := New(t.Context(), "memory://?a=file:///&mounted/null=null://&mounted/angry=angry://")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.WantCloseError(t, fsys)()
	testCases := []struct {
		dir         string
		wantEntries []string
	}{
		{
			dir:         pathutil.CwdPath,
			wantEntries: []string{"a", "mounted"},
		},
		{
			dir:         "mounted",
			wantEntries: []string{"angry", "null"},
		},
		{
			dir:         "mounted/null",
			wantEntries: []string{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.dir, func(t *testing.T) {
			entries, err := fs.ReadDir(fsys, tc.dir)
			if err != nil {
				t.Fatal(err)
			}
			got := ufsTesting.DirEntryListToNames(entries)
			if diff := cmp.Diff(got, tc.wantEntries); diff != "" {
				t.Errorf("ReadDir(.), got: %v want: %v, diff: %s", got, tc.wantEntries, diff)
			}
		})
	}
}

func TestNestFSReadDir(t *testing.T) {
	fsys, err := newNestFS(t.Context(), "memory://")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	nfs := fsys.(*nestFS)
	if err := nfs.MkdirAll("subdir", fs.ModePerm); err != nil {
		t.Fatal(err)
	}
	f, err := fsys.Create("subdir/file.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	entries, err := nfs.ReadDir("subdir")
	if err != nil {
		t.Fatalf("ReadDir(subdir) = %v, want nil", err)
	}
	if len(entries) != 1 {
		t.Errorf("ReadDir(subdir) returned %d entries, want 1", len(entries))
	}
	if entries[0].Name() != "file.txt" {
		t.Errorf("ReadDir entry name = %q, want %q", entries[0].Name(), "file.txt")
	}
}

func TestNestFSReadDirOnFile(t *testing.T) {
	fsys, err := newNestFS(t.Context(), "memory://")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	nfs := fsys.(*nestFS)
	f, err := fsys.Create("regular.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	_, err = nfs.ReadDir("regular.txt")
	if err == nil {
		t.Error("ReadDir on a regular file should return an error")
	}
}

func TestGetPotentialArchives(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		input string
		want  []string
	}{
		{
			input: "",
			want:  []string{},
		},
		{
			input: pathutil.CwdPath,
			want:  []string{},
		},
		{
			input: "testing/testassets/files/index.html",
			want:  []string{},
		},
		{
			input: "testing/testassets/archives/nested-testassets.zip.d/site.js",
			want:  []string{"testing/testassets/archives/nested-testassets.zip.d"},
		},
		{
			input: "testing/testassets/archives/nested-testassets.zip.d/single-testassets.zip.d/index.html",
			want:  []string{"testing/testassets/archives/nested-testassets.zip.d", "testing/testassets/archives/nested-testassets.zip.d/single-testassets.zip.d"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.input, func(t *testing.T) {
			got := getPotentialArchives(tc.input)
			if diff := cmp.Diff(got, tc.want); diff != "" {
				t.Errorf("got: %q, want: %q, diff: %q", got, tc.want, diff)
			}
		})
	}
}

func TestNestFSStat(t *testing.T) {
	fsys, err := newNestFS(t.Context(), "memory://")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	nfs := fsys.(*nestFS)
	wf, err := fsys.Create("statme.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(wf, "hello"); err != nil {
		t.Fatalf("failed to write to statme.txt: %v", err)
	}
	if err := wf.Close(); err != nil {
		t.Fatalf("failed to close statme.txt: %v", err)
	}

	info, err := nfs.Stat("statme.txt")
	if err != nil {
		t.Fatalf("Stat() = %v, want nil", err)
	}
	if info.Name() != "statme.txt" {
		t.Errorf("Stat().Name() = %q, want %q", info.Name(), "statme.txt")
	}
	if info.IsDir() {
		t.Error("Stat().IsDir() = true, want false")
	}
	if info.Size() != 5 {
		t.Errorf("Stat().Size() = %d, want 5", info.Size())
	}
}

func TestNestReadDirFileRead(t *testing.T) {
	fsys, err := newNestFS(t.Context(), "memory://")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	nfs := fsys.(*nestFS)
	if err := nfs.MkdirAll("readdir-test", fs.ModePerm); err != nil {
		t.Fatal(err)
	}

	f, err := nfs.Open("readdir-test")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, f)()

	buf := make([]byte, 16)
	n, err := f.Read(buf)
	if err == nil {
		t.Errorf("Read() expected to return an error, got nil")
	}
	if n != 0 {
		t.Errorf("Read() on directory returned %d bytes, want 0", n)
	}
}

func TestNestFSCloseAngryFS(t *testing.T) {
	nfs := mustNestFS(t, "angry:")
	err := nfs.Close()
	if err == nil {
		t.Fatal("Close() of nestFS wrapping angryFS = nil, want error")
	}
}

func TestNestFSCloseMountError(t *testing.T) {
	// A nestFS whose mount itself fails to close should propagate the error.
	outer := makeNestFS(t.Context(), mustBaseFS(t, "null://"))
	angryMount := makeNestFS(t.Context(), mustBaseFS(t, "angry:"))
	if err := outer.addMount("angry", angryMount); err != nil {
		t.Fatal(err)
	}
	err := outer.Close()
	if err == nil {
		t.Fatal("Close() of nestFS with angry mount = nil, want error")
	}
}

func TestMountMapCloseError(t *testing.T) {
	mm := makeMountMap("test")
	angryNFS := makeNestFS(t.Context(), mustBaseFS(t, "angry:"))
	if err := mm.put("angry", angryNFS); err != nil {
		t.Fatal(err)
	}
	err := mm.Close()
	if err == nil {
		t.Fatal("mountMap.Close() with angry mount = nil, want error")
	}
}

func TestMountMapConcurrentAccess(t *testing.T) {
	mm := makeMountMap("test")
	mfs := mustBaseFS(t, "memory:///")
	nfs := makeNestFS(t.Context(), mfs)

	const workers = 20
	var wg sync.WaitGroup
	wg.Add(workers * 2)
	for i := range workers {
		go func() {
			defer wg.Done()
			name := fmt.Sprintf("mount%d", i)
			if err := mm.put(name, nfs); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			mm.getMount("mount0")
			mm.getDirectoryList("")
			mm.getMatchesBySubPath("")
			mm.getClosestMount("mount0")
		}()
	}
	wg.Wait()
}

func TestNestFSRemove(t *testing.T) {
	fsys, err := newNestFS(t.Context(), "memory://")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	f, err := fsys.Create("remove_me.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	t.Run("file_exists", func(t *testing.T) {
		if err := fsys.Remove("remove_me.txt"); err != nil {
			t.Fatalf("Remove() = %v, want nil", err)
		}
		if _, err := fsys.Stat("remove_me.txt"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("after Remove, Stat = %v, want ErrNotExist", err)
		}
	})

	t.Run("not_exist", func(t *testing.T) {
		if err := fsys.Remove("ghost.txt"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Remove(nonexistent) = %v, want ErrNotExist", err)
		}
	})
}

func TestNestFSRemoveAll(t *testing.T) {
	fsys, err := newNestFS(t.Context(), "memory://")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	nfs := fsys.(*nestFS)
	if err := nfs.MkdirAll("sub/dir", fs.ModePerm); err != nil {
		t.Fatal(err)
	}
	child, err := nfs.Create("sub/dir/leaf.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Close(); err != nil {
		t.Errorf("failed to close child.txt: %v", err)
	}
	keep, err := nfs.Create("keep.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := keep.Close(); err != nil {
		t.Errorf("failed to close keep.txt: %v", err)
	}

	t.Run("subtree", func(t *testing.T) {
		if err := fsys.RemoveAll("sub"); err != nil {
			t.Fatalf("RemoveAll('sub') = %v, want nil", err)
		}
		if _, err := fsys.Stat("sub"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("after RemoveAll('sub'), Stat = %v, want ErrNotExist", err)
		}
		if _, err := fsys.Stat("keep.txt"); err != nil {
			t.Errorf("RemoveAll('sub') unexpectedly removed keep.txt: %v", err)
		}
	})

	t.Run("not_exist_is_noop", func(t *testing.T) {
		if err := fsys.RemoveAll("ghost"); err != nil {
			t.Errorf("RemoveAll(nonexistent) = %v, want nil", err)
		}
	})
}

func TestNestFSGlobFallback(t *testing.T) {
	// archiveFS does not implement fs.GlobFS, triggering the globutil fallback in nestFS.
	afs := mustBaseFS(t, archiveURIPrefix+testAssetsArchivesDir+"/testassets.tar.gz")
	nfs := makeNestFS(t.Context(), afs)
	defer ufsTesting.ValidateClose(t, nfs)()

	matches, err := nfs.Glob("*.html")
	if err != nil {
		t.Fatalf("Glob() = %v, want nil", err)
	}
	if len(matches) == 0 {
		t.Error("Glob(*.html) = 0 matches, want at least one")
	}
}

func TestNestFSOperations(t *testing.T) {
	fsys, err := newNestFS(t.Context(), "memory://")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	nfs := fsys.(*nestFS)
	if err := nfs.MkdirAll("sub/dir", fs.ModePerm); err != nil {
		t.Fatal(err)
	}
	f, err := nfs.Create("sub/file.txt")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := io.WriteString(f, "hello"); err != nil {
		t.Fatal(err)
	} else if n != len("hello") {
		t.Fatalf("WriteString() = %d, want %d", n, len("hello"))
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	t.Run("Lstat", func(t *testing.T) {
		info, err := nfs.Lstat("sub/file.txt")
		if err != nil {
			t.Fatalf("Lstat() = %v, want nil", err)
		}
		if info.Name() != "file.txt" {
			t.Errorf("Lstat().Name() = %q, want %q", info.Name(), "file.txt")
		}
	})

	t.Run("ReadDir", func(t *testing.T) {
		entries, err := nfs.ReadDir("sub")
		if err != nil {
			t.Fatalf("ReadDir() = %v, want nil", err)
		}
		if len(entries) != 2 { // dir + file.txt
			t.Errorf("ReadDir() = %d entries, want 2", len(entries))
		}
	})
}

func TestNestFSValidPathClosed(t *testing.T) {
	fsys, err := newNestFS(t.Context(), "memory://")
	if err != nil {
		t.Fatal(err)
	}
	if err := fsys.Close(); err != nil {
		t.Fatal(err)
	}

	// ReadDir, Open, Create, and MkdirAll on a closed FS are covered by the
	// shared Close conformance test in drivers/testing.
	nfs := fsys.(*nestFS)
	if _, err := nfs.Stat("foo.txt"); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("Stat on closed nestFS = %v, want fs.ErrClosed", err)
	}
	if _, err := nfs.ReadFile("foo.txt"); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("types.ReadFile on closed nestFS = %v, want fs.ErrClosed", err)
	}
	if _, err := nfs.ReadLink("foo.txt"); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("ReadLink on closed nestFS = %v, want fs.ErrClosed", err)
	}
	if _, err := nfs.Lstat("foo.txt"); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("Lstat on closed nestFS = %v, want fs.ErrClosed", err)
	}
}

func TestNestFSStaleArchiveMountPruned(t *testing.T) {
	tmpDir := t.TempDir()
	zipPath := ufsTesting.ZipDir(t, testAssetsFilesDir)

	destZip := tmpDir + "/testassets.zip"
	data, err := osutil.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := osutil.WriteFile(destZip, data); err != nil {
		t.Fatal(err)
	}

	fsys, err := newNestFS(t.Context(), "file://"+tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	entries, err := fs.ReadDir(fsys, pathutil.CwdPath)
	if err != nil {
		t.Fatal(err)
	}
	got := ufsTesting.DirEntryListToNames(entries)
	if diff := cmp.Diff(got, []string{"testassets.zip", "testassets.zip.d"}); diff != "" {
		t.Fatalf("before remove: %s", diff)
	}

	// Read a file inside the archive to ensure the mount is live.
	if _, err := fs.ReadFile(fsys, "testassets.zip.d/index.html"); err != nil {
		t.Fatalf("read through archive mount: %v", err)
	}

	// Remove the archive file. On Windows this mount now holds the archive
	// file open for its entire lifetime (see newArchiveFSFromLocalFS), so the
	// OS refuses to delete a file that's actively mounted; the caller must
	// close the mount first. Unix allows unlinking a file with open handles,
	// so the rest of this test (stale-mount pruning) only applies there.
	if err := osutil.Remove(destZip); err != nil {
		if runtime.GOOS == "windows" {
			return
		}
		t.Fatal(err)
	}

	// The next directory listing should no longer show the .d entry.
	entries, err = fs.ReadDir(fsys, pathutil.CwdPath)
	if err != nil {
		t.Fatal(err)
	}
	got = ufsTesting.DirEntryListToNames(entries)
	if diff := cmp.Diff(got, []string{}); diff != "" {
		t.Errorf("after remove: still shows stale mount: %s", diff)
	}
}

// TestNestFSArchiveWithoutHostPath mounts an archive written into a base file
// system that has no host path for it: the archive driver is handed the
// nest's buffered handle for the zip and reads the archive through it.
func TestNestFSArchiveWithoutHostPath(t *testing.T) {
	t.Parallel()
	fsys, err := newNestFS(t.Context(), "memory://")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	zipPath := ufsTesting.ZipDir(t, testAssetsFilesDir)
	data, err := osutil.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	f, err := fsys.Create("testassets.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := fs.ReadDir(fsys, pathutil.CwdPath); err != nil {
		t.Fatal(err)
	}
	got, err := fs.ReadFile(fsys, "testassets.zip.d/index.html")
	if err != nil {
		t.Fatalf("ReadFile(testassets.zip.d/index.html) = %v, want nil", err)
	}
	want, err := osutil.ReadFile(testAssetsFilesDir + "/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("index.html through the mounted archive = %q, want %q", got, want)
	}
}

// TestNestFSMountParentDirectory covers a directory that exists only because
// a file system is mounted below it: the base has no "a", but "a/b" is a
// mount. ReadDir already listed "a"; Stat, Lstat and Open must agree.
func TestNestFSMountParentDirectory(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory:?a%2Fb=memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	info, err := fsys.Stat("a")
	if err != nil {
		t.Fatalf("Stat(a) = %v, want nil", err)
	}
	if !info.IsDir() || info.Name() != "a" {
		t.Errorf("Stat(a) = {name: %q, dir: %t}, want {name: \"a\", dir: true}", info.Name(), info.IsDir())
	}
	if info, err := fsys.Lstat("a"); err != nil || !info.IsDir() {
		t.Errorf("Lstat(a) = %v, %v, want a directory", info, err)
	}

	f, err := fsys.Open("a")
	if err != nil {
		t.Fatalf("Open(a) = %v, want nil", err)
	}
	defer ufsTesting.ValidateClose(t, f)()
	dir, ok := f.(fs.ReadDirFile)
	if !ok {
		t.Fatalf("Open(a) returned %T, want an fs.ReadDirFile", f)
	}
	entries, err := dir.ReadDir(-1)
	if err != nil {
		t.Fatalf("ReadDir() = %v, want nil", err)
	}
	if len(entries) != 1 || entries[0].Name() != "b" {
		t.Errorf("ReadDir() = %v, want [b]", entries)
	}
}

func TestNestFSMissingDirectory(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory:?a%2Fb=memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	for _, name := range []string{"missing", "a/missing", "a/b/missing"} {
		if _, err := fsys.ReadDir(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("ReadDir(%q) = %v, want %v", name, err, fs.ErrNotExist)
		}
		if _, err := fsys.Stat(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Stat(%q) = %v, want %v", name, err, fs.ErrNotExist)
		}
	}
}

func TestNestFSOpenFile(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	oFS, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatalf("New returned %T, want a types.OpenFileFS", fsys)
	}

	f, err := oFS.OpenFile("file.txt", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatalf("OpenFile(file.txt, create) = %v, want nil", err)
	}
	if _, err := f.WriteString("first"); err != nil {
		t.Fatalf("WriteString() = %v, want nil", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}

	f, err = oFS.OpenFile("file.txt", os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("OpenFile(file.txt, read) = %v, want nil", err)
	}
	data, readErr := io.ReadAll(f)
	if err := f.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}
	if readErr != nil {
		t.Fatalf("ReadAll() = %v, want nil", readErr)
	}
	if string(data) != "first" {
		t.Errorf("read file %q, want %q", data, "first")
	}

	if err := fsys.MkdirAll("dir", 0o755); err != nil {
		t.Fatalf("MkdirAll(dir) = %v, want nil", err)
	}
	for _, tc := range []struct {
		name string
		flag int
		want error
	}{
		{"file.txt", os.O_WRONLY | os.O_CREATE | os.O_EXCL, fs.ErrExist},
		{"missing.txt", os.O_RDONLY, fs.ErrNotExist},
		{"dir", os.O_WRONLY | os.O_TRUNC, fs.ErrInvalid},
		{"/file.txt", os.O_RDONLY, fs.ErrInvalid},
	} {
		if _, err := oFS.OpenFile(tc.name, tc.flag, 0o644); !errors.Is(err, tc.want) {
			t.Errorf("OpenFile(%q, %d) = %v, want %v", tc.name, tc.flag, err, tc.want)
		}
	}
}

// TestNestFSOpenFileInPlace edits a file where it stands, which is what a
// non-truncating write needs from the file system below the nest.
func TestNestFSOpenFileInPlace(t *testing.T) {
	t.Parallel()
	fsys := mustNestFS(t, t.TempDir())
	defer ufsTesting.ValidateClose(t, fsys)()

	f, err := fsys.Create("file.txt")
	if err != nil {
		t.Fatalf("Create(file.txt) = %v, want nil", err)
	}
	if _, err := f.WriteString("abcdefg"); err != nil {
		t.Fatalf("WriteString() = %v, want nil", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}

	oFS, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatalf("mustNestFS returned %T, want a types.OpenFileFS", fsys)
	}
	file, err := oFS.OpenFile("file.txt", os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("OpenFile(file.txt, write) = %v, want nil", err)
	}
	if _, err := file.WriteString("xyz"); err != nil {
		t.Fatalf("WriteString() = %v, want nil", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}

	data, err := fsys.ReadFile("file.txt")
	if err != nil {
		t.Fatalf("ReadFile(file.txt) = %v, want nil", err)
	}
	if string(data) != "xyzdefg" {
		t.Errorf("read file %q, want %q", data, "xyzdefg")
	}
	info, err := fsys.Stat("file.txt")
	if err != nil {
		t.Fatalf("Stat(file.txt) = %v, want nil", err)
	}
	if info.Size() != 7 {
		t.Errorf("Stat(file.txt) size = %d, want 7: a non-truncating write keeps the content behind it", info.Size())
	}
}

func TestNestFSOpenFileMount(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory:?a%2Fb=memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	oFS, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatalf("New returned %T, want a types.OpenFileFS", fsys)
	}

	f, err := oFS.OpenFile("a/b/file.txt", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatalf("OpenFile(a/b/file.txt, create) = %v, want nil", err)
	}
	if _, err := f.WriteString("mounted"); err != nil {
		t.Fatalf("WriteString() = %v, want nil", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}

	data, err := fsys.ReadFile("a/b/file.txt")
	if err != nil {
		t.Fatalf("ReadFile(a/b/file.txt) = %v, want nil", err)
	}
	if string(data) != "mounted" {
		t.Errorf("read file %q, want %q", data, "mounted")
	}

	_, err = oFS.OpenFile("a/b/missing.txt", os.O_RDONLY, 0)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("OpenFile(a/b/missing.txt) = %v, want %v", err, fs.ErrNotExist)
	}
	pathErr, ok := err.(*fs.PathError)
	if !ok {
		t.Fatalf("OpenFile(a/b/missing.txt) = %v, want an *fs.PathError", err)
	}
	if pathErr.Path != "a/b/missing.txt" {
		t.Errorf("OpenFile(a/b/missing.txt) error path = %q, want %q", pathErr.Path, "a/b/missing.txt")
	}
}

func TestNestFSOpenFileMountParentDirectory(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory:?a%2Fb=memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	oFS, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatalf("New returned %T, want a types.OpenFileFS", fsys)
	}

	f, err := oFS.OpenFile("a/b/held.txt", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatalf("OpenFile(a/b/held.txt, create) = %v, want nil", err)
	}
	if _, err := f.WriteString("held"); err != nil {
		t.Fatalf("WriteString() = %v, want nil", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}

	// A read-only open of the directory that holds the mount lists the mount.
	dir, err := oFS.OpenFile("a", os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("OpenFile(a) = %v, want nil", err)
	}
	defer ufsTesting.ValidateClose(t, dir)()
	readDir, ok := dir.(fs.ReadDirFile)
	if !ok {
		t.Fatalf("OpenFile(a) returned %T, want an fs.ReadDirFile", dir)
	}
	entries, err := readDir.ReadDir(-1)
	if err != nil {
		t.Fatalf("ReadDir() = %v, want nil", err)
	}
	if len(entries) != 1 || entries[0].Name() != "b" {
		t.Errorf("ReadDir() = %v, want [b]", entries)
	}
	if _, err := dir.Write([]byte("over the mount")); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("Write() on a handle opened read-only = %v, want %v", err, fs.ErrPermission)
	}

	// A writable open is refused: no flags may put a file where the mount hangs.
	for _, flag := range []int{
		os.O_WRONLY,
		os.O_RDWR,
		os.O_WRONLY | os.O_CREATE,
		os.O_WRONLY | os.O_CREATE | os.O_TRUNC,
	} {
		if _, err := oFS.OpenFile("a", flag, 0o644); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("OpenFile(a, %d) = %v, want %v", flag, err, fs.ErrInvalid)
		}
	}
	if _, err := oFS.OpenFile("a", os.O_RDONLY|os.O_CREATE|os.O_EXCL, 0o644); !errors.Is(err, fs.ErrExist) {
		t.Errorf("OpenFile(a, create|exclusive) = %v, want %v", err, fs.ErrExist)
	}

	// The tree still hangs from a: the directory is a directory, it still lists
	// the mount, and the content below it is still there.
	info, err := fsys.Stat("a")
	if err != nil {
		t.Fatalf("Stat(a) = %v, want nil", err)
	}
	if !info.IsDir() {
		t.Errorf("Stat(a) mode = %v, want a directory", info.Mode())
	}
	entries, err = fsys.ReadDir("a")
	if err != nil {
		t.Fatalf("ReadDir(a) = %v, want nil", err)
	}
	if len(entries) != 1 || entries[0].Name() != "b" {
		t.Errorf("ReadDir(a) = %v, want [b]", entries)
	}
	data, err := fsys.ReadFile("a/b/held.txt")
	if err != nil {
		t.Fatalf("ReadFile(a/b/held.txt) = %v, want nil", err)
	}
	if string(data) != "held" {
		t.Errorf("read file %q, want %q", data, "held")
	}
}

// TestNestFSOpenFileMountParentBase checks that a refused writable open leaves
// the file system below the nest alone: a regular file where the mount parent
// is would hide the mount from Stat and ReadDir.
func TestNestFSOpenFileMountParentBase(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fsys := makeNestFS(t.Context(), mustBaseFS(t, "file://"+dir))
	defer ufsTesting.ValidateClose(t, fsys)()

	if err := fsys.addMount("sub/inner", makeNestFS(t.Context(), mustBaseFS(t, "memory:"))); err != nil {
		t.Fatalf("addMount(sub/inner) = %v, want nil", err)
	}

	for _, flag := range []int{
		os.O_WRONLY,
		os.O_WRONLY | os.O_CREATE,
		os.O_RDWR | os.O_TRUNC,
	} {
		if _, err := fsys.OpenFile("sub", flag, 0o644); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("OpenFile(sub, %d) = %v, want %v", flag, err, fs.ErrInvalid)
		}
	}

	if _, err := os.Stat(filepath.Join(dir, "sub")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the base file system has %v at sub, want no entry there", err)
	}
}

// TestNestFSOpenFileMountRoot opens a mounted file system at its own root, the
// one directory that only exists because of the mount. A root is not a file, so
// every flag is refused there and Open is what lists it.
func TestNestFSOpenFileMountRoot(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory:?a%2Fb=memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	oFS, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatalf("New returned %T, want a types.OpenFileFS", fsys)
	}

	f, err := oFS.OpenFile("a/b/held.txt", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatalf("OpenFile(a/b/held.txt, create) = %v, want nil", err)
	}
	if _, err := f.WriteString("held"); err != nil {
		t.Fatalf("WriteString() = %v, want nil", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}

	for _, flag := range []int{
		os.O_RDONLY,
		os.O_WRONLY,
		os.O_RDWR,
		os.O_WRONLY | os.O_CREATE,
		os.O_RDONLY | os.O_CREATE | os.O_EXCL,
	} {
		if _, err := oFS.OpenFile("a/b", flag, 0o644); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("OpenFile(a/b, %d) = %v, want %v", flag, err, fs.ErrInvalid)
		}
	}

	// The refused opens left the mount alone: it is still a directory, it still
	// lists its content.
	root, err := fsys.Open("a/b")
	if err != nil {
		t.Fatalf("Open(a/b) = %v, want nil", err)
	}
	defer ufsTesting.ValidateClose(t, root)()
	info, err := root.Stat()
	if err != nil {
		t.Fatalf("Stat() = %v, want nil", err)
	}
	if !info.IsDir() {
		t.Errorf("Stat() mode = %v, want a directory", info.Mode())
	}
	if got := handleNames(t, root); !slices.Equal(got, []string{"held.txt"}) {
		t.Errorf("Open(a/b) listed %v, want [held.txt]", got)
	}
}

// TestNestFSOpenFileRoot opens the root of the nest itself, which is a
// directory whichever file system the nest wraps, so no flag opens it and Open
// is what lists it.
func TestNestFSOpenFileRoot(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"memory:", "file://" + t.TempDir()} {
		fsys := mustNestFS(t, name)
		defer ufsTesting.ValidateClose(t, fsys)()
		oFS, ok := fsys.(types.OpenFileFS)
		if !ok {
			t.Fatalf("New(%s) returned %T, want a types.OpenFileFS", name, fsys)
		}

		f, err := fsys.Create("file.txt")
		if err != nil {
			t.Fatalf("Create(file.txt) = %v, want nil", err)
		}
		if _, err := f.WriteString("at the root"); err != nil {
			t.Fatalf("WriteString() = %v, want nil", err)
		}
		if err := f.Close(); err != nil {
			t.Fatalf("Close() = %v, want nil", err)
		}

		for _, flag := range []int{
			os.O_RDONLY,
			os.O_WRONLY,
			os.O_WRONLY | os.O_CREATE,
			os.O_RDONLY | os.O_CREATE | os.O_EXCL,
		} {
			if _, err := oFS.OpenFile(".", flag, 0o644); !errors.Is(err, fs.ErrInvalid) {
				t.Errorf("OpenFile(., %d) over %s = %v, want %v", flag, name, err, fs.ErrInvalid)
			}
		}

		root, err := fsys.Open(".")
		if err != nil {
			t.Fatalf("Open(.) over %s = %v, want nil", name, err)
		}
		defer ufsTesting.ValidateClose(t, root)()
		if got := handleNames(t, root); !slices.Equal(got, []string{"file.txt"}) {
			t.Errorf("Open(.) over %s listed %v, want [file.txt]", name, got)
		}
	}
}

// TestNestFSOpenFileDirectoryHandle lists a directory through a handle as
// [nestFS.ReadDir] and [nestFS.Open] do, so that a mount below it is visible
// either way.
func TestNestFSOpenFileDirectoryHandle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := osutil.MkdirAll(filepath.Join(dir, "sub")); err != nil {
		t.Fatal(err)
	}
	if err := osutil.WriteFile(filepath.Join(dir, "sub", "on.txt"), []byte("on the base")); err != nil {
		t.Fatal(err)
	}

	fsys := makeNestFS(t.Context(), mustBaseFS(t, "file://"+dir))
	defer ufsTesting.ValidateClose(t, fsys)()
	if err := fsys.addMount("sub/inner", makeNestFS(t.Context(), mustBaseFS(t, "memory:"))); err != nil {
		t.Fatalf("addMount(sub/inner) = %v, want nil", err)
	}

	want := []string{"inner", "on.txt"}
	handle, err := fsys.OpenFile("sub", os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("OpenFile(sub) = %v, want nil", err)
	}
	defer ufsTesting.ValidateClose(t, handle)()
	if got := handleNames(t, handle); !slices.Equal(got, want) {
		t.Errorf("OpenFile(sub) handle listed %v, want %v", got, want)
	}

	opened, err := fsys.Open("sub")
	if err != nil {
		t.Fatalf("Open(sub) = %v, want nil", err)
	}
	defer ufsTesting.ValidateClose(t, opened)()
	if got := handleNames(t, opened); !slices.Equal(got, want) {
		t.Errorf("Open(sub) handle listed %v, want %v", got, want)
	}

	entries, err := fsys.ReadDir("sub")
	if err != nil {
		t.Fatalf("ReadDir(sub) = %v, want nil", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, want) {
		t.Errorf("ReadDir(sub) = %v, want %v", names, want)
	}
}

// TestNestFSOpenFileSubmountRoot opens the root of a mount that sits inside
// another mount, the one directory here whose own base has nothing at it, so
// only the mount map of the mounted file system reports it as a directory.
func TestNestFSOpenFileSubmountRoot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := osutil.MkdirAll(filepath.Join(dir, "dir")); err != nil {
		t.Fatal(err)
	}
	if err := osutil.WriteFile(filepath.Join(dir, "plain.txt"), []byte("in the base")); err != nil {
		t.Fatal(err)
	}
	if err := osutil.WriteFile(filepath.Join(dir, "dir", "inside.txt"), []byte("in the base directory")); err != nil {
		t.Fatal(err)
	}

	top := makeNestFS(t.Context(), mustBaseFS(t, "file://"+dir))
	defer ufsTesting.ValidateClose(t, top)()

	inner := makeNestFS(t.Context(), mustBaseFS(t, "memory://inner"))
	if err := writeText(t, inner, "file.txt", "in the mount"); err != nil {
		t.Fatal(err)
	}
	if err := writeText(t, inner, "subdir/inside.txt", "in the mount directory"); err != nil {
		t.Fatal(err)
	}

	deep := makeNestFS(t.Context(), mustBaseFS(t, "memory://deep"))
	if err := writeText(t, deep, "bottom.txt", "in the submount"); err != nil {
		t.Fatal(err)
	}

	// The submount hangs from the mount, so a/sub names the root of a mounted
	// file system one level below the name the caller uses.
	if err := inner.addMount("sub", deep); err != nil {
		t.Fatalf("addMount(sub) = %v, want nil", err)
	}
	if err := top.addMount("a", inner); err != nil {
		t.Fatalf("addMount(a) = %v, want nil", err)
	}

	// No write flag may put a file where the submount hangs, and an exclusive
	// create reports that the directory is already there.
	for _, flag := range []int{
		os.O_WRONLY,
		os.O_RDWR,
		os.O_WRONLY | os.O_CREATE,
		os.O_RDWR | os.O_CREATE | os.O_TRUNC,
	} {
		if _, err := top.OpenFile("a/sub", flag, 0o644); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("OpenFile(a/sub, %d) = %v, want %v", flag, err, fs.ErrInvalid)
		}
	}
	if _, err := top.OpenFile("a/sub", os.O_RDONLY|os.O_CREATE|os.O_EXCL, 0o644); !errors.Is(err, fs.ErrExist) {
		t.Errorf("OpenFile(a/sub, create|exclusive) = %v, want %v", err, fs.ErrExist)
	}

	// A read-only open is the directory it names: it lists the mounted file
	// system and refuses to be written through.
	handle, err := top.OpenFile("a/sub", os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("OpenFile(a/sub) = %v, want nil", err)
	}
	defer ufsTesting.ValidateClose(t, handle)()
	if got := handleNames(t, handle); !slices.Equal(got, []string{"bottom.txt"}) {
		t.Errorf("OpenFile(a/sub) handle listed %v, want [bottom.txt]", got)
	}
	if _, err := handle.Write([]byte("over the submount")); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("Write() on a handle opened read-only = %v, want %v", err, fs.ErrPermission)
	}

	// The refused opens left the submount where it was: the mounted file system
	// still holds its content, and neither base took an entry at the name the
	// submount hangs from.
	data, err := deep.ReadFile("bottom.txt")
	if err != nil {
		t.Fatalf("ReadFile(bottom.txt) in the submount = %v, want nil", err)
	}
	if string(data) != "in the submount" {
		t.Errorf("the submount holds %q, want %q", data, "in the submount")
	}
	if _, err := fs.Stat(inner.fsys, "sub"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the mounted file system has %v at sub, want no entry there", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a", "sub")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the base file system has %v at a/sub, want no entry there", err)
	}
}

// TestNestFSOpenFileInMountedTree opens the files and directories below a
// mount and below the base holding it, so that both sides of a mount settle the
// same flags the same way.
func TestNestFSOpenFileInMountedTree(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := osutil.MkdirAll(filepath.Join(dir, "dir")); err != nil {
		t.Fatal(err)
	}
	if err := osutil.WriteFile(filepath.Join(dir, "plain.txt"), []byte("in the base")); err != nil {
		t.Fatal(err)
	}
	if err := osutil.WriteFile(filepath.Join(dir, "dir", "inside.txt"), []byte("in the base directory")); err != nil {
		t.Fatal(err)
	}

	top := makeNestFS(t.Context(), mustBaseFS(t, "file://"+dir))
	defer ufsTesting.ValidateClose(t, top)()

	inner := makeNestFS(t.Context(), mustBaseFS(t, "memory://inner"))
	if err := writeText(t, inner, "file.txt", "in the mount"); err != nil {
		t.Fatal(err)
	}
	if err := writeText(t, inner, "subdir/inside.txt", "in the mount directory"); err != nil {
		t.Fatal(err)
	}
	deep := makeNestFS(t.Context(), mustBaseFS(t, "memory://deep"))
	if err := writeText(t, deep, "bottom.txt", "in the submount"); err != nil {
		t.Fatal(err)
	}
	if err := inner.addMount("sub", deep); err != nil {
		t.Fatalf("addMount(sub) = %v, want nil", err)
	}
	if err := top.addMount("a", inner); err != nil {
		t.Fatalf("addMount(a) = %v, want nil", err)
	}

	// A file below the mount takes a truncating write the way it does on its
	// own file system, and the new content reads back through the mount.
	f, err := top.OpenFile("a/file.txt", os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatalf("OpenFile(a/file.txt, truncate) = %v, want nil", err)
	}
	if _, err := f.WriteString("rewritten below the mount"); err != nil {
		t.Fatalf("WriteString() = %v, want nil", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}
	data, err := top.ReadFile("a/file.txt")
	if err != nil {
		t.Fatalf("ReadFile(a/file.txt) = %v, want nil", err)
	}
	if string(data) != "rewritten below the mount" {
		t.Errorf("a/file.txt holds %q, want %q", data, "rewritten below the mount")
	}

	// A directory settles a write flag against the directory itself, whether it
	// came from the mounted file system or from the base holding the mount. The
	// sentinel it refuses with belongs to the file system that owns the name, so
	// only the refusal and the name it reports are checked here.
	for _, name := range []string{"a/subdir", "dir"} {
		for _, flag := range []int{
			os.O_WRONLY,
			os.O_RDWR,
			os.O_WRONLY | os.O_CREATE,
			os.O_RDWR | os.O_CREATE | os.O_TRUNC,
		} {
			got, err := top.OpenFile(name, flag, 0o644)
			if err == nil {
				if closeErr := got.Close(); closeErr != nil {
					t.Errorf("Close() of the %s handle = %v, want nil", name, closeErr)
				}
				t.Errorf("OpenFile(%s, %d) = %v, want a refusal naming the directory", name, flag, got)
				continue
			}
			var pathErr *fs.PathError
			if !errors.As(err, &pathErr) {
				t.Errorf("OpenFile(%s, %d) = %v, want an *fs.PathError", name, flag, err)
			} else if pathErr.Path != name {
				t.Errorf("OpenFile(%s, %d) named %q, want %q", name, flag, pathErr.Path, name)
			}
		}
		if _, err := top.OpenFile(name, os.O_RDONLY|os.O_CREATE|os.O_EXCL, 0o644); !errors.Is(err, fs.ErrExist) {
			t.Errorf("OpenFile(%s, create|exclusive) = %v, want %v", name, err, fs.ErrExist)
		}

		handle, err := top.OpenFile(name, os.O_RDONLY, 0)
		if err != nil {
			t.Fatalf("OpenFile(%s) = %v, want nil", name, err)
		}
		if got := handleNames(t, handle); !slices.Equal(got, []string{"inside.txt"}) {
			t.Errorf("OpenFile(%s) handle listed %v, want [inside.txt]", name, got)
		}
		if err := handle.Close(); err != nil {
			t.Fatalf("Close() of the %s handle = %v, want nil", name, err)
		}
	}

	// A file below a directory of the mounted file system is still a file when
	// opened through OpenFile.
	f, err = top.OpenFile("a/subdir/inside.txt", os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("OpenFile(a/subdir/inside.txt) = %v, want nil", err)
	}
	data, err = io.ReadAll(f)
	if closeErr := f.Close(); closeErr != nil {
		t.Errorf("Close() of the a/subdir/inside.txt handle = %v, want nil", closeErr)
	}
	if err != nil {
		t.Fatalf("Read() of the a/subdir/inside.txt handle = %v, want nil", err)
	}
	if string(data) != "in the mount directory" {
		t.Errorf("a/subdir/inside.txt read through OpenFile = %q, want %q", data, "in the mount directory")
	}

	// A name below the root of a submount is not reachable through the mount
	// chain yet: OpenFile reports it as [nestFS.Open] and [nestFS.Stat] do,
	// which is how every other method of this file system answers there.
	for _, name := range []string{"a/sub/bottom.txt"} {
		if _, err := top.OpenFile(name, os.O_RDONLY, 0); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("OpenFile(%s) = %v, want %v", name, err, fs.ErrNotExist)
		}
		if _, err := top.Stat(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Stat(%s) = %v, want %v", name, err, fs.ErrNotExist)
		}
		if _, err := top.Open(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Open(%s) = %v, want %v", name, err, fs.ErrNotExist)
		}
	}
}

// writeText puts content into name of a nest the test is putting together.
func writeText(tb testing.TB, fsys *nestFS, name, content string) error {
	tb.Helper()
	f, err := fsys.Create(name)
	if err != nil {
		return fmt.Errorf("create %q, %w", name, err)
	}
	if _, err := f.WriteString(content); err != nil {
		return errors.Join(f.Close(), fmt.Errorf("write %q, %w", name, err))
	}
	return f.Close()
}

// handleNames lists a handle that can list a directory.
func handleNames(tb testing.TB, file fs.File) []string {
	tb.Helper()
	readDir, ok := file.(fs.ReadDirFile)
	if !ok {
		tb.Fatalf("handle %T is not an fs.ReadDirFile", file)
	}
	entries, err := readDir.ReadDir(-1)
	if err != nil {
		tb.Fatalf("ReadDir() = %v, want nil", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestNestFSOpenFileAppend(t *testing.T) {
	t.Parallel()
	fsys := mustNestFS(t, t.TempDir())
	defer ufsTesting.ValidateClose(t, fsys)()

	f, err := fsys.Create("file.txt")
	if err != nil {
		t.Fatalf("Create(file.txt) = %v, want nil", err)
	}
	if _, err := f.WriteString("first"); err != nil {
		t.Fatalf("WriteString() = %v, want nil", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}

	oFS, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatalf("mustNestFS returned %T, want a types.OpenFileFS", fsys)
	}
	f, err = oFS.OpenFile("file.txt", os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatalf("OpenFile(file.txt, append) = %v, want nil", err)
	}
	if _, err := f.WriteString(" second"); err != nil {
		t.Fatalf("WriteString() = %v, want nil", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}

	data, err := fsys.ReadFile("file.txt")
	if err != nil {
		t.Fatalf("ReadFile(file.txt) = %v, want nil", err)
	}
	if string(data) != "first second" {
		t.Errorf("read file %q, want %q", data, "first second")
	}
}

// TestIsMountedArchiveDir exercises all early-exit conditions of the method.
func TestIsMountedArchiveDir(t *testing.T) {
	dir := t.TempDir()

	// Create data.zip (virtual .d should be detected).
	zf, err := osutil.Create(filepath.Join(dir, "data.zip"))
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zf.Close(); err != nil {
		t.Fatal(err)
	}
	// Create conf.d as a real directory (base name "conf" is not an archive).
	if err := osutil.MkdirAll(filepath.Join(dir, "conf.d")); err != nil {
		t.Fatal(err)
	}

	lfs := mustBaseFS(t, dir)
	nfs := makeNestFS(t.Context(), lfs)
	t.Cleanup(func() {
		if err := nfs.Close(); err != nil {
			t.Errorf("nfs.Close() = %v", err)
		}
	})

	cases := []struct {
		name string
		want bool
	}{
		{"readme.txt", false},  // does not end with .d
		{"conf.d", false},      // ends with .d but "conf" is not a mountable archive name
		{"ghost.zip.d", false}, // archive name but ghost.zip does not exist (ErrNotExist)
		{"data.zip.d", true},   // archive exists and is not confirmed absent
	}
	for _, tc := range cases {
		if got := nfs.IsMountedArchiveDir(tc.name); got != tc.want {
			t.Errorf("IsMountedArchiveDir(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestNestFSReadDirArchiveInArchiveIsStable verifies that listing an archive
// that holds another archive returns the same entries every time. ReadDir
// adds the inner archive's directory to the listing, and used to add it to
// the slice that the archive keeps as its index, which lost an entry from
// every later listing.
func TestNestFSReadDirArchiveInArchiveIsStable(t *testing.T) {
	t.Parallel()
	var inner bytes.Buffer
	zw := zip.NewWriter(&inner)
	ufsTesting.Must(t, zw.Close())

	var outer bytes.Buffer
	zw = zip.NewWriter(&outer)
	for _, entry := range []struct {
		name string
		data []byte
	}{
		{name: "b.zip", data: inner.Bytes()},
		{name: "c.txt", data: []byte("c")},
		{name: "d.txt", data: []byte("d")},
	} {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	ufsTesting.Must(t, zw.Close())

	fsys, err := New(t.Context(), "memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	zf, err := fsys.Create("outer.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := zf.Write(outer.Bytes()); err != nil {
		t.Fatal(err)
	}
	ufsTesting.Must(t, zf.Close())

	want := []string{"b.zip", "b.zip.d", "c.txt", "d.txt"}
	for i := range 3 {
		entries, err := fsys.ReadDir("outer.zip.d")
		if err != nil {
			t.Fatalf("ReadDir() call %d = %v, want nil", i+1, err)
		}
		if diff := cmp.Diff(want, ufsTesting.DirEntryListToNames(entries)); diff != "" {
			t.Errorf("ReadDir() call %d mismatch (-want +got):\n%s", i+1, diff)
		}
	}
}

// noHostPathFS is a file system that implements [types.ExternalPathGetFS] but
// has no host path for any of its files.
type noHostPathFS struct {
	types.WriteFS
}

func (noHostPathFS) ExternalPath(name string) (string, error) {
	return "", &fs.PathError{Op: string(types.OpExternalPath), Path: name, Err: errors.ErrUnsupported}
}

// TestNestFSMountArchiveWithoutHostPath checks that an archive is still
// mounted when the base file system implements [types.ExternalPathGetFS] but
// has no host path for it, as a tempMountFS over an archive does: the archives
// inside it must be opened through a file.
func TestNestFSMountArchiveWithoutHostPath(t *testing.T) {
	base := noHostPathFS{mustBaseFS(t, archiveURIPrefix+testAssetsArchivesDir+"/nested-testassets.zip")}
	nfs := makeNestFS(t.Context(), base)
	defer ufsTesting.ValidateClose(t, nfs)()

	got, err := fs.ReadFile(nfs, "single-testassets.zip.d/index.html")
	if err != nil {
		t.Fatalf("types.ReadFile() = %v, want nil", err)
	}
	if len(got) == 0 {
		t.Error("types.ReadFile() returned no content")
	}
}

func TestReadDirFile(t *testing.T) {
	t.Parallel()
	fsys := mustBaseFS(t, "memory:///")
	ufsTesting.Must(t, fsys.MkdirAll("a/b/c", fs.ModePerm))
	ufsTesting.Must(t, fsys.MkdirAll("d/e/f", fs.ModePerm))
	ufsTesting.Must(t, fsys.MkdirAll("g/h/i", fs.ModePerm))

	dirFile := makeReadDirFile(fsys, pathutil.CwdPath)

	bytesRead, err := dirFile.Read(nil)
	if bytesRead != 0 || err == nil {
		t.Errorf("Read() should fail got (%d, %s)", bytesRead, err)
	} else {
		var pathErr *fs.PathError
		if !errors.As(err, &pathErr) {
			t.Errorf("Read() error type = %T, want *fs.PathError; err = %v", err, err)
		} else if pathErr.Err.Error() != "is a directory" {
			t.Errorf("Read() error = %q, want: %q", pathErr.Err, "is a directory")
		}
	}

	entries, err := dirFile.ReadDir(-1)
	if err != nil {
		t.Fatalf("ReadDir(-1) returned error, %s", err)
	}
	wantNames := []string{"a", "d", "g"}
	gotNames := ufsTesting.DirEntryListToNames(entries)
	if diff := cmp.Diff(wantNames, gotNames); diff != "" {
		t.Errorf("got %s, want %s diff(-want,+got):\n %v", gotNames, wantNames, diff)
	}

	stat, err := dirFile.Stat()
	if err != nil {
		t.Fatalf("Stat() returned error, %s", err)
	}
	if stat.Name() != pathutil.CwdPath {
		t.Errorf("Stat().Name() got %s, want '.'", stat.Name())
	}
	if !stat.IsDir() {
		t.Errorf("Stat().Mode() is not a directory, got: %s", stat.Mode())
	}

	if err := dirFile.Close(); err != nil {
		t.Errorf("Close() returned error, %s", err)
	}
}
