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

// CopyFile is [types.CopyFileFS]: the native copy within one mounted file
// system, a streamed one across two, with the mounts and archive content that
// neither name belongs to held apart from both.

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/archive"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"github.com/cloudfra/ufs/ops"
)

var _ types.CopyFileFS = (*nestFS)(nil)

// CopyFile copies the file at srcPath to dstPath. Paths are resolved through
// nested mounts the way [nestFS.Rename] resolves them: within one mounted file
// system the copy is made there, so a back end that can copy without moving the
// bytes keeps that, and between two the content is read from one and written
// into the other.
//
// It reports the errors [types.CopyFileFS] describes. It fails with
// [fs.ErrPermission] when srcPath is only a directory because a mount is below
// it, and with [fs.ErrExist] when dstPath is only a directory for the same
// reason or is an archive whose content directory (dstPath plus ".d") already
// exists, which the copy would hide. The content directory a mounted archive
// adds below an archive file does not hide the archive file itself, so a copy
// may read an archive while its content is mounted; a dstPath inside that
// content is refused with [fs.ErrPermission], because it cannot be written. An
// archive mount left over by a copy onto its archive file is unmounted, so that
// the new content is mounted when next opened.
func (fsys *nestFS) CopyFile(srcPath, dstPath string) error {
	for _, name := range []string{srcPath, dstPath} {
		if err := fsys.validPath(types.OpCopy, name); err != nil {
			return err
		}
	}
	linkErr := func(err error) error {
		return ufserrors.NewLinkError(types.OpCopy, srcPath, dstPath, err)
	}

	src, err := fsys.pathLevels(srcPath)
	if err != nil {
		return linkErr(err)
	}
	dst, err := fsys.pathLevels(dstPath)
	if err != nil {
		return linkErr(err)
	}
	srcLeaf, dstLeaf := src[len(src)-1], dst[len(dst)-1]
	srcNest, dstNest := srcLeaf.fsys, dstLeaf.fsys
	if srcNest.closed.Load() || dstNest.closed.Load() {
		// Fast path only, as in [nestFS.Rename]: the checks that decide sit
		// with the copy calls at the bottom of this function.
		return linkErr(fs.ErrClosed)
	}
	if pathutil.IsCwd(srcLeaf.name) || pathutil.IsCwd(dstLeaf.name) {
		// srcPath or dstPath is the root of a mount, which is a directory.
		return linkErr(fs.ErrPermission)
	}
	if dstNest.inArchive {
		return linkErr(fmt.Errorf("archive content cannot be changed, %w", fs.ErrPermission))
	}

	var unmount []pathLevel
	for _, level := range src {
		for _, mountPath := range level.fsys.mounts.mountsUnder(level.name) {
			// The content directory of a mounted archive is not in the way:
			// the copy reads the archive file and does not replace it, so that
			// content stays mounted.
			if !isArchiveMountPath(mountPath) {
				// srcPath is a directory here because a mount is below it, so
				// the file that the mount hides is not the one the caller named.
				return linkErr(fmt.Errorf("%q is mounted, %w", mountPath, fs.ErrPermission))
			}
		}
	}
	for _, level := range dst {
		for _, mountPath := range level.fsys.mounts.mountsUnder(level.name) {
			if !isArchiveMountPath(mountPath) {
				// dstPath is a directory here because a mount is below it,
				// which the file system that holds it does not know about.
				return linkErr(fmt.Errorf("%q is mounted, %w", mountPath, fs.ErrExist))
			}
		}
		if level.fsys.mounts.getMount(level.name+archiveDirExt) != nil {
			// The copy replaces the archive file whose content is mounted at
			// level.name plus archiveDirExt, so that mount must be mounted again.
			unmount = append(unmount, pathLevel{level.fsys, level.name + archiveDirExt})
		}
	}
	if archive.IsMountablePath(dstLeaf.name) {
		contentDir := dstLeaf.name + archiveDirExt
		// The closed check and the lookup in the destination's file system are
		// one critical section with respect to that nest's Close.
		dstNest.mu.RLock()
		if dstNest.closed.Load() {
			dstNest.mu.RUnlock()
			return linkErr(fs.ErrClosed)
		}
		_, statErr := dstNest.fsys.Lstat(contentDir)
		dstNest.mu.RUnlock()
		if statErr == nil {
			return linkErr(fmt.Errorf("%q would be hidden by the archive, %w", contentDir, fs.ErrExist))
		} else if !errors.Is(statErr, fs.ErrNotExist) {
			return linkErr(statErr)
		}
	}

	// A copy stays native only when one mounted file system holds both names,
	// which is the case one nest answers for. Two nests that wrap one base
	// stream the content instead, as they do for any other pair: their file
	// systems are only compared by identity where a wrapper of the kind the
	// nest hands out cannot be compared, so the nest itself is the test.
	if srcNest == dstNest {
		// The copy works through the file system srcNest wraps, so srcNest's
		// lifetime lock is the barrier, as it is for [nestFS.Rename].
		srcNest.mu.RLock()
		if srcNest.closed.Load() {
			srcNest.mu.RUnlock()
			return linkErr(fs.ErrClosed)
		}
		err = polyfills.CopyFile(srcNest.fsys, srcLeaf.name, dstLeaf.name)
		srcNest.mu.RUnlock()
	} else {
		// The copy reads from both nests' file systems, so both lifetime locks
		// are held at once, taken in one fixed order: seq, as for
		// [nestFS.Rename].
		first, second := srcNest, dstNest
		if second.seq < first.seq {
			first, second = second, first
		}
		first.mu.RLock()
		second.mu.RLock()
		if first.closed.Load() || second.closed.Load() {
			second.mu.RUnlock()
			first.mu.RUnlock()
			return linkErr(fs.ErrClosed)
		}
		err = copyFileBetweenMounts(srcNest.fsys, srcLeaf.name, dstNest.fsys, dstLeaf.name)
		second.mu.RUnlock()
		first.mu.RUnlock()
	}
	if err != nil {
		return linkErr(err)
	}
	for _, mount := range unmount {
		// The copy itself succeeded, so a mount that cannot be closed here is
		// left for a later close rather than reported as a failed copy.
		if removeErr := mount.fsys.mounts.remove(mount.name); removeErr != nil {
			slog.Warn("cannot unmount after copy", "path", mount.name, "error", removeErr)
		}
	}
	return nil
}

// copyFileBetweenMounts copies the file srcName in srcFS to dstName in dstFS,
// two different mounted file systems. [ops.Copy] would create the destination,
// so a name that is already taken is refused here first.
func copyFileBetweenMounts(srcFS fs.FS, srcName string, dstFS types.WriteFS, dstName string) error {
	if _, err := dstFS.Lstat(dstName); err == nil {
		return ufserrors.NewPathError(types.OpCopy, dstName, fs.ErrExist)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return ops.Copy(srcFS, srcName, dstFS, dstName)
}
