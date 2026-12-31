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
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/archive"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// bufferMode selects how a file opened through a nestFS keeps the content that
// has to be buffered to make it seekable. The buffering itself lives in the
// polyfills package.
type bufferMode = polyfills.BufferMode

const (
	// archiveDirExt is the suffix of the virtual directory that holds the
	// content of an archive: a.zip is listed at a.zip.d.
	archiveDirExt = ".d"

	// archiveURIPrefix is put in front of the host path of an archive to open
	// it through the archive driver.
	archiveURIPrefix = "archive://"
)

// FSArgs holds optional parameters for constructing a nestFS.
type FSArgs struct {
	BufMode bufferMode
}

var (
	_ FS                        = (*nestFS)(nil)
	_ fs.GlobFS                 = (*nestFS)(nil)
	_ types.ExternalPathGetFS   = (*nestFS)(nil)
	_ types.ClosestParentFS     = (*nestFS)(nil)
	_ types.MountedArchiveDirFS = (*nestFS)(nil)
	_ types.DeviceInfoGet       = (*mountMap)(nil)
)

func getPotentialArchives(name string) []string {
	components := strings.Split(name, pathutil.UnixSeparator)
	potentials := []string{}
	for idx, component := range components {
		if strings.HasSuffix(component, archiveDirExt) {
			potentials = append(potentials, strings.Join(components[0:idx+1], pathutil.UnixSeparator))
		}
	}
	return potentials
}

type mountMap struct {
	mu       sync.RWMutex
	m        map[string]*nestFS
	baseName string
}

func (m *mountMap) DeviceInfo() types.DeviceMap {
	combined := types.DeviceMap{}
	m.mu.RLock()
	for mountPoint, fsys := range m.m {
		combined = combined.Combine(mountPoint, fsys.DeviceInfo())
	}
	m.mu.RUnlock()
	return combined
}

func (m *mountMap) put(name string, fsys *nestFS) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for mountPoint := range m.m {
		if _, ok := pathutil.RemovePrefix(mountPoint, name); ok {
			return ufserrors.NewPathError(types.OpMount, name, fmt.Errorf("mount %q conflicts with %q. You must change the order so that mounting is properly nested. mounts: %s, %+v", name, mountPoint, m.baseName, m.m))
		}
		if subName, ok := pathutil.RemovePrefix(name, mountPoint); ok {
			return ufserrors.NewPathError(types.OpMount, name, fmt.Errorf("mount %q is nested within %q. To correct, mount %q as %q within %q. mounts: %s, %+v", name, mountPoint, name, subName, mountPoint, m.baseName, m.m))
		}
	}
	m.m[path.Clean(name)] = fsys
	return nil
}

func (m *mountMap) getDirectoryList(name string) []string {
	name = path.Clean(name)
	m.mu.RLock()
	// If there's a mount that should handle the directory listing then we should defer to that.
	if _, ok := m.m[name]; ok {
		m.mu.RUnlock()
		return []string{}
	}
	dirSet := map[string]any{}
	for mountPath := range m.m {
		subPath, ok := pathutil.RemovePrefix(mountPath, name)
		if ok {
			dirSet[pathutil.Split(subPath)[0]] = nil
		}
	}
	m.mu.RUnlock()

	dirs := []string{}
	for dir := range dirSet {
		dirs = append(dirs, dir)
	}

	sort.Strings(dirs)
	return dirs
}

func (m *mountMap) getMatchesBySubPath(name string) map[string]*nestFS {
	name = path.Clean(name)
	m.mu.RLock()
	if fsys, ok := m.m[name]; ok {
		m.mu.RUnlock()
		return map[string]*nestFS{
			"": fsys,
		}
	}
	matches := map[string]*nestFS{}
	for mountPath, subFS := range m.m {
		subPath, ok := pathutil.RemovePrefix(mountPath, name)
		if ok {
			matches[subPath] = subFS
		}
	}
	m.mu.RUnlock()

	return matches
}

