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

package buffile

import (
	"errors"
	"io"
	"io/fs"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"
)

var testModTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// newTestFile returns a memory-backed File; benchmarks keep to that
// implementation so their numbers stay comparable across runs.
func newTestFile(pathName, content string) File {
	return newMemFile(pathName, content)
}

// newMemFile returns a memory-backed File.
func newMemFile(pathName, content string) File {
	return NewMemFile(pathName, []byte(content), 0o644, testModTime)
}

// newLocalFile returns a temporary-file-backed File. Its Close runs in the
// cleanup as well as in the test: closing twice is a documented no-op.
func newLocalFile(t *testing.T, pathName, content string) File {
	t.Helper()
	f, err := NewLocalFileCopy(pathName, strings.NewReader(content), 0o644, testModTime)
	if err != nil {
		t.Fatalf("NewLocalFileCopy() = %v, want nil", err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Errorf("Close() in cleanup = %v, want nil", err)
		}
	})
	return f
}

// eachImpl runs fn against both backing implementations.
func eachImpl(t *testing.T, fn func(t *testing.T, newFile func(pathName, content string) File)) {
	t.Helper()
	t.Run("memory", func(t *testing.T) { fn(t, newMemFile) })
	t.Run("local", func(t *testing.T) { fn(t, func(p, c string) File { return newLocalFile(t, p, c) }) })
}

func TestConstructors(t *testing.T) {
	t.Run("NewMemFileCopy", func(t *testing.T) {
		f, err := NewMemFileCopy("copied.txt", strings.NewReader("hello"), 0o600, testModTime)
		if err != nil {
			t.Fatalf("NewMemFileCopy() = %v, want nil", err)
		}
		info, err := f.Stat()
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() != 5 || info.Mode() != 0o600 {
			t.Errorf("Stat() = (%d, %v), want (5, -rw-------)", info.Size(), info.Mode())
		}
	})

	t.Run("NewMemFileCopy_error", func(t *testing.T) {
		f, err := NewMemFileCopy("bad.txt", iotest.ErrReader(errors.New("boom")), 0o644, testModTime)
		if err == nil {
			t.Fatal("NewMemFileCopy() = nil, want error")
		}
		if f != nil {
			t.Errorf("NewMemFileCopy() returned %v alongside an error, want nil", f)
		}
	})

	t.Run("NewLocalFileCopy", func(t *testing.T) {
		f, err := NewLocalFileCopy("disk.txt", strings.NewReader("hello"), 0o600, testModTime)
		if err != nil {
			t.Fatalf("NewLocalFileCopy() = %v, want nil", err)
		}
		defer func() {
			if err := f.Close(); err != nil {
				t.Errorf("Close() in cleanup = %v, want nil", err)
			}
		}()
		info, err := f.Stat()
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() != 5 || info.Mode() != 0o600 {
			t.Errorf("Stat() = (%d, %v), want (5, -rw-------)", info.Size(), info.Mode())
		}
	})

	t.Run("NewLocalFileCopy_error", func(t *testing.T) {
		f, err := NewLocalFileCopy("bad.txt", iotest.ErrReader(errors.New("boom")), 0o644, testModTime)
		if err == nil {
			t.Fatal("NewLocalFileCopy() = nil, want error")
		}
		if f != nil {
			t.Errorf("NewLocalFileCopy() returned %v alongside an error, want nil", f)
		}
	})
}

