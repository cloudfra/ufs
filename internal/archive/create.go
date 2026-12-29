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

package archive

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/mholt/archives"
)

// writableExtList holds the extensions of the archive formats Create can
// write. The read-only formats in extList are absent: no pure-Go library
// writes 7z, and the RAR compression format is proprietary.
var writableExtList = []string{".tar", ".tar.gz", ".tar.bz2", ".tar.xz", ".tar.lz4", ".tar.br", ".tar.zst", ".zip"}

// IsWritablePath reports whether name has the extension of an archive format
// that Create can write.
func IsWritablePath(name string) bool {
	lowerPath := strings.ToLower(name)
	for _, suffix := range writableExtList {
		if strings.HasSuffix(lowerPath, suffix) {
			return true
		}
	}
	return false
}

// Create writes to w an archive named name that holds the contents of the
// directory dir, in the archive format its extension selects. The directory
// itself is not an entry: its contents become the root of the archive. An
// unsupported extension or a format that cannot be written, such as 7z, is
// reported as an error.
func Create(ctx context.Context, name string, dir string, w io.Writer) error {
	if !IsWritablePath(name) {
		return fmt.Errorf("cannot create archive %q, not a writable archive format", name)
	}
	format, _, err := archives.Identify(ctx, name, nil)
	if err != nil {
		return fmt.Errorf("cannot identify the format of archive %q, %w", name, err)
	}
	archiver, ok := format.(archives.Archiver)
	if !ok {
		return fmt.Errorf("cannot create archive %q, the format does not support writing", name)
	}
	// The trailing separator on the key makes the directory's contents, not
	// the directory itself, the root of the archive; an empty in-archive
	// value then names them relative to that root.
	files, err := archives.FilesFromDisk(ctx, nil, map[string]string{filepath.Clean(dir) + string(filepath.Separator): ""})
	if err != nil {
		return fmt.Errorf("cannot collect the contents of %q for archive %q, %w", dir, name, err)
	}
	if err := archiver.Archive(ctx, w, files); err != nil {
		return fmt.Errorf("cannot create archive %q, %w", name, err)
	}
	return nil
}