// mountsUnder returns the paths of the mounts at or below name.
func (m *mountMap) mountsUnder(name string) []string {
	name = path.Clean(name)
	var found []string
	m.mu.RLock()
	for mountPath := range m.m {
		if _, ok := pathutil.RemovePrefix(mountPath, name); ok {
			found = append(found, mountPath)
		}
	}
	m.mu.RUnlock()
	return found
}

func (m *mountMap) getMount(name string) *nestFS {
	name = path.Clean(name)
	m.mu.RLock()
	nFS, ok := m.m[name]
	m.mu.RUnlock()
	if !ok {
		return nil
	}
	return nFS
}

func (m *mountMap) getClosestMount(name string) (string, string, *nestFS, bool) {
	name = path.Clean(name)
	if pathutil.IsCwd(name) {
		return "", "", nil, false
	}
	targetMount := ""
	targetSubPath := ""
	var targetFS *nestFS
	m.mu.RLock()
	for mountPath, subFS := range m.m {
		subPath, ok := pathutil.RemovePrefix(name, mountPath)
		if ok && (len(targetMount) < len(mountPath) || targetMount == "") {
			targetMount = mountPath
			targetSubPath = subPath
			targetFS = subFS
		}
	}
	m.mu.RUnlock()

	return targetMount, targetSubPath, targetFS, targetFS != nil
}

// releaseAll releases every mount, holding the mount lock for the whole
// operation. See [mountMap.releaseAllNoLock] for what releasing a mount means.
func (m *mountMap) releaseAll() error {
	m.mu.Lock()
	err := m.releaseAllNoLock()
	m.mu.Unlock()
	return err
}

// releaseAllNoLock releases every mount; the caller must hold m.mu for writing.
//
// A mount that ufs opened for itself is closed and dropped from the map: ufs
// opened it to serve the paths inside it rather than to hold a file system the
// caller gave it, so closing it releases the handle it keeps on the file it was
// opened from, along with any local copy of that file. In practice such a mount
// is the content directory of an archive that nestFS mounts automatically, which
// is mounted again from the file that holds it on next access. A mount that the
// caller configured, whether it built the file system itself or gave a URI for
// ufs to open, is the caller's to keep: it stays mounted and releases the mounts
// below it, recursively.
//
// Every mount is attempted. The errors are joined into the result, and a mount
// that could not be released is left mounted, so that a later release or close
// can try again.
func (m *mountMap) releaseAllNoLock() error {
	var errs []error
	for name, nfs := range m.m {
		if nfs.closeOnRelease() {
			if closeErr := m.removeNoLock(name, nfs); closeErr != nil {
				errs = append(errs, closeErr)
			}
		} else {
			if releaseErr := nfs.Release(); releaseErr != nil {
				errs = append(errs, releaseErr)
			}
		}
	}
	return ufserrors.Join(errs...)
}

// remove closes the mount at name and drops it from the map. A name that is not
// mounted is not an error. If the mount cannot be closed it stays in the map, so
// that it can be closed again later.
func (m *mountMap) remove(name string) error {
	m.mu.Lock()
	var err error
	if nfs, ok := m.m[name]; ok {
		err = m.removeNoLock(name, nfs)
	}
	m.mu.Unlock()
	return err
}

// removeNoLock closes and drops a mount that the caller has already looked up;
// the caller must hold m.mu for writing. A mount that cannot be closed is left
// in the map.
func (m *mountMap) removeNoLock(name string, nfs *nestFS) error {
	if closeErr := nfs.Close(); closeErr != nil {
		return fmt.Errorf("failed to close mount %q, %w", name, closeErr)
	}
	delete(m.m, name)
	return nil
}