func TestFileStat(t *testing.T) {
	eachImpl(t, func(t *testing.T, newFile func(string, string) File) {
		t.Run("populated", func(t *testing.T) {
			f := newFile("dir/hello.txt", "hello world")
			info, err := f.Stat()
			if err != nil {
				t.Fatalf("Stat() = %v, want nil", err)
			}
			if info.Name() != "hello.txt" {
				t.Errorf("Stat().Name() = %q, want %q", info.Name(), "hello.txt")
			}
			if info.Size() != int64(len("hello world")) {
				t.Errorf("Stat().Size() = %d, want %d", info.Size(), len("hello world"))
			}
			if info.Mode() != 0o644 {
				t.Errorf("Stat().Mode() = %v, want %v", info.Mode(), fs.FileMode(0o644))
			}
			if !info.ModTime().Equal(testModTime) {
				t.Errorf("Stat().ModTime() = %v, want %v", info.ModTime(), testModTime)
			}
			if info.IsDir() {
				t.Error("Stat().IsDir() reports a directory")
			}
		})

		t.Run("empty", func(t *testing.T) {
			f := newFile("empty.txt", "")
			info, err := f.Stat()
			if err != nil {
				t.Fatalf("Stat() = %v, want nil", err)
			}
			if info.Size() != 0 {
				t.Errorf("Stat().Size() = %d, want 0", info.Size())
			}
		})

		t.Run("follows_writes", func(t *testing.T) {
			f := newFile("x.txt", "abcdef")
			if _, err := f.Seek(0, io.SeekEnd); err != nil {
				t.Fatal(err)
			}
			if _, err := f.Write([]byte("ghi")); err != nil {
				t.Fatal(err)
			}
			info, err := f.Stat()
			if err != nil {
				t.Fatal(err)
			}
			if info.Size() != 9 {
				t.Errorf("Stat().Size() after Write = %d, want 9", info.Size())
			}
		})
	})
}

