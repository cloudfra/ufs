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
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"github.com/mholt/archives"
)

// Extract writes the contents of the archive at name into the directory dir,
// which must exist. Entries land at their names within the archive, so an
// archive of a directory tree re-forms that tree under dir. Modes and symlink
// targets are preserved; entry types no file system can hold, such as device
// nodes, are skipped. An entry that would name a path outside dir, as a
// malicious archive can hold, is an error that fails Extract.
func Extract(ctx context.Context, name string, dir string) (err error) {
	file, err := osutil.Open(name)
	if err != nil {
		return fmt.Errorf("cannot open archive %q to extract it, %w", name, err)
	}
	defer func() {
		err = ufserrors.Join(err, file.Close())
	}()
	format, _, err := archives.Identify(ctx, name, file)
	if err != nil {
		return fmt.Errorf("cannot identify the format of archive %q, %w", name, err)
	}
	extractor, ok := format.(archives.Extractor)
	if !ok {
		return fmt.Errorf("cannot extract archive %q, the format does not support reading", name)
	}
	if extractErr := extractor.Extract(ctx, file, func(_ context.Context, f archives.FileInfo) error {
		return extractFile(f, dir)
	}); extractErr != nil {
		err = fmt.Errorf("cannot extract archive %q into %q, %w", name, dir, extractErr)
		return err
	}
	return nil
}

// extractFile writes one entry of an archive into dir, keeping its mode and,
// for a symlink, its target.
func extractFile(f archives.FileInfo, dir string) error {
	full, err := extractPath(dir, f.NameInArchive)
	if err != nil {
		return err
	}
	mode := f.Mode()
	switch {
	case f.IsDir():
		return osutil.MkdirAll(full)
	case mode&os.ModeSymlink != 0:
		if err := osutil.MkdirAll(filepath.Dir(full)); err != nil {
			return err
		}
		// A stale entry of any kind may sit at full, as archives can hold
		// several generations of a name; remove it before linking.
		if _, err := osutil.Stat(full); err == nil {
			if err := osutil.Remove(full); err != nil {
				return err
			}
		}
		return osutil.Symlink(f.LinkTarget, full)
	case mode&(os.ModeDevice|os.ModeCharDevice|os.ModeSocket|os.ModeNamedPipe) != 0:
		return nil
	default:
		if err := osutil.MkdirAll(filepath.Dir(full)); err != nil {
			return err
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		err = extractFileContents(src, full, mode.Perm())
		return ufserrors.Join(err, src.Close())
	}
}

// extractFileContents writes src to the new file at full with the given
// permission bits, keeping them so an archive round-tripped through a
// staging directory re-stores them unchanged.
func extractFileContents(src io.Reader, full string, perm fs.FileMode) error {
	dst, err := osutil.Create(full)
	if err != nil {
		return err
	}
	if err := dst.Chmod(perm); err != nil {
		return ufserrors.Join(err, dst.Close())
	}
	if _, err := io.Copy(dst, src); err != nil {
		return ufserrors.Join(err, dst.Close())
	}
	return osutil.FlushAndClose(dst, full)
}

// extractPath joins an entry's name within an archive onto dir, refusing a
// name that would escape it. Archive names are slash-separated and may be
// escaped poorly, so traversal and absolute names are rejected outright.
func extractPath(dir, nameInArchive string) (string, error) {
	name := path.Clean(filepath.ToSlash(nameInArchive))
	if name == "." {
		// tar archives often hold an entry for their own root directory.
		return dir, nil
	}
	if strings.HasPrefix(filepath.ToSlash(nameInArchive), "/") || name == ".." || strings.HasPrefix(name, "../") {
		return "", fmt.Errorf("cannot extract archive entry %q, it names a path outside the target directory", nameInArchive)
	}
	return filepath.Join(dir, name), nil
}