func (m *mountMap) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var errs []error
	if m.m != nil {
		for mountPath, nfs := range m.m {
			if err := nfs.Close(); err != nil {
				errs = append(errs, fmt.Errorf("cannot close mount %q, %w", mountPath, err))
			}
		}
		m.m = nil
	}
	return ufserrors.Join(errs...)
}

func makeMountMap(baseName string) *mountMap {
	return &mountMap{
		m:        map[string]*nestFS{},
		baseName: baseName,
	}
}

// nestFS is a wrapper for a base FS that supports automatic mounting of archives.
// This means that any archive can opened and read automatically. Archives are revealed via $filename.d name pattern.
type nestFS struct {
	// fsys is the base file system this nest wraps. It is set when the nest is
	// made and never changed afterwards, including by Close: every operation
	// reads it without a lock, so writing it is a data race against them and
	// leaves a closed file system that still answers as open for the moment
	// between the read and the use. Closedness lives in [nestFS.closed] instead.
	fsys   types.WriteFS
	ctx    context.Context
	mounts *mountMap
	args   FSArgs

	// inArchive is set on the mount of an archive's content, which cannot be
	// changed.
	inArchive bool

	// closed says Close has been called, after which this file system refuses
	// every operation that would work through fsys. Close claims it once, so
	// closing twice is not an error and only the first call lets go of the base
	// file system and the mounts. It stays atomic rather than a plain field
	// guarded by mu because [nestFS.closeOnRelease], [nestFS.Rename] and
	// [nestFS.CopyFile] read the flag of nests they take no lifetime lock for
	// at that moment: closeOnRelease answers for a mount from inside its
	// parent's mount map, and Rename and CopyFile read both nests' flags before
	// ordering their locks.
	closed atomic.Bool

	// mu is the lifetime guard that makes the closed check and the use of
	// fsys.fsys one decision rather than two: an operation holds it for
	// reading across that check and the call it makes into fsys.fsys, and
	// Close holds it for writing across the teardown, so Close cannot let go
	// of the base while an operation that already passed its check is still
	// using it. A read section holds nothing but direct calls into that one
	// nest's own base file system: never a nest-level method, which would
	// take a second lock here, and never a mount map lock. The only lock that
	// reaches outside a nest is Close's, which takes this mu before the mount
	// map's and so points down the mount tree; [nestFS.Rename] orders the
	// pair of read locks it takes by seq.
	mu sync.RWMutex

	// seq numbers this nest uniquely so that the two lifetime read locks one
	// Rename or CopyFile takes are always acquired in the same order; see
	// [nestFS.Rename].
	seq uint64

	// autoMounted is set on the content directory of an archive that nestFS
	// mounts automatically, which is a mount ufs opened for itself rather than
	// one the caller configured. ufs does not need such a mount to stay open
	// for the caller, so releasing lets go of it; see [nestFS.closeOnRelease].
	// A mount the caller configured, by handing over a file system or by giving
	// a URI, is not marked, so releasing keeps it.
	autoMounted bool
}

// mounted returns the mounts that a caller configured, which leaves out the
// archive content directories nestFS opens on its own.
func (m *mountMap) mounted() map[string]*nestFS {
	mounts := make(map[string]*nestFS, len(m.m))
	for mountPath, mount := range m.m {
		if isArchiveMountPath(mountPath) {
			continue
		}
		mounts[mountPath] = mount
	}
	return mounts
}

// statBase asks this nest's own base file system about name, holding the
// lifetime read lock across the closed check and the call. The unlocked check
// first is only a fast path that keeps an operation from queueing behind a
// teardown already under way; the check inside the lock is what decides.
func (fsys *nestFS) statBase(name string) (fs.FileInfo, error) {
	if fsys.closed.Load() {
		return nil, ufserrors.NewPathError(types.OpStat, name, fs.ErrClosed)
	}
	fsys.mu.RLock()
	if fsys.closed.Load() {
		fsys.mu.RUnlock()
		return nil, ufserrors.NewPathError(types.OpStat, name, fs.ErrClosed)
	}
	info, err := fs.Stat(fsys.fsys, name)
	fsys.mu.RUnlock()
	return info, err
}