func TestFileRead(t *testing.T) {
	eachImpl(t, func(t *testing.T, newFile func(string, string) File) {
		t.Run("sequential", func(t *testing.T) {
			f := newFile("seq.txt", "abcdefghij")
			buf := make([]byte, 4)
			n, err := f.Read(buf)
			if n != 4 || err != nil || string(buf) != "abcd" {
				t.Fatalf("Read() = (%d, %v, %q), want (4, nil, %q)", n, err, buf, "abcd")
			}
			n, err = f.Read(buf)
			if n != 4 || err != nil || string(buf) != "efgh" {
				t.Fatalf("second Read() = (%d, %v, %q), want (4, nil, %q)", n, err, buf, "efgh")
			}
			n, err = f.Read(buf)
			if n != 2 || err != nil || string(buf[:n]) != "ij" {
				t.Fatalf("third Read() = (%d, %v, %q), want (2, nil, %q)", n, err, buf[:n], "ij")
			}
			if n, err = f.Read(buf); n != 0 || err != io.EOF {
				t.Errorf("Read() at end = (%d, %v), want (0, io.EOF)", n, err)
			}
		})

		t.Run("empty", func(t *testing.T) {
			f := newFile("empty.txt", "")
			if n, err := f.Read(make([]byte, 4)); n != 0 || err != io.EOF {
				t.Errorf("Read() on empty content = (%d, %v), want (0, io.EOF)", n, err)
			}
		})

		t.Run("after_seek_past_end", func(t *testing.T) {
			f := newFile("x.txt", "abc")
			if _, err := f.Seek(10, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			if n, err := f.Read(make([]byte, 4)); n != 0 || err != io.EOF {
				t.Errorf("Read() past end = (%d, %v), want (0, io.EOF)", n, err)
			}
		})

		t.Run("zero_length", func(t *testing.T) {
			f := newFile("x.txt", "abc")
			if n, err := f.Read(nil); n != 0 || err != nil {
				t.Errorf("Read(nil) = (%d, %v), want (0, nil)", n, err)
			}
		})
	})
}

func TestFileReadAt(t *testing.T) {
	eachImpl(t, func(t *testing.T, newFile func(string, string) File) {
		f := newFile("x.txt", "hello world")

		t.Run("from_start", func(t *testing.T) {
			buf := make([]byte, 5)
			n, err := f.ReadAt(buf, 0)
			if err != nil {
				t.Fatalf("ReadAt(0) = %v, want nil", err)
			}
			if n != 5 || string(buf) != "hello" {
				t.Errorf("ReadAt(0) = (%d, %q), want (5, %q)", n, buf, "hello")
			}
		})

		t.Run("exact_fill_at_end_reports_nil_like_os_file", func(t *testing.T) {
			buf := make([]byte, len("world"))
			n, err := f.ReadAt(buf, int64(len("hello ")))
			if err != nil {
				t.Errorf("ReadAt() err = %v, want nil (read fills the buffer exactly at the end, as os.File.ReadAt does)", err)
			}
			if n != len("world") || string(buf) != "world" {
				t.Errorf("ReadAt() = (%d, %q), want (%d, %q)", n, buf, len("world"), "world")
			}
		})

		t.Run("partial_at_end_returns_eof", func(t *testing.T) {
			buf := make([]byte, 5)
			n, err := f.ReadAt(buf, 9)
			if !errors.Is(err, io.EOF) {
				t.Errorf("ReadAt(9) err = %v, want io.EOF", err)
			}
			if n != 2 || string(buf[:n]) != "ld" {
				t.Errorf("ReadAt(9) = (%d, %q), want (2, %q)", n, buf[:n], "ld")
			}
		})

		t.Run("offset_at_or_past_content_length_is_eof", func(t *testing.T) {
			for _, off := range []int64{int64(len("hello world")), 1000} {
				if n, err := f.ReadAt(make([]byte, 4), off); n != 0 || !errors.Is(err, io.EOF) {
					t.Errorf("ReadAt(%d) = (%d, %v), want (0, io.EOF)", off, n, err)
				}
			}
		})

		t.Run("negative_offset_errors", func(t *testing.T) {
			n, err := f.ReadAt(make([]byte, 4), -1)
			if n != 0 {
				t.Errorf("ReadAt(-1) n = %d, want 0", n)
			}
			var pe *fs.PathError
			if !errors.As(err, &pe) {
				t.Fatalf("ReadAt(-1) error = %v, want a *fs.PathError", err)
			}
			if pe.Op != "readat" {
				t.Errorf("ReadAt(-1) PathError.Op = %q, want %q", pe.Op, "readat")
			}
		})

		t.Run("does_not_move_read_offset", func(t *testing.T) {
			g := newFile("cursor.txt", "abcdef")
			if _, err := g.Seek(2, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			if _, err := g.ReadAt(make([]byte, 2), 0); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 1)
			if _, err := g.Read(buf); err != nil {
				t.Fatal(err)
			}
			if string(buf) != "c" {
				t.Errorf("Read() after ReadAt() = %q, want %q (cursor should still be at offset 2)", buf, "c")
			}
		})

		t.Run("on_empty_content", func(t *testing.T) {
			g := newFile("empty.txt", "")
			if n, err := g.ReadAt(make([]byte, 1), 0); n != 0 || !errors.Is(err, io.EOF) {
				t.Errorf("ReadAt(0) on empty content = (%d, %v), want (0, io.EOF)", n, err)
			}
		})
	})
}

func TestFileSeek(t *testing.T) {
	eachImpl(t, func(t *testing.T, newFile func(string, string) File) {
		t.Run("whences", func(t *testing.T) {
			f := newFile("x.txt", "0123456789")
			for _, tc := range []struct {
				whence int
				offset int64
				want   int64
			}{
				{io.SeekStart, 3, 3},
				{io.SeekCurrent, 2, 5},
				{io.SeekEnd, -4, 6},
				{io.SeekEnd, 0, 10},
			} {
				got, err := f.Seek(tc.offset, tc.whence)
				if got != tc.want || err != nil {
					t.Errorf("Seek(%d, %d) = (%d, %v), want (%d, nil)", tc.offset, tc.whence, got, err, tc.want)
				}
			}
		})

		t.Run("before_start_errors", func(t *testing.T) {
			f := newFile("x.txt", "abc")
			if _, err := f.Seek(-1, io.SeekStart); err == nil {
				t.Fatal("Seek(-1, SeekStart) = nil, want an error")
			}
		})

		t.Run("invalid_whence_errors", func(t *testing.T) {
			f := newFile("x.txt", "abc")
			if _, err := f.Seek(1, 99); err == nil {
				t.Fatal("Seek(1, 99) = nil, want an error")
			}
		})

		t.Run("past_end_then_write_zero_fills", func(t *testing.T) {
			f := newFile("sparse.txt", "ab")
			if _, err := f.Seek(5, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			if _, err := f.Write([]byte("Z")); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 6)
			if _, err := f.ReadAt(buf, 0); err != nil {
				t.Fatal(err)
			}
			if string(buf) != "ab\x00\x00\x00Z" {
				t.Errorf("content after sparse write = %q, want %q", buf, "ab\x00\x00\x00Z")
			}
		})
	})
}

func TestFileSeekAfterClose(t *testing.T) {
	t.Run("memory_keeps_answering", func(t *testing.T) {
		f := newMemFile("x.txt", "abc")
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if got, err := f.Seek(2, io.SeekStart); got != 2 || err != nil {
			t.Errorf("Seek() after Close = (%d, %v), want (2, nil): the memory handle has no closed descriptor behind it", got, err)
		}
	})

	t.Run("local_errors_like_os_file", func(t *testing.T) {
		f := newLocalFile(t, "x.txt", "abc")
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Seek(2, io.SeekStart); !errors.Is(err, fs.ErrClosed) {
			t.Errorf("Seek() after Close = %v, want it to wrap fs.ErrClosed", err)
		}
	})
}

// TestFileStatDoesNotMoveOffset pins that answering the size leaves the
// handle's position where it stands, so a Read after a Stat goes on where
// the last one left off.
func TestFileStatDoesNotMoveOffset(t *testing.T) {
	eachImpl(t, func(t *testing.T, newFile func(string, string) File) {
		f := newFile("s.txt", "abcdef")
		buf := make([]byte, 2)
		if _, err := f.Read(buf); err != nil {
			t.Fatal(err)
		}
		info, err := f.Stat()
		if err != nil {
			t.Fatalf("Stat() = %v, want nil", err)
		}
		if info.Size() != 6 {
			t.Errorf("Stat().Size() = %d, want 6", info.Size())
		}
		if _, err := f.Read(buf); err != nil {
			t.Fatalf("Read() after Stat() = %v, want nil", err)
		}
		if string(buf) != "cd" {
			t.Errorf("Read() after Stat() = %q, want %q", buf, "cd")
		}
	})
}

// TestMemFileErrorIdentity pins the fs.ErrInvalid wrapping the memory
// implementation gives for the argument errors the temporary-file
// implementation inherits from [os.File].
func TestMemFileErrorIdentity(t *testing.T) {
	f := newMemFile("x.txt", "abc")
	for _, tc := range []struct {
		name string
		call func() error
		op   string
	}{
		{name: "seek_before_start", call: func() error { _, err := f.Seek(-1, io.SeekStart); return err }, op: "seek"},
		{name: "seek_invalid_whence", call: func() error { _, err := f.Seek(1, 99); return err }, op: "seek"},
		{name: "read_at_negative_offset", call: func() error { _, err := f.ReadAt(make([]byte, 4), -1); return err }, op: "readat"},
		{name: "write_at_negative_offset", call: func() error { _, err := f.WriteAt([]byte("x"), -1); return err }, op: "write"},
		{name: "truncate_negative_size", call: func() error { return f.Truncate(-1) }, op: "truncate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()
			var pe *fs.PathError
			if !errors.As(err, &pe) {
				t.Fatalf("%s error = %v, want a *fs.PathError", tc.name, err)
			}
			if pe.Op != tc.op {
				t.Errorf("%s PathError.Op = %q, want %q", tc.name, pe.Op, tc.op)
			}
			if !errors.Is(err, fs.ErrInvalid) {
				t.Errorf("%s error = %v, want it to wrap fs.ErrInvalid", tc.name, err)
			}
		})
	}
}

