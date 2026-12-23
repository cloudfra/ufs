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

package restrictfs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/cloudfra/ufs/drivers/polyfills"
)

// hostFiles are files of the host that are restricted wherever they turn up in
// the wrapped file system, by absolute path. They are looked up at each use,
// because replacing one makes it another file.
type hostFiles []string

// newHostFiles checks the paths in [Options.Files].
func newHostFiles(names []string) (hostFiles, error) {
	files := make(hostFiles, 0, len(names))
	for _, name := range names {
		if name == "" {
			return nil, errors.New("restrictfs: Files holds an empty path")
		}
		abs, err := filepath.Abs(name)
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(abs); err == nil && info.IsDir() {
			return nil, fmt.Errorf("restrictfs: %q in Files is a folder", name)
		}
		files = append(files, abs)
	}

	return files, nil
}

// identities describes the files that exist, for [os.SameFile].
func (files hostFiles) identities() []fs.FileInfo {
	var found []fs.FileInfo
	for _, file := range files {
		if info, err := os.Stat(file); err == nil {
			found = append(found, info)
		}
	}

	return found
}

// isHostFile reports whether the entry at name, which is no link and which info
// describes, is one of those that identities returns.
func (fsys *restrictFS) isHostFile(name string, info fs.FileInfo, identities func() []fs.FileInfo) bool {
	if len(fsys.files) == 0 || info.IsDir() {
		return false
	}
	if !os.SameFile(info, info) {
		// Not from the host as it is. The entry may still be a file of the host,
		// described by a decorator.
		hostPath, err := polyfills.ExternalPath(fsys.inner, name)
		if err != nil {
			return false
		}
		if info, err = os.Stat(hostPath); err != nil {
			return false
		}
	}
	for _, file := range identities() {
		if os.SameFile(info, file) {
			return true
		}
	}

	return false
}

// listedIdentities is [hostFiles.identities] for all entries of one listing,
// asked for once and only if somebody wants to know about an entry.
func (fsys *restrictFS) listedIdentities() func() []fs.FileInfo {
	if len(fsys.files) == 0 {
		return nil
	}

	return sync.OnceValue(fsys.files.identities)
}

// isListedHostFile is isHostFile for an entry that a listing found at the given
// place.
func (fsys *restrictFS) isListedHostFile(at place, entry fs.DirEntry, identities func() []fs.FileInfo) (bool, error) {
	if len(fsys.files) == 0 {
		return false, nil
	}
	info, err := entry.Info()
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	return fsys.isHostFile(at.resolved, info, identities), nil
}

// isMissingHostFile reports whether name, which does not exist, is where one of
// the files belongs, or is below that. Whoever creates it would write the file
// for the application.
func (fsys *restrictFS) isMissingHostFile(name string) bool {
	if len(fsys.files) == 0 {
		return false
	}
	hostPath, err := polyfills.ExternalPath(fsys.inner, name)
	if err != nil {
		return false
	}
	for _, file := range fsys.files {
		for at := hostPath; at != filepath.Dir(at); at = filepath.Dir(at) {
			if sameName(filepath.Base(at), filepath.Base(file)) && sameFolder(filepath.Dir(at), filepath.Dir(file)) {
				return true
			}
		}
	}

	return false
}

// sameName reports whether some system takes a and b for one name.
func sameName(a, b string) bool {
	return foldPath(a, true) == foldPath(b, true)
}

// sameFolder reports whether a and b are paths of one folder.
func sameFolder(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	aInfo, aErr := os.Stat(a)
	bInfo, bErr := os.Stat(b)

	return aErr == nil && bErr == nil && os.SameFile(aInfo, bInfo)
}