func (fsys *nestFS) appendDirEntry(name string, entries []fs.DirEntry, err error) ([]fs.DirEntry, error) {
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	notExist := err != nil
	appendEntry := map[string]fs.DirEntry{}

	dirs := fsys.mounts.getDirectoryList(name)
	for _, dir := range dirs {
		if strings.HasSuffix(dir, archiveDirExt) && archive.IsMountablePath(strings.TrimSuffix(dir, archiveDirExt)) {
			archivePath := path.Join(name, strings.TrimSuffix(dir, archiveDirExt))
			if _, statErr := fsys.statBase(archivePath); errors.Is(statErr, fs.ErrNotExist) {
				if removeErr := fsys.mounts.remove(path.Join(name, dir)); removeErr != nil {
					slog.Warn("cannot unmount the content directory of a missing archive", "path", path.Join(name, dir), "error", removeErr)
				}
				continue
			}
		}
		appendEntry[dir] = types.NewDirEntry(dir)
	}

	if notExist && len(appendEntry) == 0 {
		// The directory is missing from the base file system and no mount
		// lives below it, so it does not exist here either.
		return nil, err
	}

	for _, entry := range entries {
		if archive.IsMountablePath(entry.Name()) {
			mountName := entry.Name() + ".d"
			appendEntry[mountName] = types.NewDirEntry(mountName)
		}
	}
	if len(appendEntry) == 0 {
		return entries, nil
	}
	for _, entry := range entries {
		delete(appendEntry, entry.Name())
	}

	// The base file system may hand out a slice that it keeps, as archives
	// do with their index, so the virtual entries go into a copy: appending
	// to and sorting the original would change the next listing.
	entries = slices.Grow(slices.Clone(entries), len(appendEntry))
	for _, entry := range appendEntry {
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, func(left fs.DirEntry, right fs.DirEntry) int {
		return strings.Compare(left.Name(), right.Name())
	})

	return entries, nil
}

// isMountParent reports whether a file system is mounted somewhere below
// name. Such a directory exists in this file system even when the base file
// system has no entry for it.
func (fsys *nestFS) isMountParent(name string) bool {
	return len(fsys.mounts.getDirectoryList(name)) > 0
}

func (fsys *nestFS) addMount(name string, mountedFS *nestFS) error {
	return fsys.mounts.put(name, mountedFS)
}

// addAutoMount mounts a file system that ufs opened for itself, which today
// means the content directory of an archive found in the tree. Releasing such a
// mount lets go of it; see [nestFS.autoMounted]. A mount the caller configures,
// from a file system it built or from a URI, is added with [nestFS.addMount]
// instead, so that releasing keeps it.
func (fsys *nestFS) addAutoMount(name string, mountedFS *nestFS) error {
	mountedFS.autoMounted = true
	return fsys.addMount(name, mountedFS)
}