func TestFileWrite(t *testing.T) {
	eachImpl(t, func(t *testing.T, newFile func(string, string) File) {
		for _, tc := range []struct {
			name     string
			initial  string
			seek     int64
			written  string
			want     string
			wantSize int64
		}{
			{name: "append", initial: "abc", seek: -1, written: "def", want: "abcdef", wantSize: 6},
			{name: "overwrite", initial: "abcdef", seek: 1, written: "XY", want: "aXYdef", wantSize: 6},
			{name: "overwrite_prefix", initial: "abcdef", seek: 0, written: "123456", want: "123456", wantSize: 6},
			{name: "sparse_gap", initial: "ab", seek: 4, written: "z", want: "ab\x00\x00z", wantSize: 5},
			{name: "into_empty", initial: "", seek: 0, written: "hello", want: "hello", wantSize: 5},
		} {
			t.Run(tc.name, func(t *testing.T) {
				f := newFile("w.txt", tc.initial)
				if tc.seek >= 0 {
					if _, err := f.Seek(tc.seek, io.SeekStart); err != nil {
						t.Fatal(err)
					}
				} else if _, err := f.Seek(0, io.SeekEnd); err != nil {
					t.Fatal(err)
				}
				n, err := f.Write([]byte(tc.written))
				if n != len(tc.written) || err != nil {
					t.Fatalf("Write(%q) = (%d, %v), want (%d, nil)", tc.written, n, err, len(tc.written))
				}
				buf := make([]byte, tc.wantSize)
				if _, err := f.ReadAt(buf, 0); err != nil {
					t.Fatal(err)
				}
				if string(buf) != tc.want {
					t.Errorf("content = %q, want %q", buf, tc.want)
				}
				info, err := f.Stat()
				if err != nil {
					t.Fatal(err)
				}
				if info.Size() != tc.wantSize {
					t.Errorf("Stat().Size() = %d, want %d", info.Size(), tc.wantSize)
				}
				if _, _, dirty := f.TakeDirty(testModTime); !dirty {
					t.Error("TakeDirty() after Write = not ok, want ok")
				}
			})
		}
	})
}

