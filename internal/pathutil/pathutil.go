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

// Package pathutil provides helpers for manipulating and validating the
// slash-separated path names used by ufs file systems.
package pathutil

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"runtime"
	"strings"

	"github.com/cloudfra/ufs/internal/ufserrors"
)

const (
	// CwdPath is the [fs.ValidPath] name of a file system's root directory.
	CwdPath = "."
	// UnixSeparator is the path separator used by [fs.FS] names.
	UnixSeparator = "/"
	// WindowsSeparator is the Windows path separator.
	WindowsSeparator = "\\"

	unixAndWindowsSlashCutset = UnixSeparator + WindowsSeparator
)

// RemovePrefix removes the directory removePath from name. It reports false
// if name is not removePath or a descendant of it.
func RemovePrefix(name string, removePath string) (string, bool) {
	removePath = path.Clean(removePath)
	name = path.Clean(name)
	if IsCwd(removePath) {
		return name, true
	}
	if removePath == name {
		return CwdPath, true
	}
	return strings.CutPrefix(name, removePath+UnixSeparator)
}

// TrimSlash removes leading and trailing Unix and Windows separators.
func TrimSlash(name string) string {
	return strings.Trim(name, unixAndWindowsSlashCutset)
}

// Split splits name into its slash-separated components.
func Split(name string) []string {
	return strings.Split(TrimSlash(name), UnixSeparator)
}

// Validate returns an [fs.PathError] wrapping [fs.ErrInvalid] if name is not
// an [fs.ValidPath].
func Validate(op ufserrors.OpType, name string) error {
	if !fs.ValidPath(name) {
		return ufserrors.NewPathError(op, name, fmt.Errorf("%q is not a valid path for %s, %w", name, runtime.GOOS, fs.ErrInvalid))
	}
	return nil
}

// ValidateRename checks the arguments of a rename from oldPath to newPath,
// reporting them under op. It returns an [fs.PathError] wrapping
// [fs.ErrInvalid] if either is not an [fs.ValidPath], an [os.LinkError]
// wrapping [fs.ErrPermission] if either is the root, and one wrapping
// [fs.ErrInvalid] if newPath is below oldPath, since a directory cannot be
// moved into itself.
func ValidateRename(op ufserrors.OpType, oldPath string, newPath string) error {
	if err := ValidateNamePair(op, oldPath, newPath); err != nil {
		return err
	}
	if strings.HasPrefix(newPath, oldPath+UnixSeparator) {
		return ufserrors.NewLinkError(op, oldPath, newPath, fmt.Errorf("cannot move %q into itself, %w", oldPath, fs.ErrInvalid))
	}
	return nil
}

// ValidateNamePair checks the two names of an operation such as a rename or a
// hard link, reporting them under op: an [fs.PathError] wrapping
// [fs.ErrInvalid] if either is not an [fs.ValidPath], and an [os.LinkError]
// wrapping [fs.ErrPermission] if either is the root, which cannot be moved or
// linked.
func ValidateNamePair(op ufserrors.OpType, oldPath string, newPath string) error {
	if err := Validate(op, oldPath); err != nil {
		return err
	}
	if err := Validate(op, newPath); err != nil {
		return err
	}
	if IsCwd(oldPath) || IsCwd(newPath) {
		return ufserrors.NewLinkError(op, oldPath, newPath, fs.ErrPermission)
	}
	return nil
}

// ValidateFileName checks that name can be the path of a file: it returns an
// [fs.PathError] for op wrapping [fs.ErrInvalid] if name is not an
// [fs.ValidPath] or is the root, which is always a directory.
func ValidateFileName(op ufserrors.OpType, name string) error {
	if err := Validate(op, name); err != nil {
		return err
	}
	if IsCwd(name) {
		return ufserrors.NewPathError(op, name, fmt.Errorf("the root is a directory, %w", fs.ErrInvalid))
	}
	return nil
}

// CoerceUnix replaces Windows separators in name with Unix separators.
func CoerceUnix(name string) string {
	return strings.ReplaceAll(name, WindowsSeparator, UnixSeparator)
}

// TempDir returns the OS temp directory, coerced to forward slashes.
func TempDir() string {
	return CoerceUnix(os.TempDir())
}

// IsDirName reports whether name refers to a directory by its spelling alone.
func IsDirName(name string) bool {
	return IsCwd(name) || strings.HasSuffix(name, UnixSeparator)
}

// IsCwd reports whether name refers to the root directory.
func IsCwd(name string) bool {
	return name == "" || name == CwdPath
}