func (fsys *nestFS) mountArchive(name string) (*nestFS, error) {
	if maybeFS := fsys.mounts.getMount(name + archiveDirExt); maybeFS != nil {
		return maybeFS, nil
	}
	ctx := fsys.ctx
	// A base file system that has a host path for the archive opens it by that
	// path, any other one through an open file.
	var absName string
	var onHost bool
	if hostFS, ok := fsys.fsys.(types.ExternalPathGetFS); ok {
		// The closed check and the call into the base file system are one
		// section under fsys.mu. The fsys.Open fallback below stays outside
		// any section: it is a nest-level operation that guards the base at
		// its own use site, and holding fsys.mu across it would deadlock
		// against this same nest's Close.
		fsys.mu.RLock()
		if fsys.closed.Load() {
			fsys.mu.RUnlock()
			return nil, ufserrors.NewPathError(types.OpMount, name, fs.ErrClosed)
		}
		hostPath, err := hostFS.ExternalPath(name)
		fsys.mu.RUnlock()
		if err == nil {
			absName = hostPath
			onHost = true
		}
	}
	var newFS types.WriteFS
	if onHost {
		var err error
		newFS, err = newBaseFS(ctx, archiveURIPrefix+absName)
		if err != nil {
			return nil, ufserrors.NewPathError(types.OpMount, name, err)
		}
	} else {
		f, err := fsys.Open(name)
		if err != nil {
			return nil, ufserrors.NewPathError(types.OpMount, name, err)
		}
		newFS, err = newBaseFSFromFile(ctx, archiveURIPrefix+name, f)
		if err != nil {
			return nil, ufserrors.Join(ufserrors.NewPathError(types.OpMount, name, err), f.Close())
		}
	}

	wrapped := makeNestFS(ctx, newFS)
	wrapped.inArchive = true
	if err := fsys.addAutoMount(name+archiveDirExt, wrapped); err != nil {
		return nil, err
	}
	return wrapped, nil
}

func (fsys *nestFS) getFSAndSubpath(name string) (*nestFS, string, error) {
	_, targetName, targetFS, ok := fsys.mounts.getClosestMount(name)
	if !ok {
		targetFS = fsys
		targetName = name
	}

	archiveDirNames := getPotentialArchives(targetName)
	for _, archiveDirName := range archiveDirNames {
		archiveName := strings.TrimSuffix(archiveDirName, archiveDirExt)
		info, err := targetFS.Stat(archiveName)
		if info != nil && err == nil {
			subPath, ok := pathutil.RemovePrefix(targetName, archiveDirName)
			if !ok {
				continue
			}
			subFS, err := targetFS.mountArchive(archiveName)
			if err != nil {
				return nil, "", ufserrors.NewPathError(types.OpMount, name, fmt.Errorf("cannot mount archive %s, %w", archiveName, err))
			}
			targetFS, targetName, err := subFS.getFSAndSubpath(subPath)
			if err != nil {
				return nil, "", ufserrors.NewPathError(types.OpMount, name, fmt.Errorf("cannot mount archive %s, %w", archiveName, err))
			}
			return targetFS, targetName, nil
		}
	}

	return targetFS, targetName, nil
}

// pathLevel is a nestFS that a path passes through and the path within it.
type pathLevel struct {
	fsys *nestFS
	name string
}

// pathLevels returns each nestFS that name passes through, from fsys to the one
// whose file system holds name. Unlike getFSAndSubpath it also descends into a
// nestFS mounted as a file system (as [FSBuilder.MountFS] allows), so the file
// system of the last level is not a nestFS and has no mounts or archive
// directories of its own.
func (fsys *nestFS) pathLevels(name string) ([]pathLevel, error) {
	levels := []pathLevel{{fsys, name}}
	for current := fsys; ; {
		next, subName, err := current.getFSAndSubpath(name)
		if err != nil {
			return nil, err
		}
		if next != current {
			levels = append(levels, pathLevel{next, subName})
		}
		inner, ok := next.fsys.(*nestFS)
		if !ok {
			return levels, nil
		}
		levels = append(levels, pathLevel{inner, subName})
		current, name = inner, subName
	}
}

// rewritePathError rewrites the path of an error that a file system mounted
// below name reported for subName, so that the error names the path the caller
// used instead of the path relative to that file system's root. It is the
// error counterpart of [mountPrefix], which does the same for watch events.
// Only an error that is an [*fs.PathError] by itself is rewritten: the message
// of a wrapped error may quote the path, and an absolute path names a place
// outside ufs, so neither is a mount-relative path. The replacement keeps Op
// and Err, so errors.Is and errors.As keep working.
func rewritePathError(err error, name, subName string) error {
	if err == nil {
		return nil
	}
	prefix := mountPrefix(name, subName)
	if prefix == "" {
		return err
	}
	pathErr, ok := err.(*fs.PathError)
	if !ok || path.IsAbs(pathErr.Path) {
		return err
	}
	return &fs.PathError{
		Op:   pathErr.Op,
		Path: path.Join(prefix, pathErr.Path),
		Err:  pathErr.Err,
	}
}

