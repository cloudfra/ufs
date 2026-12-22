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
	"errors"
	"io"
	"io/fs"
	"os"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// TestNestFSOpenHandleCannotWrite checks that a handle from Open cannot change
// the file, for a backend whose own handles can write.
func TestNestFSOpenHandleCannotWrite(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	const want = "original"
	writeTestFile(t, fsys, "file.txt", []byte(want))

	opened, err := fsys.Open("file.txt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, opened))

	w, ok := opened.(io.Writer)
	if !ok {
		t.Fatalf("Open() = %T, want a handle whose Write method fails", opened)
	}
	if _, err := w.Write([]byte("changed")); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("Write() on a handle from Open = %v, want %v", err, fs.ErrInvalid)
	}
	if _, ok := opened.(io.WriterAt); ok {
		t.Error("the handle from Open implements io.WriterAt")
	}

	assertFileContent(t, fsys, "file.txt", want)
}

// TestNestFSCreateHandleCanWrite checks that refusing writes through a handle
// from Open did not reach Create, whose caller asked to write.
func TestNestFSCreateHandleCanWrite(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	f, err := fsys.Create("file.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("written"); err != nil {
		t.Errorf("WriteString() on a handle from Create = %v, want nil", err)
	}
	ufsTesting.Must(t, f.Close())

	assertFileContent(t, fsys, "file.txt", "written")
}

// TestNestFSOpenFileReadHandleCannotWrite checks that OpenFile refuses writes
// through a handle opened for reading.
func TestNestFSOpenFileReadHandleCannotWrite(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	oFS, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatalf("New returned %T, want a types.OpenFileFS", fsys)
	}
	writeTestFile(t, fsys, "file.txt", []byte("original"))

	f, err := oFS.OpenFile("file.txt", os.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, f))

	if _, err := f.Write([]byte("changed")); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("Write() on a handle opened for reading = %v, want %v", err, fs.ErrInvalid)
	}
	assertFileContent(t, fsys, "file.txt", "original")
}

// TestNestFSOpenFileWriteHandleCanWrite checks that the same refusal does not
// reach a handle the flags opened for writing.
func TestNestFSOpenFileWriteHandleCanWrite(t *testing.T) {
	t.Parallel()
	fsys, err := New(t.Context(), "memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	oFS, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatalf("New returned %T, want a types.OpenFileFS", fsys)
	}
	writeTestFile(t, fsys, "file.txt", []byte("original"))

	f, err := oFS.OpenFile("file.txt", os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("changed")); err != nil {
		t.Errorf("Write() on a handle opened for writing = %v, want nil", err)
	}
	ufsTesting.Must(t, f.Close())

	assertFileContent(t, fsys, "file.txt", "changed")
}
