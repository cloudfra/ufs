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

package faultfs

import (
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cloudfra/ufs"
	_ "github.com/cloudfra/ufs/drivers/core"
	ufsdecoratorsTesting "github.com/cloudfra/ufs/drivers/decorators/testing"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

const (
	nullFSPrefix = "null://test"
)

// newInner returns the file system that the tests decorate.
func newInner(t *testing.T) types.WriteFS {
	t.Helper()
	fsys, err := ufs.New(t.Context(), nullFSPrefix)
	if err != nil {
		t.Fatalf("New(%q) = %v, want nil", nullFSPrefix, err)
	}
	return fsys
}

func TestNewCryptoRand(t *testing.T) {
	// 1. Initialize the random generator
	r, err := newCryptoRand()
	// 2. Assert no errors occurred during system entropy reading
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	// 3. Assert the returned generator is not nil
	if r == nil {
		t.Fatal("expected a valid *rand.Rand instance, got nil")
	}

	// 4. Verify the generator is functional by pulling a few values
	val1 := r.Uint64()
	val2 := r.Uint64()

	// While technically possible for them to be equal, the odds are 1 in 2^64.
	// If they are equal, it might indicate the generator is broken or seeding failed silently.
	if val1 == val2 {
		t.Errorf("expected different random values, but got the same value twice: %d", val1)
	}
}

func TestNewCryptoRand_MultipleInstances(t *testing.T) {
	// Ensure that creating multiple instances yields different seeds/sequences
	r1, err1 := newCryptoRand()
	r2, err2 := newCryptoRand()

	if err1 != nil || err2 != nil {
		t.Fatalf("failed to initialize generators: %v, %v", err1, err2)
	}

	if r1.Uint64() == r2.Uint64() {
		t.Error("expected two separately created generators to produce different sequences")
	}
}

func TestFaultInjectorDelegatesWhenNoFaults(t *testing.T) {
	t.Parallel()

	inner := newInner(t)
	fsys, err := newFaultFS(inner, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	if _, err := fsys.Open("."); err != nil {
		t.Errorf("Open(.) = %v, want nil", err)
	}
	if _, err := fsys.Stat("."); err != nil {
		t.Errorf("Stat(.) = %v, want nil", err)
	}
	if _, err := fsys.ReadDir("."); err != nil {
		t.Errorf("ReadDir(.) = %v, want nil", err)
	}
	if _, err := fsys.ReadFile("a.txt"); err != nil {
		t.Errorf("ReadFile(a.txt) = %v, want nil", err)
	}
	if _, err := fsys.Create("a.txt"); err != nil {
		t.Errorf("Create(a.txt) = %v, want nil", err)
	}
	if err := fsys.MkdirAll("subdir", fs.ModePerm); err != nil {
		t.Errorf("MkdirAll(subdir) = %v, want nil", err)
	}
	if err := fsys.Remove("a.txt"); err != nil {
		t.Errorf("Remove(a.txt) = %v, want nil", err)
	}
	if err := fsys.RemoveAll("subdir"); err != nil {
		t.Errorf("RemoveAll(subdir) = %v, want nil", err)
	}
	if err := ops.Rename(fsys, "a.txt", "b.txt"); err != nil {
		t.Errorf("Rename(a.txt, b.txt) = %v, want nil", err)
	}
}

// TestFaultInjectorRenameMoves checks that Rename reaches the wrapped file
// system when no fault is injected.
func TestFaultInjectorRenameMoves(t *testing.T) {
	t.Parallel()

	inner, err := ufs.New(t.Context(), "memory://")
	if err != nil {
		t.Fatal(err)
	}
	fsys, err := newFaultFS(inner, Options{Latency: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	f, err := fsys.Create("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("a"); err != nil {
		t.Fatal(err)
	}
	ufsTesting.Must(t, f.Close())

	if err := ops.Rename(fsys, "a.txt", "b.txt"); err != nil {
		t.Fatalf("Rename(a.txt, b.txt) = %v, want nil", err)
	}
	if data, err := fsys.ReadFile("b.txt"); err != nil || string(data) != "a" {
		t.Errorf("ReadFile(b.txt) = %q, %v, want %q, nil", data, err, "a")
	}
	if _, err := fsys.Stat("a.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Stat(a.txt) = %v, want %v", err, fs.ErrNotExist)
	}
}

// TestFaultInjectorOpenFileWritesAndReads checks that OpenFile is a real open
// through the decorator: the write it makes lands in the wrapped file system and
// can be opened for reading again, when no fault is configured.
func TestFaultInjectorOpenFileWritesAndReads(t *testing.T) {
	t.Parallel()

	inner, err := ufs.New(t.Context(), "memory://")
	if err != nil {
		t.Fatal(err)
	}
	fsys, err := newFaultFS(inner, Options{Latency: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	openFS, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatalf("%T does not satisfy types.OpenFileFS, want the faulted file system to", fsys)
	}

	f, err := openFS.OpenFile("a.txt", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatalf("OpenFile(a.txt, os.O_WRONLY|os.O_CREATE|os.O_TRUNC) = %v, want nil", err)
	}
	if _, err := f.WriteString("a"); err != nil {
		t.Fatal(err)
	}
	ufsTesting.Must(t, f.Close())

	rf, err := openFS.OpenFile("a.txt", os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("OpenFile(a.txt, os.O_RDONLY) = %v, want nil", err)
	}
	data, err := io.ReadAll(rf)
	if err != nil {
		t.Errorf("ReadAll() on the opened file = %v, want nil", err)
	}
	if err := rf.Close(); err != nil {
		t.Errorf("Close() = %v, want nil", err)
	}
	if string(data) != "a" {
		t.Errorf("ReadAll() on the opened file = %q, want %q", data, "a")
	}
	if innerData, err := inner.ReadFile("a.txt"); err != nil || string(innerData) != "a" {
		t.Errorf("ReadFile(a.txt) on the wrapped file system = %q, %v, want %q, nil", innerData, err, "a")
	}
}

func TestFaultInjectorAlwaysErrors(t *testing.T) {
	t.Parallel()

	inner := newInner(t)
	fsys, err := newFaultFS(inner, Options{
		ErrorRate: 1.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	openFS, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatalf("%T does not satisfy types.OpenFileFS, want the faulted file system to", fsys)
	}
	chtimesFS, ok := fsys.(types.ChtimesFS)
	if !ok {
		t.Fatalf("%T does not satisfy types.ChtimesFS, want the faulted file system to", fsys)
	}

	tests := []struct {
		name string
		op   func() error
	}{
		{"Open", func() error { _, err := fsys.Open("."); return err }},
		{"OpenFile", func() error { _, err := openFS.OpenFile("a.txt", os.O_WRONLY|os.O_CREATE, 0o600); return err }},
		{"Stat", func() error { _, err := fsys.Stat("."); return err }},
		{"Lstat", func() error { _, err := fsys.Lstat("."); return err }},
		{"ReadDir", func() error { _, err := fsys.ReadDir("."); return err }},
		{"ReadFile", func() error { _, err := fsys.ReadFile("a.txt"); return err }},
		{"ReadLink", func() error { _, err := fsys.ReadLink("a.txt"); return err }},
		{"Create", func() error { _, err := fsys.Create("a.txt"); return err }},
		{"MkdirAll", func() error { return fsys.MkdirAll("subdir", fs.ModePerm) }},
		{"Remove", func() error { return fsys.Remove("a.txt") }},
		{"RemoveAll", func() error { return fsys.RemoveAll("subdir") }},
		{"Rename", func() error { return ops.Rename(fsys, "a.txt", "b.txt") }},
		{"Chtimes", func() error { return chtimesFS.Chtimes("a.txt", time.Time{}, time.Now()) }},
		{"Chmod", func() error { return fsys.(types.ChmodFS).Chmod("a.txt", 0o600) }},
		{"Chown", func() error { return fsys.(types.ChownFS).Chown("a.txt", 0, 0) }},
		{"Lchown", func() error { return fsys.(types.LchownFS).Lchown("a.txt", 0, 0) }},
		{"Symlink", func() error { return fsys.(types.SymlinkFS).Symlink("a.txt", "l") }},
		{"Link", func() error { return fsys.(types.LinkFS).Link("a.txt", "h") }},
		{"Mkdir", func() error { return fsys.(types.MkdirFS).Mkdir("d", 0o755) }},
		{"CopyFile", func() error { return fsys.(types.CopyFileFS).CopyFile("a.txt", "c.txt") }},
		{"WriteFile", func() error { return fsys.(types.WriteFileFS).WriteFile("w.txt", nil, 0o644) }},
		{"Watch", func() error {
			closer, err := fsys.(types.Watcher).Watch(t.Context(), ".", func(types.NotifyOp, string) {})
			if err == nil {
				return closer.Close()
			}
			return err
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := tc.op(); err == nil {
				t.Errorf("%s returned nil error, want fault injected error", tc.name)
			}
		})
	}
}

// TestFaultFSOptionalPassThrough checks, with no faults configured, that the
// optional methods reach the wrapped file system, and that the decorator
// watches only when that file system does.
func TestFaultFSOptionalPassThrough(t *testing.T) {
	t.Parallel()
	inner := ufsdecoratorsTesting.InnerFS(t)
	fsys, err := newFaultFS(inner, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	if err := fsys.(types.MkdirFS).Mkdir("d", 0o755); err != nil {
		t.Fatalf("Mkdir(d) = %v", err)
	}
	if err := fsys.(types.WriteFileFS).WriteFile("d/w.txt", []byte("written"), 0o644); err != nil {
		t.Fatalf("WriteFile(d/w.txt) = %v", err)
	}
	if err := fsys.(types.CopyFileFS).CopyFile("d/w.txt", "d/c.txt"); err != nil {
		t.Fatalf("CopyFile = %v", err)
	}
	if got, err := inner.ReadFile("d/c.txt"); err != nil || string(got) != "written" {
		t.Errorf("d/c.txt on the wrapped file system = %q, %v, want %q", got, err, "written")
	}
	// The wrapped memFS has no Chmod, so the polyfill's answer comes through.
	if err := fsys.(types.ChmodFS).Chmod("d/w.txt", 0o600); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Chmod over memFS = %v, want errors.ErrUnsupported", err)
	}

	if _, ok := fsys.(types.Watcher); !ok {
		t.Errorf("%T over a watching file system does not watch", fsys)
	}
	plain, err := newFaultFS(notWatching{inner}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := plain.(types.Watcher); ok {
		t.Errorf("%T over a file system that does not watch claims to watch", plain)
	}
}

// notWatching hides Watch.
type notWatching struct{ types.WriteFS }

func TestFaultInjectorReturnsRealisticErrors(t *testing.T) {
	t.Parallel()

	inner := newInner(t)
	fsys, err := newFaultFS(inner, Options{
		ErrorRate: 1.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	seen := map[syscall.Errno]bool{}
	for range 200 {
		_, err := fsys.Stat(".")
		if err == nil {
			t.Fatal("Stat(.) returned nil, want error")
		}
		for _, want := range faultErrors {
			if errors.Is(err, want) {
				seen[want.(syscall.Errno)] = true
			}
		}
	}

	if len(seen) < 2 {
		t.Errorf("expected multiple distinct error types, got %d: %v", len(seen), seen)
	}
}

func TestFaultInjectorErrorRate(t *testing.T) {
	t.Parallel()

	inner := newInner(t)
	fsys, err := newFaultFS(inner, Options{
		ErrorRate: 0.5,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	var errors, successes int
	for range 1000 {
		_, err := fsys.Stat(".")
		if err != nil {
			errors++
		} else {
			successes++
		}
	}

	if errors == 0 {
		t.Error("expected some errors with 50% error rate, got 0")
	}
	if successes == 0 {
		t.Error("expected some successes with 50% error rate, got 0")
	}
}

func TestFaultInjectorErrorRateClamping(t *testing.T) {
	t.Parallel()

	t.Run("above_one", func(t *testing.T) {
		t.Parallel()
		fsys, err := newFaultFS(newInner(t), Options{
			ErrorRate: 5.0,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer ufsTesting.ValidateClose(t, fsys)()
		for range 10 {
			if _, err := fsys.Stat("."); err == nil {
				t.Fatal("Stat(.) returned nil, want error with clamped rate 1.0")
			}
		}
	})

	t.Run("negative", func(t *testing.T) {
		t.Parallel()
		fsys, err := newFaultFS(newInner(t), Options{
			ErrorRate: -1.0,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer ufsTesting.ValidateClose(t, fsys)()
		for range 10 {
			if _, err := fsys.Stat("."); err != nil {
				t.Fatalf("Stat(.) = %v, want nil with clamped rate 0.0", err)
			}
		}
	})
}

func TestFaultInjectorLatency(t *testing.T) {
	t.Parallel()

	inner := newInner(t)
	latency := 50 * time.Millisecond
	fsys, err := newFaultFS(inner, Options{
		Latency: latency,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	start := time.Now()
	if _, err := fsys.Stat("."); err != nil {
		t.Fatalf("Stat(.) = %v, want nil", err)
	}
	elapsed := time.Since(start)

	if elapsed < latency {
		t.Errorf("operation took %v, want at least %v", elapsed, latency)
	}
}

// TestFaultInjectorLatencyJitter runs on a fake clock: the time an operation
// takes is then exactly the injected delay, so the bound can be checked
// without the scheduler adding to it.
func TestFaultInjectorLatencyJitter(t *testing.T) {
	const jitter = 100 * time.Millisecond
	synctest.Test(t, func(t *testing.T) {
		inner := newInner(t)
		fsys, err := newFaultFS(inner, Options{
			LatencyJitter: jitter,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer ufsTesting.ValidateClose(t, fsys)()

		delayed := false
		for range 100 {
			start := time.Now()
			if _, err := fsys.Stat("."); err != nil {
				t.Fatalf("Stat(.) = %v, want nil", err)
			}
			elapsed := time.Since(start)
			if elapsed >= jitter {
				t.Errorf("operation took %v, jitter should be less than %v", elapsed, jitter)
			}
			delayed = delayed || elapsed > 0
		}
		if !delayed {
			t.Error("no operation was delayed, want jitter to delay some")
		}
	})
}

func TestFaultInjectorCloseAlwaysDelegates(t *testing.T) {
	t.Parallel()

	inner := newInner(t)
	fsys, err := newFaultFS(inner, Options{
		ErrorRate: 1.0,
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := fsys.Close(); err != nil {
		t.Errorf("Close() = %v, want nil (should not inject faults)", err)
	}
}

// TestFaultInjectorReleaseReachesInner checks that releasing the faulted view
// lets go of what the wrapped file system acquired for itself, that no fault is
// injected into the release, and that the wrapped file system's own failure is
// what the caller is told.
func TestFaultInjectorReleaseReachesInner(t *testing.T) {
	t.Parallel()

	inner := &releaseInner{WriteFS: newInner(t)}
	fsys, err := newFaultFS(inner, Options{
		ErrorRate: 1.0,
	})
	if err != nil {
		t.Fatal(err)
	}
	injector, ok := fsys.(types.ReleaseFS)
	if !ok {
		t.Fatalf("%T does not satisfy types.ReleaseFS, want the faulted view to", fsys)
	}

	if err := injector.Release(); err != nil {
		t.Errorf("Release() = %v, want nil (should not inject faults)", err)
	}
	if inner.calls != 1 {
		t.Errorf("Release() reached the wrapped file system %d times, want 1", inner.calls)
	}

	wantErr := errors.New("cannot reach the store")
	inner.releaseErr = wantErr
	if err := injector.Release(); !errors.Is(err, wantErr) {
		t.Errorf("Release() = %v, want %v from the wrapped file system", err, wantErr)
	}
	if inner.calls != 2 {
		t.Errorf("Release() reached the wrapped file system %d times, want 2", inner.calls)
	}
}

// releaseInner is a file system with something of its own to let go of, for the
// tests that check a release is passed down rather than answered on the way.
type releaseInner struct {
	types.WriteFS
	calls      int
	releaseErr error
}

var _ types.ReleaseFS = (*releaseInner)(nil)

func (fsys *releaseInner) Release() error {
	fsys.calls++
	return fsys.releaseErr
}

func TestFaultInjectorInvalidPaths(t *testing.T) {
	t.Parallel()

	inner := newInner(t)
	fsys, err := newFaultFS(inner, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	openFS, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatalf("%T does not satisfy types.OpenFileFS, want the faulted file system to", fsys)
	}
	chtimesFS, ok := fsys.(types.ChtimesFS)
	if !ok {
		t.Fatalf("%T does not satisfy types.ChtimesFS, want the faulted file system to", fsys)
	}

	for _, badPath := range []string{"/absolute", "../parent", "bad/../path"} {
		t.Run(badPath, func(t *testing.T) {
			t.Parallel()
			if _, err := fsys.Open(badPath); err == nil {
				t.Errorf("Open(%q) returned nil error, want error", badPath)
			}
			if _, err := openFS.OpenFile(badPath, os.O_RDONLY, 0); err == nil {
				t.Errorf("OpenFile(%q, os.O_RDONLY) returned nil error, want error", badPath)
			}
			if _, err := fsys.Stat(badPath); err == nil {
				t.Errorf("Stat(%q) returned nil error, want error", badPath)
			}
			if _, err := fsys.Lstat(badPath); err == nil {
				t.Errorf("Lstat(%q) returned nil error, want error", badPath)
			}
			if _, err := fsys.ReadDir(badPath); err == nil {
				t.Errorf("ReadDir(%q) returned nil error, want error", badPath)
			}
			if _, err := fsys.ReadFile(badPath); err == nil {
				t.Errorf("ReadFile(%q) returned nil error, want error", badPath)
			}
			if _, err := fsys.ReadLink(badPath); err == nil {
				t.Errorf("ReadLink(%q) returned nil error, want error", badPath)
			}
			if _, err := fsys.Create(badPath); err == nil {
				t.Errorf("Create(%q) returned nil error, want error", badPath)
			}
			if err := fsys.MkdirAll(badPath, fs.ModePerm); err == nil {
				t.Errorf("MkdirAll(%q) returned nil error, want error", badPath)
			}
			if err := fsys.Remove(badPath); err == nil {
				t.Errorf("Remove(%q) returned nil error, want error", badPath)
			}
			if err := fsys.RemoveAll(badPath); err == nil {
				t.Errorf("RemoveAll(%q) returned nil error, want error", badPath)
			}
			if err := ops.Rename(fsys, badPath, "a.txt"); err == nil {
				t.Errorf("Rename(%q, a.txt) returned nil error, want error", badPath)
			}
			if err := ops.Rename(fsys, "a.txt", badPath); err == nil {
				t.Errorf("Rename(a.txt, %q) returned nil error, want error", badPath)
			}
			if err := chtimesFS.Chtimes(badPath, time.Time{}, time.Now()); err == nil {
				t.Errorf("Chtimes(%q) returned nil error, want error", badPath)
			}
		})
	}
}

func TestFaultInjectorString(t *testing.T) {
	t.Parallel()

	inner := newInner(t)
	fsys, err := newFaultFS(inner, Options{})
	if err != nil {
		t.Fatal(err)
	}

	got := fsys.String()
	if want := `{"faultFS":` + inner.String() + `}`; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestFaultInjectorZeroValueConfig(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	inner := newInner(t)
	cfg := Options{}
	if !cfg.isZero() {
		t.Error("zero-value Options.isZero() = false, want true")
	}

	nonZero := Options{ErrorRate: 0.1}
	if nonZero.isZero() {
		t.Error("non-zero Options.isZero() = true, want false")
	}

	fsys, err := wrap(ctx, inner, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if isFaultFS(fsys) {
		t.Error("wrap with zero-value Options should not wrap in faultFS")
	}

	fsys, err = wrap(ctx, inner, nonZero)
	if err != nil {
		t.Fatal(err)
	}
	if !isFaultFS(fsys) {
		t.Error("wrap with non-zero Options should wrap in faultFS")
	}
}

// isFaultFS reports whether fsys is the decorator, watching or not.
func isFaultFS(fsys types.WriteFS) bool {
	switch fsys.(type) {
	case *faultFS, *watchFaultFS:
		return true
	}
	return false
}

func TestOptionsDecode(t *testing.T) {
	t.Parallel()
	// The shape produced by parsing the "fault" section of a YAML mount spec.
	raw := map[string]any{
		"latency":       "100ms",
		"latencyJitter": "50ms",
		"errorRate":     0.25,
		"log":           true,
	}
	got, err := ufs.DecodeOptions[Options](raw)
	if err != nil {
		t.Fatalf("DecodeOptions() = %v, want nil", err)
	}
	want := Options{
		Latency:       100 * time.Millisecond,
		LatencyJitter: 50 * time.Millisecond,
		ErrorRate:     0.25,
		Log:           true,
	}
	if got != want {
		t.Errorf("DecodeOptions() = %+v, want %+v", got, want)
	}

	if _, err := ufs.DecodeOptions[Options](map[string]any{"latency": "soon"}); err == nil {
		t.Error("DecodeOptions() with an invalid latency = nil error, want error")
	}
}

// uriFS overrides the URI reported by the file system it embeds.
type uriFS struct {
	types.WriteFS
	u   *url.URL
	err error
}

func (fsys *uriFS) URI() (*url.URL, error) {
	return fsys.u, fsys.err
}

func TestFaultInjectorURI(t *testing.T) {
	t.Parallel()
	opts := Options{Latency: 100 * time.Millisecond, ErrorRate: 0.25}

	t.Run("records the decorator", func(t *testing.T) {
		t.Parallel()
		inner := &uriFS{WriteFS: newInner(t), u: &url.URL{Scheme: "memory", Host: "test"}}
		fsys, err := newFaultFS(inner, opts)
		if err != nil {
			t.Fatal(err)
		}
		u, err := fsys.URI()
		if err != nil {
			t.Fatalf("URI() = %v, want nil", err)
		}
		if got, want := u.Query().Get("ufs.options"), "[{fault: {latency: 100ms, errorRate: 0.25}}]"; got != want {
			t.Errorf("URI() options = %q, want %q", got, want)
		}
	})

	t.Run("inner has no URI", func(t *testing.T) {
		t.Parallel()
		fsys, err := newFaultFS(&uriFS{WriteFS: newInner(t)}, opts)
		if err != nil {
			t.Fatal(err)
		}
		if u, err := fsys.URI(); u != nil || err != nil {
			t.Errorf("URI() = %v, %v, want nil, nil", u, err)
		}
	})

	t.Run("inner URI fails", func(t *testing.T) {
		t.Parallel()
		wantErr := errors.New("no uri")
		fsys, err := newFaultFS(&uriFS{WriteFS: newInner(t), err: wantErr}, opts)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fsys.URI(); !errors.Is(err, wantErr) {
			t.Errorf("URI() = %v, want %v", err, wantErr)
		}
	})
}

// archiveDirFS reports every name as an archive directory.
type archiveDirFS struct {
	types.WriteFS
}

func (archiveDirFS) IsMountedArchiveDir(string) bool { return true }

// TestFaultInjectorForwardsIsMountedArchiveDir verifies that the decorator
// answers for the file system it wraps, and reports false when that file
// system has no archive directories.
func TestFaultInjectorForwardsIsMountedArchiveDir(t *testing.T) {
	inner, err := ufs.New(t.Context(), "null://test")
	if err != nil {
		t.Fatalf("New() = %v, want nil", err)
	}
	for _, tc := range []struct {
		name  string
		inner types.WriteFS
		want  bool
	}{
		{name: "forwards", inner: archiveDirFS{inner}, want: true},
		{name: "no_archive_dirs", inner: struct{ types.WriteFS }{inner}, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fsys, err := newFaultFS(tc.inner, Options{})
			if err != nil {
				t.Fatalf("newFaultFS() = %v, want nil", err)
			}
			got := fsys.(types.MountedArchiveDirFS).IsMountedArchiveDir("data.zip.d")
			if got != tc.want {
				t.Errorf("IsMountedArchiveDir() = %t, want %t", got, tc.want)
			}
		})
	}
}