// Open is [fs.FS]: it hands out the file that a mount or the base file system
// holds for name.
func (fsys *nestFS) Open(name string) (fs.File, error) {
	if err := fsys.validPath(types.OpOpen, name); err != nil {
		return nil, err
	}

	// getFSAndSubpath deliberately runs outside any read section: it works
	// through nest-level methods (Stat, mountArchive) that guard the base at
	// their own use sites, so holding fsys.mu across it would put one nest's
	// lock inside itself and deadlock against this nest's Close.
	mountFS, subName, err := fsys.getFSAndSubpath(name)
	if err != nil {
		return nil, fsys.closedErr(types.OpOpen, name, err)
	}

	// The closed check and the call into the file system that holds name are
	// one critical section with respect to that nest's Close: the check is
	// only authoritative because Close cannot tear that file system down
	// until every read section using it has finished. mountFS may be fsys or
	// a mount below it; the lock is the one that nest's.
	mountFS.mu.RLock()
	if mountFS.closed.Load() {
		mountFS.mu.RUnlock()
		return nil, ufserrors.NewPathError(types.OpOpen, name, fs.ErrClosed)
	}
	f, err := mountFS.fsys.Open(subName)
	mountFS.mu.RUnlock()
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && mountFS.isMountParent(subName) {
			return makeReadDirFile(mountFS, subName), nil
		}
		return nil, mountFS.closedErr(types.OpOpen, name, rewritePathError(err, name, subName))
	}

	if rdf, ok := f.(fs.ReadDirFile); ok {
		info, statErr := f.Stat()
		if statErr == nil && info.IsDir() {
			return makeNestReadDirFile(mountFS, subName, rdf), nil
		}
	}

	file, err := polyfills.ToBufferedFile(f, true, mountFS.args.BufMode)
	if err != nil {
		return nil, mountFS.closedErr(types.OpOpen, name, err)
	}
	return file, nil
}

// closedErr answers the error an operation met once Close has let go of the base
// file system underneath it. A file system that has been closed cannot answer for
// its contents, so an error the base reports afterwards is a consequence of the
// close, not an answer about the name: it is reported as [fs.ErrClosed], which
// stays truthful whichever way the base itself failed.
//
// The lifetime lock keeps Close and a guarded use of the base in one critical
// section, so an operation working against this nest's own base is refused
// outright rather than reaching this translation. What still reaches here is an
// operation that no section could cover: one working through a handle that
// [nestFS.Open] returned before the close (its buffering then meets a closed
// base), and operations against a base someone else closed — a mount the caller
// still holds and closes on its own, or a base file system wrapped by a second
// nest whose Close ran first.
//
// A closed flag cannot itself be compared with the error a file system returns,
// so the flag is read here as a reason to prefer [fs.ErrClosed] over whatever the
// base reported; the base's own error is kept in the chain with [errors.Is] still
// matching it. Operations that arrive before a guarded use are refused by
// [nestFS.validPath] or by the check inside the section instead; this answers the
// ones that were already in the middle.
func (fsys *nestFS) closedErr(op types.OpType, name string, err error) error {
	if err == nil || !fsys.closed.Load() {
		return err
	}
	return ufserrors.NewPathError(op, name, fs.ErrClosed)
}