func TestFileWriteString(t *testing.T) {
	eachImpl(t, func(t *testing.T, newFile func(string, string) File) {
		f := newFile("s.txt", "ab")
		if _, err := f.Seek(0, io.SeekEnd); err != nil {
			t.Fatal(err)
		}
		n, err := f.WriteString("cd")
		if n != 2 || err != nil {
			t.Fatalf("WriteString() = (%d, %v), want (2, nil)", n, err)
		}
		buf := make([]byte, 4)
		if _, err := f.ReadAt(buf, 0); err != nil {
			t.Fatal(err)
		}
		if string(buf) != "abcd" {
			t.Errorf("content = %q, want %q", buf, "abcd")
		}
	})
}

func TestFileWriteAt(t *testing.T) {
	eachImpl(t, func(t *testing.T, newFile func(string, string) File) {
		t.Run("in_place_without_moving_the_offset", func(t *testing.T) {
			f := newFile("x.txt", "abcdef")
			if _, err := f.Seek(1, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			n, err := f.WriteAt([]byte("XY"), 3)
			if n != 2 || err != nil {
				t.Fatalf("WriteAt() = (%d, %v), want (2, nil)", n, err)
			}
			buf := make([]byte, 6)
			if _, err := f.ReadAt(buf, 0); err != nil {
				t.Fatal(err)
			}
			if string(buf) != "abcXYf" {
				t.Errorf("content = %q, want %q", buf, "abcXYf")
			}
			one := make([]byte, 1)
			if got, err := f.Read(one); err != nil || got != 1 || string(one) != "b" {
				t.Errorf("Read() after WriteAt() = (%q, %v), want (%q, nil): the offset should still be 1", one[:got], err, "b")
			}
		})

		t.Run("extends_and_zero_fills", func(t *testing.T) {
			f := newFile("x.txt", "ab")
			if _, err := f.WriteAt([]byte("Z"), 4); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 5)
			if _, err := f.ReadAt(buf, 0); err != nil {
				t.Fatal(err)
			}
			if string(buf) != "ab\x00\x00Z" {
				t.Errorf("content = %q, want %q", buf, "ab\x00\x00Z")
			}
		})

		t.Run("negative_offset_errors", func(t *testing.T) {
			f := newFile("x.txt", "abc")
			if _, err := f.WriteAt([]byte("x"), -1); err == nil {
				t.Error("WriteAt(-1) = nil, want an error")
			}
		})
	})
}

