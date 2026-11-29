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

package readonlyfs

import (
	"errors"
	"io/fs"
	"os"
	"testing"
	"time"

	ufsdecoratorsTesting "github.com/cloudfra/ufs/drivers/decorators/testing"
	"github.com/cloudfra/ufs/drivers/types"
)

// TestOptionalWritesRefused checks that every optional method that writes is
// refused with fs.ErrPermission in the error shape its interface asks for,
// and that an invalid name is reported as invalid first.
func TestOptionalWritesRefused(t *testing.T) {
	t.Parallel()
	fsys := New(ufsdecoratorsTesting.InnerFS(t))
	for name, err := range map[string]error{
		"Chmod":     fsys.(types.ChmodFS).Chmod("a", 0o600),
		"Chown":     fsys.(types.ChownFS).Chown("a", 0, 0),
		"Lchown":    fsys.(types.LchownFS).Lchown("a", 0, 0),
		"Symlink":   fsys.(types.SymlinkFS).Symlink("t", "a"),
		"Mkdir":     fsys.(types.MkdirFS).Mkdir("a", 0o755),
		"CopyFile":  fsys.(types.CopyFileFS).CopyFile("a", "b"),
		"WriteFile": fsys.(types.WriteFileFS).WriteFile("a", nil, 0o644),
	} {
		var pathErr *fs.PathError
		if !errors.Is(err, fs.ErrPermission) || !errors.As(err, &pathErr) {
			t.Errorf("%s = %v, want a *fs.PathError wrapping fs.ErrPermission", name, err)
		}
	}
	var linkErr *os.LinkError
	if err := fsys.(types.LinkFS).Link("a", "b"); !errors.Is(err, fs.ErrPermission) || !errors.As(err, &linkErr) {
		t.Errorf("Link = %v, want an *os.LinkError wrapping fs.ErrPermission", err)
	}
	if err := fsys.(types.ChmodFS).Chmod("../a", 0o600); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("Chmod(../a) = %v, want fs.ErrInvalid", err)
	}
}

// TestWatchThroughTheView checks that the view watches only when the wrapped
// file system does, and that a change made underneath is reported through it.
func TestWatchThroughTheView(t *testing.T) {
	t.Parallel()
	inner := ufsdecoratorsTesting.InnerFS(t)
	if _, ok := inner.(types.Watcher); !ok {
		t.Fatalf("%T does not watch, so it cannot show the view passing Watch through", inner)
	}
	view := New(inner)
	watcher, ok := view.(types.Watcher)
	if !ok {
		t.Fatalf("the view of a watching file system is %T, which does not watch", view)
	}
	seen := make(chan string, 8)
	closer, err := watcher.Watch(t.Context(), ".", func(_ types.NotifyOp, name string) { seen <- name })
	if err != nil {
		t.Fatalf("Watch = %v", err)
	}
	t.Cleanup(func() {
		if err := closer.Close(); err != nil {
			t.Errorf("closing the watch = %v", err)
		}
	})
	f, err := inner.Create("changed.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case name := <-seen:
		if name != "changed.txt" {
			t.Errorf("the view reported %q, want changed.txt", name)
		}
	case <-time.After(5 * time.Second):
		t.Error("a change made underneath was not reported through the view")
	}

	if _, ok := New(notWatching{inner}).(types.Watcher); ok {
		t.Error("the view of a file system that does not watch claims to watch")
	}
}

// notWatching hides Watch.
type notWatching struct{ types.ReadFS }