// Close closes the base file system and every mount below it. Closing twice is
// not an error: only the first call lets go of them. Afterwards this file system
// reports [fs.ErrClosed] for every operation, and a caller that races Close sees
// either the result of the operation or an error matching [fs.ErrClosed].
//
// The teardown runs under fsys.mu for writing, and every operation that uses
// fsys.fsys re-checks closed inside a read section that covers the use, so after
// the compare-and-swap Close cannot reach the teardown until every operation
// that already passed its check has finished its use, and an operation that
// starts later takes the read lock either before or after the teardown and sees
// closed and is refused in both cases. There is no schedule on which an
// operation decides the file system is open and then works through a base Close
// has released. Readers stay concurrent with each other and only Close waits;
// Close itself stays synchronous and returns what the base and the mounts
// report.
func (fsys *nestFS) Close() error {
	if !fsys.closed.CompareAndSwap(false, true) {
		return nil
	}
	fsys.mu.Lock()
	mountErr := fsys.mounts.Close()

	var baseErr error
	if err := fsys.fsys.Close(); err != nil {
		baseErr = fmt.Errorf("cannot close file system %q, %w", fsys.fsys, err)
	}
	fsys.mu.Unlock()
	return ufserrors.Join(mountErr, baseErr)
}

// closeOnRelease reports whether releasing means closing fsys outright rather
// than keeping it and releasing only what it holds. It is true for a mount that
// ufs opened for itself that holds a file another application can use: closing
// it releases the handle it keeps on the file it was opened from, along with any
// local copy of that file. In practice such a mount is an archive.
//
// It is false for a mount the caller configured, which is the caller's to keep
// open, and for a mount that is not backed by a file at all: releasing it would
// let go of nothing, and closing it would throw its content away.
func (fsys *nestFS) closeOnRelease() bool {
	// The closed check runs without a lock: closeOnRelease is reached through
	// releaseAllNoLock and removeNoLock, which hold their own nest's mount-map
	// lock and never this nest's mu, so the unlocked read stays a fast path
	// and the section below makes the decision about fsys.fsys.
	if !fsys.autoMounted || fsys.closed.Load() {
		return false
	}
	// holdsNoFile works through fsys.fsys, so the closed check and the read
	// of the device information are one section under fsys.mu. The callers
	// hold a mount-map lock above a different nest, never this nest's mu, so
	// this section cannot turn against Close's mu-then-mount-map order.
	fsys.mu.RLock()
	if fsys.closed.Load() {
		fsys.mu.RUnlock()
		return false
	}
	noFile := holdsNoFile(fsys.fsys)
	fsys.mu.RUnlock()
	return !noFile
}

// holdsNoFile reports whether fsys is backed by memory or by nothing at all, so
// that it keeps no file handle and holds no local copy of a remote file. A file
// system that does not name its device is taken to be backed by a file.
func holdsNoFile(fsys types.WriteFS) bool {
	info, ok := fsys.DeviceInfo()["."]
	if !ok {
		info = types.DefaultDeviceInfo
	}
	switch info.DeviceType() {
	case "memory", "null":
		return true
	}
	return false
}

// isArchiveMountPath reports whether the mount path mountPath is where nestFS
// mounts an archive, rather than a mount from the URI.
func isArchiveMountPath(mountPath string) bool {
	archiveName, ok := strings.CutSuffix(mountPath, archiveDirExt)
	return ok && archive.IsMountablePath(archiveName)
}

// onLeaf runs call on the file system that holds name, with name as that file
// system sees it, inside the read section that keeps the call apart from that
// nest's Close, and puts the nest's path back into a *fs.PathError it returns.
// It is the shape of every pass-through of an optional interface that acts on
// one name.
func (fsys *nestFS) onLeaf(op types.OpType, name string, call func(leaf types.WriteFS, subName string) error) error {
	if err := fsys.validPath(op, name); err != nil {
		return err
	}
	mountFS, subName, err := fsys.getFSAndSubpath(name)
	if err != nil {
		return err
	}
	mountFS.mu.RLock()
	if mountFS.closed.Load() {
		mountFS.mu.RUnlock()
		return ufserrors.NewPathError(op, name, fs.ErrClosed)
	}
	err = call(mountFS.fsys, subName)
	mountFS.mu.RUnlock()
	return rewritePathError(err, name, subName)
}

