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

package core

import (
	"errors"
	"io/fs"
	"sync"
	"testing"
	"time"

	"github.com/cloudfra/ufs/drivers/types"
)

// The contract of WriteFile is checked for every driver by the WriteFileFS
// suite in drivers/testing. These are the parts of memFS's WriteFile that the
// contract leaves to the driver: that the write is one step, the modes, the
// change events, and Close.

func newWriteFileMemFS(t *testing.T) *memFS {
	t.Helper()
	fsys := MakeMemFS("memory://writefile").(*memFS)
	t.Cleanup(func() {
		if err := fsys.Close(); err != nil {
			t.Errorf("Close = %v", err)
		}
	})
	return fsys
}

// TestMemFSWriteFileIsOneStep rewrites one file from several goroutines while
// others read it, with versions of different lengths. Every read must return
// one whole version: never the empty file a truncate-then-write would show,
// and never a mix of two.
func TestMemFSWriteFileIsOneStep(t *testing.T) {
	t.Parallel()
	fsys := newWriteFileMemFS(t)
	versions := []string{"short", "a somewhat longer version", "the longest version of them all, by a margin"}
	if err := fsys.WriteFile("f.txt", []byte(versions[0]), 0o644); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for i := range versions {
		wg.Go(func() {
			for range 500 {
				if err := fsys.WriteFile("f.txt", []byte(versions[i]), 0o644); err != nil {
					t.Errorf("WriteFile = %v", err)
					return
				}
			}
		})
	}
	for range 3 {
		wg.Go(func() {
			for range 1000 {
				got, err := fsys.ReadFile("f.txt")
				if err != nil {
					t.Errorf("ReadFile while rewritten = %v", err)
					return
				}
				ok := false
				for _, v := range versions {
					ok = ok || string(got) == v
				}
				if !ok {
					t.Errorf("ReadFile while rewritten = %q, want one whole version", got)
					return
				}
			}
		})
	}
	wg.Wait()
}

// TestMemFSWriteFileModes checks that a new file takes the mode it is given,
// and that rewriting an existing one keeps its mode.
func TestMemFSWriteFileModes(t *testing.T) {
	t.Parallel()
	fsys := newWriteFileMemFS(t)
	if err := fsys.WriteFile("f.txt", []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := fsys.WriteFile("f.txt", []byte("two"), 0o777); err != nil {
		t.Fatal(err)
	}
	info, err := fsys.Stat("f.txt")
	if err != nil || info.Mode().Perm() != 0o600 || info.Size() != 3 {
		t.Errorf("Stat(f.txt) = mode %v size %d, %v, want mode 0600 kept and size 3", info.Mode().Perm(), info.Size(), err)
	}
}

// TestMemFSWriteFileNotifies checks the change events a watcher sees: a create
// and a write for a new file, and only a write for a rewrite.
func TestMemFSWriteFileNotifies(t *testing.T) {
	t.Parallel()
	fsys := newWriteFileMemFS(t)
	type event struct {
		op   types.NotifyOp
		name string
	}
	events := make(chan event, 16)
	closer, err := fsys.Watch(t.Context(), ".", func(op types.NotifyOp, name string) {
		events <- event{op, name}
	})
	if err != nil {
		t.Fatalf("Watch = %v", err)
	}
	t.Cleanup(func() {
		if err := closer.Close(); err != nil {
			t.Errorf("closing the watch = %v", err)
		}
	})

	if err := fsys.WriteFile("f.txt", []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := fsys.WriteFile("f.txt", []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := []event{{types.NotifyCreate, "f.txt"}, {types.NotifyWrite, "f.txt"}, {types.NotifyWrite, "f.txt"}}
	for i, w := range want {
		select {
		case got := <-events:
			if got != w {
				t.Errorf("event %d = %v, want %v", i, got, w)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("saw %d events, want %d", i, len(want))
		}
	}
}

// TestMemFSWriteFileParentErrors checks the two ways a parent can be wrong:
// missing, which the contract asks to wrap fs.ErrNotExist, and a file, which
// memFS reports as Create does under a file, wrapping fs.ErrExist.
func TestMemFSWriteFileParentErrors(t *testing.T) {
	t.Parallel()
	fsys := newWriteFileMemFS(t)
	if err := fsys.WriteFile("file.txt", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := fsys.WriteFile("a/b/c.txt", nil, 0o644); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("WriteFile(a/b/c.txt) = %v, want fs.ErrNotExist", err)
	}
	if _, err := fsys.Stat("a"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Stat(a) = %v, want no parents created", err)
	}
	for _, name := range []string{"file.txt/c.txt", "file.txt/b/c.txt"} {
		if err := fsys.WriteFile(name, nil, 0o644); !errors.Is(err, fs.ErrExist) {
			t.Errorf("WriteFile(%q) under a file = %v, want fs.ErrExist", name, err)
		}
	}
}

// TestMemFSWriteFileAfterClose checks that a closed file system refuses the
// write with fs.ErrClosed.
func TestMemFSWriteFileAfterClose(t *testing.T) {
	t.Parallel()
	fsys := MakeMemFS("memory://writefile-closed").(*memFS)
	if err := fsys.Close(); err != nil {
		t.Fatal(err)
	}
	if err := fsys.WriteFile("f.txt", []byte("x"), 0o644); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("WriteFile after Close = %v, want fs.ErrClosed", err)
	}
}
