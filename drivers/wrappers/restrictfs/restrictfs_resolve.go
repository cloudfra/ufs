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
	"io/fs"
	"path"
	"strings"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
)

// archiveDirExt is what the content folder of an archive adds to its name, see
// [types.MountedArchiveDirFS].
const archiveDirExt = ".d"

// place is where a name leads and whether a caller is kept from it.
type place struct {
	// name is the path as the caller spelled it.
	name string
	// restricted says that the policy marks the entry, or that it cannot be told
	// which entry the name leads to.
	restricted bool
}

// resolve finds the place name leads to by looking at each of its components. An
// error says that one of them cannot be looked at, which refuses the operation:
// what is there may be restricted.
func (fsys *restrictFS) resolve(op types.OpType, name string) (place, error) {
	if fsys.policy.Restricted(name) {
		return place{name: name, restricted: true}, nil
	}
	restricted, err := fsys.leadsAstray(name)
	if err != nil {
		return place{}, opError(op, name, err)
	}

	return place{name: name, restricted: restricted}, nil
}

// leadsAstray reports whether a component of name makes it lead somewhere other
// than its spelling says, or into a restricted archive.
func (fsys *restrictFS) leadsAstray(name string) (bool, error) {
	if pathutil.IsCwd(name) {
		return false, nil
	}
	dir := pathutil.CwdPath
	for rest, more := name, true; more; {
		var component string
		component, rest, more = strings.Cut(rest, pathutil.UnixSeparator)
		current := path.Join(dir, component)
		if fsys.restrictedArchive(current) {
			return true, nil
		}
		info, err := fsys.inner.Lstat(current)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if fsys.isLink(current, info.Mode()) {
			return true, nil
		}
		if listed, err := fsys.isListed(dir, component); err != nil || !listed {
			return true, err
		}
		if info.Mode().IsRegular() {
			// Nothing is below a file, which the operation reports itself.
			return false, nil
		}
		dir = current
	}

	return false, nil
}

// restrictedArchive reports whether name is the content folder of an archive
// that is restricted itself.
func (fsys *restrictFS) restrictedArchive(name string) bool {
	archive, ok := strings.CutSuffix(name, archiveDirExt)

	return ok && fsys.policy.Restricted(archive) && fsys.IsMountedArchiveDir(name)
}

// isLink reports whether the entry at name with the given mode leads elsewhere.
// Windows has links that report no link type, such as junctions, and only
// reading one tells it from the other irregular files.
func (fsys *restrictFS) isLink(name string, mode fs.FileMode) bool {
	if mode&fs.ModeSymlink != 0 {
		return true
	}
	if mode&fs.ModeIrregular == 0 {
		return false
	}
	_, err := fsys.inner.ReadLink(name)

	return err == nil
}

// isListed reports whether the folder dir lists component. Windows opens a file
// by a short name too, such as ID_ED2~1 for id_ed25519, and no listing has that
// one, so nothing says which entry it leads to.
func (fsys *restrictFS) isListed(dir, component string) (bool, error) {
	if !strings.Contains(component, "~") {
		return true, nil
	}
	entries, err := fsys.inner.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), component) {
			return true, nil
		}
	}

	return false, nil
}

// holdsRestricted reports whether anything below at is restricted. It does not
// look into archives, whose content goes wherever the archive does, nor through
// links.
func (fsys *restrictFS) holdsRestricted(at place) (bool, error) {
	if fsys.IsMountedArchiveDir(at.name) {
		// Asked first: looking at the folder would mount the archive, and Windows
		// neither moves nor removes a file that is open.
		return false, nil
	}
	info, err := fsys.inner.Lstat(at.name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil || !info.IsDir() {
		return false, err
	}
	entries, err := fsys.inner.ReadDir(at.name)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		below := place{name: path.Join(at.name, entry.Name())}
		if fsys.policy.Restricted(below.name) {
			return true, nil
		}
		if !entry.IsDir() {
			continue
		}
		if held, err := fsys.holdsRestricted(below); err != nil || held {
			return held, err
		}
	}

	return false, nil
}