func TestFileTruncate(t *testing.T) {
	eachImpl(t, func(t *testing.T, newFile func(string, string) File) {
		t.Run("shrink", func(t *testing.T) {
			f := newFile("x.txt", "abcdef")
			if err := f.Truncate(3); err != nil {
				t.Fatalf("Truncate(3) = %v, want nil", err)
			}
			info, err := f.Stat()
			if err != nil {
				t.Fatal(err)
			}
			if info.Size() != 3 {
				t.Errorf("Stat().Size() = %d, want 3", info.Size())
			}
			if n, err := f.ReadAt(make([]byte, 4), 0); n != 3 || !errors.Is(err, io.EOF) {
				t.Errorf("ReadAt() = (%d, %v), want (3, io.EOF)", n, err)
			}
		})

		t.Run("grow_with_zeros", func(t *testing.T) {
			f := newFile("x.txt", "ab")
			if err := f.Truncate(5); err != nil {
				t.Fatalf("Truncate(5) = %v, want nil", err)
			}
			buf := make([]byte, 5)
			if _, err := f.ReadAt(buf, 0); err != nil {
				t.Fatal(err)
			}
			if string(buf) != "ab\x00\x00\x00" {
				t.Errorf("content = %q, want %q", buf, "ab\x00\x00\x00")
			}
		})

		t.Run("leaves_the_offset_alone", func(t *testing.T) {
			f := newFile("x.txt", "abcdef")
			if _, err := f.Seek(5, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			if err := f.Truncate(2); err != nil {
				t.Fatal(err)
			}
			if n, err := f.Read(make([]byte, 1)); n != 0 || err != io.EOF {
				t.Errorf("Read() at the old offset after Truncate(2) = (%d, %v), want (0, io.EOF)", n, err)
			}
		})

		t.Run("negative_size_errors", func(t *testing.T) {
			f := newFile("x.txt", "abc")
			if err := f.Truncate(-1); err == nil {
				t.Fatal("Truncate(-1) = nil, want an error")
			}
		})
	})
}

func TestFileClosed(t *testing.T) {
	eachImpl(t, func(t *testing.T, newFile func(string, string) File) {
		f := newFile("c.txt", "abc")
		if f.Closed() {
			t.Error("Closed() on a fresh handle = true, want false")
		}
		if err := f.Close(); err != nil {
			t.Fatalf("Close() = %v, want nil", err)
		}
		if !f.Closed() {
			t.Error("Closed() after Close = false, want true")
		}

		for _, tc := range []struct {
			name string
			call func(f File) error
		}{
			{name: "read", call: func(f File) error { _, err := f.Read(make([]byte, 4)); return err }},
			{name: "read_at", call: func(f File) error { _, err := f.ReadAt(make([]byte, 4), 0); return err }},
			{name: "write", call: func(f File) error { _, err := f.Write([]byte("x")); return err }},
			{name: "write_string", call: func(f File) error { _, err := f.WriteString("x"); return err }},
			{name: "write_at", call: func(f File) error { _, err := f.WriteAt([]byte("x"), 0); return err }},
			{name: "truncate", call: func(f File) error { return f.Truncate(1) }},
		} {
			t.Run(tc.name+"_after_close", func(t *testing.T) {
				err := tc.call(f)
				if !errors.Is(err, fs.ErrClosed) {
					t.Errorf("%s() after Close = %v, want it to wrap fs.ErrClosed", tc.name, err)
				}
				var pe *fs.PathError
				if !errors.As(err, &pe) {
					t.Errorf("%s() after Close = %v, want a *fs.PathError", tc.name, err)
				} else if pe.Path != "c.txt" {
					t.Errorf("%s() after Close PathError.Path = %q, want %q", tc.name, pe.Path, "c.txt")
				}
			})
		}

		t.Run("second_close_is_a_no-op", func(t *testing.T) {
			if err := f.Close(); err != nil {
				t.Errorf("second Close() = %v, want nil", err)
			}
		})

		t.Run("stat_keeps_answering", func(t *testing.T) {
			info, err := f.Stat()
			if err != nil {
				t.Fatalf("Stat() after Close = %v, want nil", err)
			}
			if info.Name() != "c.txt" || info.Mode() != 0o644 {
				t.Errorf("Stat() after Close = (%q, %v), want the name and mode the handle was opened with", info.Name(), info.Mode())
			}
		})

		t.Run("path_and_closed_keep_answering", func(t *testing.T) {
			if f.Path() != "c.txt" {
				t.Errorf("Path() after Close = %q, want %q", f.Path(), "c.txt")
			}
			if !f.Closed() {
				t.Error("Closed() after Close = false, want true")
			}
		})
	})
}

func TestFileTakeDirty(t *testing.T) {
	eachImpl(t, func(t *testing.T, newFile func(string, string) File) {
		t.Run("clean_until_written", func(t *testing.T) {
			f := newFile("d.txt", "abc")
			if _, _, ok := f.TakeDirty(testModTime); ok {
				t.Error("TakeDirty() on an untouched file = ok, want not ok")
			}
			if _, err := f.Seek(0, io.SeekEnd); err != nil {
				t.Fatal(err)
			}
			if _, err := f.Write([]byte("x")); err != nil {
				t.Fatal(err)
			}
			content, mode, ok := f.TakeDirty(testModTime.Add(time.Hour))
			if !ok {
				t.Fatal("TakeDirty() after Write = not ok, want ok")
			}
			if string(content) != "abcx" {
				t.Errorf("TakeDirty() content = %q, want %q", content, "abcx")
			}
			if mode != 0o644 {
				t.Errorf("TakeDirty() mode = %v, want %v", mode, fs.FileMode(0o644))
			}
			info, err := f.Stat()
			if err != nil {
				t.Fatal(err)
			}
			if !info.ModTime().Equal(testModTime.Add(time.Hour)) {
				t.Errorf("Stat().ModTime() after TakeDirty = %v, want the stamp handed to TakeDirty", info.ModTime())
			}
			if _, _, ok := f.TakeDirty(testModTime); ok {
				t.Error("second TakeDirty() = ok, want not ok (the flag was cleared)")
			}
		})

		t.Run("returned_copy_is_independent", func(t *testing.T) {
			f := newFile("d.txt", "abc")
			f.MarkDirty()
			content, _, ok := f.TakeDirty(testModTime)
			if !ok {
				t.Fatal("TakeDirty() after MarkDirty = not ok, want ok")
			}
			content[0] = 'X'
			buf := make([]byte, 3)
			if _, err := f.ReadAt(buf, 0); err != nil {
				t.Fatal(err)
			}
			if string(buf) != "abc" {
				t.Errorf("content after mutating the returned copy = %q, want %q", buf, "abc")
			}
		})

		for _, tc := range []struct {
			name  string
			write func(f File) error
		}{
			{name: "write", write: func(f File) error { _, err := f.Write([]byte("x")); return err }},
			{name: "write_string", write: func(f File) error { _, err := f.WriteString("x"); return err }},
			{name: "write_at", write: func(f File) error { _, err := f.WriteAt([]byte("x"), 0); return err }},
			{name: "truncate", write: func(f File) error { return f.Truncate(2) }},
		} {
			t.Run("marks_dirty_on_"+tc.name, func(t *testing.T) {
				f := newFile("d.txt", "abcd")
				if err := tc.write(f); err != nil {
					t.Fatal(err)
				}
				if _, _, ok := f.TakeDirty(testModTime); !ok {
					t.Errorf("%s did not mark the file dirty", tc.name)
				}
			})
		}

		t.Run("empty_write_does_not_mark_dirty", func(t *testing.T) {
			f := newFile("d.txt", "abc")
			if _, err := f.Write(nil); err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteString(""); err != nil {
				t.Fatal(err)
			}
			if _, _, ok := f.TakeDirty(testModTime); ok {
				t.Error("empty writes marked the file dirty, want still clean")
			}
		})
	})
}

func TestFileConcurrentAccess(t *testing.T) {
	eachImpl(t, func(t *testing.T, newFile func(string, string) File) {
		f := newFile("concurrent.txt", "the quick brown fox jumps over the lazy dog")
		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range 20 {
					if _, err := f.Write([]byte("x")); err != nil {
						t.Error(err)
						return
					}
					if _, err := f.ReadAt(make([]byte, 4), 0); err != nil {
						t.Error(err)
						return
					}
					if _, err := f.Seek(0, io.SeekStart); err != nil {
						t.Error(err)
						return
					}
					// Eight handles share one position, so another goroutine can
					// consume up to the end between this Seek and this Read;
					// reaching [io.EOF] there is legitimate, a different error
					// is not.
					if _, err := f.Read(make([]byte, 4)); err != nil && !errors.Is(err, io.EOF) {
						t.Error(err)
						return
					}
					if _, err := f.Stat(); err != nil {
						t.Error(err)
						return
					}
				}
			}()
		}
		wg.Wait()
	})
}

// TestInterfaceCoverage pins that both implementations answer the full
// interface the constructors hand out.
func TestInterfaceCoverage(t *testing.T) {
	eachImpl(t, func(t *testing.T, newFile func(string, string) File) {
		f := newFile("i.txt", "abc")
		if _, ok := interface{}(f).(interface {
			WriteAt([]byte, int64) (int, error)
			Truncate(int64) error
		}); !ok {
			t.Error("File does not answer WriteAt and Truncate")
		}
	})
}
