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
	"io/fs"
	"testing"
)

func TestRewritePathError(t *testing.T) {
	t.Run("nil_stays_nil", func(t *testing.T) {
		if err := rewritePathError(nil, "a.txt"); err != nil {
			t.Errorf("rewritePathError(nil) = %v, want nil", err)
		}
	})

	t.Run("bare_path_error_gets_the_logical_path", func(t *testing.T) {
		in := &fs.PathError{Op: "read", Path: "/tmp/ufs-buffile-123.tmp", Err: fs.ErrClosed}
		out := rewritePathError(in, "a.txt")
		var pe *fs.PathError
		if !errors.As(out, &pe) {
			t.Fatalf("rewritePathError() = %v, want a *fs.PathError", out)
		}
		if pe.Path != "a.txt" {
			t.Errorf("Path = %q, want %q", pe.Path, "a.txt")
		}
		if pe.Op != "read" || !errors.Is(out, fs.ErrClosed) {
			t.Errorf("rewritePathError() = %v, want the Op and Err of the input kept", out)
		}
		if in.Path != "/tmp/ufs-buffile-123.tmp" {
			t.Errorf("the input error was modified: Path = %q", in.Path)
		}
	})

	t.Run("other_errors_come_back_unchanged", func(t *testing.T) {
		sentinel := errors.New("boom")
		if err := rewritePathError(sentinel, "a.txt"); err != sentinel {
			t.Errorf("rewritePathError() = %v, want the error itself", err)
		}
		wrapped := &fs.PathError{Op: "read", Path: "x.tmp", Err: fs.ErrClosed}
		if err := rewritePathError(errWrap(wrapped), "a.txt"); err != nil {
			var pe *fs.PathError
			if !errors.As(err, &pe) {
				t.Fatalf("rewritePathError() = %v, want the wrapped error kept", err)
			}
			if pe.Path != "x.tmp" {
				t.Errorf("Path = %q, want the wrapped error kept as it was", pe.Path)
			}
		}
	})
}

// errWrap stands in for a wrapped error, which is not a bare *fs.PathError.
func errWrap(err error) error {
	return wrapError{err: err}
}

// wrapError is a minimal wrapper that does not unwrap.
type wrapError struct {
	err error
}

func (w wrapError) Error() string { return "wrapped: " + w.err.Error() }
func (w wrapError) Unwrap() error { return w.err }
