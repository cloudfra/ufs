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

// Package ufserrors provides error helpers shared by ufs and its internal
// packages.
package ufserrors

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// ErrDirNotEmpty is returned when removing a directory that still has
// children.
var ErrDirNotEmpty = errors.New("directory not empty")

// OpType names the operation a file-system error is about, the vocabulary of
// the Op field of an [fs.PathError] and an [os.LinkError]. It is declared here,
// below [github.com/cloudfra/ufs/drivers/types] which declares its constants,
// so that the helpers here take an operation rather than a string.
type OpType string

// NewPathError returns an [fs.PathError] for op on name.
func NewPathError(op OpType, name string, err error) error {
	return &fs.PathError{
		Op:   string(op),
		Path: name,
		Err:  err,
	}
}

// NewLinkError returns an [os.LinkError] for op from oldName to newName, the
// error [os.Rename] returns. An [*fs.PathError] or [*os.LinkError] err is
// unwrapped first, since the link error already names the paths.
func NewLinkError(op OpType, oldName, newName string, err error) error {
	switch e := err.(type) {
	case *fs.PathError:
		err = e.Err
	case *os.LinkError:
		err = e.Err
	}
	return &os.LinkError{
		Op:  string(op),
		Old: oldName,
		New: newName,
		Err: err,
	}
}

// ChangePathErrorOp sets Op to op when err is an [*fs.PathError], modifying
// err in place, and returns val and err unchanged otherwise. It lets a method
// that delegates to another (such as Lstat calling Stat) report its own op.
func ChangePathErrorOp[T any](val T, err error, op OpType) (T, error) {
	if perr, ok := err.(*fs.PathError); ok {
		perr.Op = string(op)
		return val, err
	}
	return val, err
}

// Join returns nil if all errs are nil, returns the single non-nil error
// directly (without wrapping) if exactly one is non-nil, or [errors.Join]
// when multiple are non-nil. This avoids the join wrapper overhead and the
// change in error identity that errors.Join introduces for the
// single-error case.
func Join(errs ...error) error {
	var first error
	multiple := false
	for _, err := range errs {
		if err == nil {
			continue
		}
		if first == nil {
			first = err
			continue
		}
		multiple = true
		break
	}
	switch {
	case first == nil:
		return nil
	case !multiple:
		return first
	default:
		return errors.Join(errs...)
	}
}

// NewUnimplemented returns the error for an operation fsys cannot perform at
// all. It wraps [errors.ErrUnsupported], so a caller can tell "not possible
// here" apart from a failure of the operation, and a server can report it as
// such (grpc's codes.Unimplemented, FUSE's ENOTSUP).
func NewUnimplemented(fsys fs.FS, op OpType) error {
	return fmt.Errorf("%q does not support %q: %w", fsys, op, errors.ErrUnsupported)
}
