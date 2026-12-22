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

package ops_test

import (
	"errors"
	"io"
	"io/fs"
	"testing"

	"github.com/cloudfra/ufs/drivers/decorators/readonlyfs"
	ufsdriversTesting "github.com/cloudfra/ufs/drivers/testing"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

func TestCopy(t *testing.T) {
	src, err := newMemFS("memory://src")
	if err != nil {
		t.Fatal(err)
	}
	dst, err := newMemFS("memory://dst")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := src.Close(); err != nil {
			t.Errorf("failed to close src FS: %v", err)
		}
		if err := dst.Close(); err != nil {
			t.Errorf("failed to close dst FS: %v", err)
		}
	}()

	f, err := src.Create("hello.txt")
	if err != nil {
		t.Errorf("failed to create file in srcFS: %v", err)
	}
	if n, err := f.WriteString("hello world"); err != nil {
		t.Fatalf("WriteString() = %v", err)
	} else if n != len("hello world") {
		t.Fatalf("WriteString() = %d, want %d", n, len("hello world"))
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}

	if err := ops.Copy(src, "hello.txt", dst, "copy.txt"); err != nil {
		t.Fatalf("Copy() = %v, want nil", err)
	}

	rf, err := dst.Open("copy.txt")
	if err != nil {
		t.Fatalf("Open(copy.txt) = %v, want nil", err)
	}
	defer func() {
		if err := rf.Close(); err != nil {
			t.Errorf("failed to close rf: %v", err)
		}
	}()
	data, err := io.ReadAll(rf)
	if err != nil {
		t.Fatalf("ReadAll() = %v, want nil", err)
	}
	if string(data) != "hello world" {
		t.Errorf("copy content = %q, want %q", data, "hello world")
	}
}

func TestCopyOpenError(t *testing.T) {
	src, err := newAngryFS("angry://")
	if err != nil {
		t.Fatal(err)
	}
	dst, err := newMemFS("memory://dst")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := dst.Close(); err != nil {
			t.Errorf("failed to close dst FS: %v", err)
		}
	}()

	if err := ops.Copy(src, "file.txt", dst, "file.txt"); err == nil {
		t.Error("Copy with angry src succeeded, want error")
	}
}

// closeErrorFS is a types.WriteFS whose files accept every write and then fail to
// Close, like a backend that only persists buffered data on Close.
type closeErrorFS struct {
	types.WriteFS
	err error
}

func (fsys *closeErrorFS) Create(name string) (types.File, error) {
	f, err := fsys.WriteFS.Create(name)
	if err != nil {
		return nil, err
	}
	return &closeErrorFile{File: f, err: fsys.err}, nil
}

type closeErrorFile struct {
	types.File
	err error
}

func (f *closeErrorFile) Close() error {
	return ufserrors.Join(f.File.Close(), f.err)
}

func TestCopyDestinationCloseError(t *testing.T) {
	src, err := newMemFS("memory://src")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, src)()
	f, err := src.Create("file.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("data"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	mem, err := newMemFS("memory://dst")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, mem)()
	wantErr := errors.New("flush failed")
	dst := &closeErrorFS{WriteFS: mem, err: wantErr}

	if err := ops.Copy(src, "file.txt", dst, "file.txt"); !errors.Is(err, wantErr) {
		t.Errorf("Copy() = %v, want %v", err, wantErr)
	}
}

func TestCopyCreateError(t *testing.T) {
	src, err := newMemFS("memory://src")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := src.Close(); err != nil {
			t.Errorf("failed to close src FS: %v", err)
		}
	}()
	f, err := src.Create("file.txt")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := f.WriteString("data"); err != nil {
		t.Fatal(err)
	} else if n != len("data") {
		t.Fatalf("WriteString() = %d, want %d", n, len("data"))
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	dst, err := newAngryFS("angry://")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := dst.Close(); err == nil {
			t.Error("want angryFS to fail Close(), got nil error")
		}
	}()
	if err := ops.Copy(src, "file.txt", dst, "file.txt"); err == nil {
		t.Error("Copy with angry dst succeeded, want error")
	}
}

