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
	"path/filepath"
	"strings"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
)

// archiveDirExt is what the content folder of an archive adds to its name, see
// [types.MountedArchiveDirFS].
const archiveDirExt = ".d"

// maxHops is how many links one path may lead through, the limit of Linux. A
// longer way is taken for a cycle.
const maxHops = 40

// place is where a name leads and whether a caller is kept from it.
type place struct {
	// name is the path as the caller spelled it.
	name string
	// resolved is the path without the links that name leads through.
	resolved string
	// restricted says that the policy marks the entry, or a link on the way to
	// it, or that it cannot be told which entry the name leads to.
	restricted bool
}

// join is the place of an entry of the folder at, when it is not a link.
func (at place) join(name string) place {
	return place{
		name:       path.Join(at.name, name),
		resolved:   path.Join(at.resolved, name),
		restricted: at.restricted,
	}
}

// resolve finds the place name leads to by looking at each of its components. An
// error says that one of them cannot be looked at, which refuses the operation:
// what is there may be restricted.
func (fsys *restrictFS) resolve(op types.OpType, name string) (place, error) {
	return fsys.resolveWith(op, name, walk{fsys: fsys})
}

// resolveWith is resolve by a walk of the caller's choice.
func (fsys *restrictFS) resolveWith(op types.OpType, name string, w walk) (place, error) {
	if fsys.policy.Restricted(name) {
		return place{name: name, resolved: name, restricted: true}, nil
	}
	resolved, restricted, err := w.from(pathutil.CwdPath, name)
	if err != nil {
		return place{}, opError(op, name, err)
	}

	return place{name: name, resolved: resolved, restricted: restricted}, nil
}

// marks reports whether the policy restricts at by either of its paths.
func (fsys *restrictFS) marks(at place) bool {
	return at.restricted || fsys.policy.Restricted(at.name) ||
		(at.resolved != at.name && fsys.policy.Restricted(at.resolved))
}

// walk follows one path through the links of the inner file system.
type walk struct {
	fsys *restrictFS
	// hops counts the links followed.
	hops int
	// keepLast stops at a link that is the last component instead of following
	// it, for an operation on the link itself.
	keepLast bool
}

// from follows rest from the folder dir, which is resolved already, and returns
// the path it leads to and whether that is restricted. A path that leads out of
// the file system or in a circle is restricted, and so is one that a link takes
// to where it cannot be looked at.
func (w *walk) from(dir, rest string) (resolved string, restricted bool, err error) {
	for rest != "" {
		var component string
		component, rest, _ = strings.Cut(rest, pathutil.UnixSeparator)
		switch component {
		case "", pathutil.CwdPath:
			continue
		case "..":
			if pathutil.IsCwd(dir) {
				return dir, true, nil
			}
			dir = path.Dir(dir)
			continue
		}
		current := path.Join(dir, component)
		if archive, ok := strings.CutSuffix(component, archiveDirExt); ok && w.fsys.IsMountedArchiveDir(current) {
			// The content is where the archive itself is, which may be a link.
			file := walk{fsys: w.fsys, hops: w.hops}
			resolved, restricted, err := file.from(dir, archive)
			if err != nil || restricted {
				return current, restricted, err
			}
			w.hops = file.hops
			current = resolved + archiveDirExt
		}
		info, err := w.fsys.inner.Lstat(current)
		if errors.Is(err, fs.ErrNotExist) {
			dir = path.Join(current, rest)
			if w.fsys.isMissingHostFile(dir) {
				return dir, true, nil
			}
			break
		}
		if err != nil {
			return w.stuck(current, err)
		}
		if target, ok := w.fsys.linkTarget(current, info.Mode()); ok {
			if w.keepLast && rest == "" {
				dir = current
				break
			}
			w.hops++
			relative, ok := relativeTarget(target)
			if !ok || w.hops > maxHops || w.fsys.policy.Restricted(current) {
				return current, true, nil
			}
			rest = relative + pathutil.UnixSeparator + rest
			continue
		}
		if listed, err := w.fsys.isListed(dir, component); err != nil {
			return w.stuck(current, err)
		} else if !listed {
			return current, true, nil
		}
		if w.fsys.isHostFile(current, info, w.fsys.files.identities) {
			return current, true, nil
		}
		dir = current
		if info.Mode().IsRegular() {
			// Nothing is below a file, which the operation reports itself.
			dir = path.Join(current, rest)
			break
		}
	}

	return dir, !fs.ValidPath(dir) || w.fsys.policy.Restricted(dir), nil
}

// stuck is the end of a walk at a path that cannot be looked at. Behind a link
// that is a refusal, because the link itself can still be described.
func (w *walk) stuck(current string, err error) (string, bool, error) {
	if w.hops > 0 {
		return current, true, nil
	}

	return current, false, err
}

// linkTarget returns where the entry at name with the given mode leads, when it
// is a link. Windows has links that report no link type, such as junctions, and
// only reading one tells it from the other irregular files. A link that cannot
// be read has no target.
func (fsys *restrictFS) linkTarget(name string, mode fs.FileMode) (target string, ok bool) {
	if mode&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
		return "", false
	}
	target, err := fsys.inner.ReadLink(name)
	if err != nil {
		return "", mode&fs.ModeSymlink != 0
	}

	return target, true
}

// relativeTarget spells the target of a link with slashes. It reports false for
// one that does not lead from the folder of the link, and for one with a
// backslash where that is no separator: the file system may be another
// machine's, and only that one knows which it is.
func relativeTarget(target string) (string, bool) {
	target = filepath.ToSlash(target)
	if target == "" || path.IsAbs(target) || filepath.VolumeName(target) != "" ||
		strings.Contains(target, pathutil.WindowsSeparator) {
		return "", false
	}

	return target, true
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
func (fsys *restrictFS) holdsRestricted(at place, identities func() []fs.FileInfo) (bool, error) {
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
		below := at.join(entry.Name())
		if fsys.marks(below) {
			return true, nil
		}
		if !entry.IsDir() {
			if held, err := fsys.isListedHostFile(below, entry, identities); err != nil || held {
				return held, err
			}
			continue
		}
		if held, err := fsys.holdsRestricted(below, identities); err != nil || held {
			return held, err
		}
	}

	return false, nil
}