func (fsys *nestFS) validPath(op types.OpType, name string) error {
	if err := pathutil.Validate(op, name); err != nil {
		return err
	}
	// Fast path only: an operation that gets past this check is not yet
	// cleared to work through fsys.fsys, because Close may be about to take
	// the lifetime lock. The authoritative check sits at each use site,
	// inside the read section that covers the call into that file system;
	// see [nestFS.Open].
	if fsys.closed.Load() {
		return ufserrors.NewPathError(op, name, fs.ErrClosed)
	}
	return nil
}

// NewNestFS returns a nested file system described by the URI name.
func NewNestFS(ctx context.Context, name string) (FS, error) {
	return newNestFS(ctx, name)
}

// WrapNestFS wraps fsys in a nested file system with no additional mounts.
func WrapNestFS(ctx context.Context, fsys types.WriteFS) FS {
	return makeNestFS(ctx, fsys)
}

func newNestFS(ctx context.Context, name string) (FS, error) {
	fsys, err := newBaseFS(ctx, name)
	if err != nil {
		return nil, err
	}
	return makeNestFS(ctx, fsys), nil
}

// nestSeq numbers nestFS instances so that the two lifetime read locks one
// Rename takes can always be acquired in one fixed order; see [nestFS.Rename].
var nestSeq atomic.Uint64

func makeNestFS(ctx context.Context, fsys types.WriteFS, args ...FSArgs) *nestFS {
	var a FSArgs
	if len(args) > 0 {
		a = args[0]
	}
	return &nestFS{
		fsys:   fsys,
		ctx:    ctx,
		mounts: makeMountMap(fsys.String()),
		args:   a,
		seq:    nestSeq.Add(1),
	}
}

var _ fs.ReadDirFile = (*readDirFile)(nil)

// readDirFile stands in for a directory that holds a mount but that the file
// system below cannot report at all: its listing comes from the mounts alone.
type readDirFile struct {
	fsys types.ReadFS
	name string
}

func (rdf *readDirFile) Stat() (fs.FileInfo, error) {
	return fs.Stat(rdf.fsys, rdf.name)
}

func (rdf *readDirFile) Read(_ []byte) (int, error) {
	return 0, &fs.PathError{Op: string(types.OpRead), Path: rdf.name, Err: errors.New("is a directory")}
}

func (rdf *readDirFile) Close() error {
	return nil
}

// ReadDir lists through the nest that made this handle: every file system
// this package puts in fsys is a nestFS, so the listing reaches the base
// only through that nest's ReadDir, which guards the base at its own use
// site. The handle holds no direct reference to a base file system.
func (rdf *readDirFile) ReadDir(_ int) ([]fs.DirEntry, error) {
	return rdf.fsys.ReadDir(rdf.name)
}

func makeReadDirFile(fsys types.ReadFS, name string) *readDirFile {
	return &readDirFile{
		fsys: fsys,
		name: name,
	}
}

type nestReadDirFile struct {
	fsys *nestFS
	name string
	rdf  fs.ReadDirFile
}

func (rdf *nestReadDirFile) Stat() (fs.FileInfo, error) {
	return rdf.rdf.Stat()
}

func (rdf *nestReadDirFile) Read(p []byte) (int, error) {
	return rdf.rdf.Read(p)
}

func (rdf *nestReadDirFile) Close() error {
	return rdf.rdf.Close()
}

func (rdf *nestReadDirFile) ReadDir(n int) ([]fs.DirEntry, error) {
	entries, err := rdf.rdf.ReadDir(n)
	return rdf.fsys.appendDirEntry(rdf.name, entries, err)
}

func makeNestReadDirFile(fsys *nestFS, name string, rdf fs.ReadDirFile) *nestReadDirFile {
	return &nestReadDirFile{
		fsys: fsys,
		name: name,
		rdf:  rdf,
	}
}