// wrapperFS stands in for the decorator shape that crashed ops.Copy: a struct
// holding a func field is not comparable, so == on two fs.FS interface values
// that hold it panics rather than reporting false. It is passed by value, since
// a pointer to it would be comparable.
type wrapperFS struct {
	types.WriteFS
	hook func()
}

func TestCopyNonComparableFileSystem(t *testing.T) {
	mem, err := newMemFS("memory://same")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, mem)()

	f, err := mem.Create("file.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("hello world"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	src := wrapperFS{WriteFS: mem, hook: func() {}}
	dst := wrapperFS{WriteFS: mem, hook: func() {}}
	if err := ops.Copy(src, "file.txt", dst, "copy.txt"); err != nil {
		t.Fatalf("Copy() = %v, want nil", err)
	}

	rf, err := mem.Open("copy.txt")
	if err != nil {
		t.Fatalf("Open(copy.txt) = %v, want nil", err)
	}
	defer ufsTesting.ValidateClose(t, rf)()
	data, err := io.ReadAll(rf)
	if err != nil {
		t.Fatalf("ReadAll() = %v, want nil", err)
	}
	if string(data) != "hello world" {
		t.Errorf("copy content = %q, want %q", data, "hello world")
	}
}

// TestCopyToAWrapperOfTheSource checks that a wrapper around the destination is
// asked even though the source could copy to the data below it directly.
func TestCopyToAWrapperOfTheSource(t *testing.T) {
	fsys := newTestLocalFS(t)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	ufsdriversTesting.WriteFile(t, fsys, "f", "content")

	if err := ops.Copy(fsys, "f", readonlyfs.New(fsys), "copy"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("Copy() to a read-only file system = %v, want ErrPermission", err)
	}
	if _, err := fsys.Stat("copy"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Stat(copy) = %v, want ErrNotExist", err)
	}
	if err := ops.Copy(readonlyfs.New(fsys), "f", fsys, "copy"); err != nil {
		t.Errorf("Copy() from a read-only file system = %v, want nil", err)
	}
}

// guardFS stands for a wrapper that keeps the file f from being read, and that
// offers CopyFile like the file system it wraps.
type guardFS struct{ types.WriteFS }

func (fsys guardFS) Open(name string) (fs.File, error) {
	if name == "f" {
		return nil, fs.ErrPermission
	}
	return fsys.WriteFS.Open(name)
}

func (fsys guardFS) CopyFile(srcPath, _ string) error {
	return &fs.PathError{Op: "copyfile", Path: srcPath, Err: fs.ErrPermission}
}

func TestCopyFromAWrapperOfTheDestination(t *testing.T) {
	fsys := newTestLocalFS(t)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	ufsdriversTesting.WriteFile(t, fsys, "f", "content")
	if err := ops.Copy(guardFS{fsys}, "f", fsys, "copy"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("Copy() from a guarded file system = %v, want ErrPermission", err)
	}
	if _, err := fsys.Stat("copy"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Stat(copy) = %v, want ErrNotExist", err)
	}
}

func TestCopyOntoItself(t *testing.T) {
	for name, newFS := range map[string]func(testing.TB) types.WriteFS{"local": newTestLocalFS, "memory": newTestMemFS} {
		t.Run(name, func(t *testing.T) {
			fsys := newFS(t)
			t.Cleanup(ufsTesting.ValidateClose(t, fsys))
			ufsdriversTesting.WriteFile(t, fsys, "f", "content")
			for _, src := range []fs.FS{fsys, readonlyfs.New(fsys)} {
				if err := ops.Copy(src, "f", fsys, "f"); !errors.Is(err, fs.ErrExist) {
					t.Errorf("Copy() of a file onto itself from %T = %v, want ErrExist", src, err)
				}
			}
			if data, err := fsys.ReadFile("f"); err != nil || string(data) != "content" {
				t.Errorf("the file = %q, %v, want it unchanged", data, err)
			}
		})
	}
}
