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

package core

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/common/buffile"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/notify"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

const (
	memFSPrefix = "memory:"
)

var (
	_ types.File       = (*memOpenFile)(nil)
	_ types.WriteFS    = (*memFS)(nil)
	_ types.OpenFileFS = (*memFS)(nil)
	_ types.ChtimesFS  = (*memFS)(nil)
	_ fs.GlobFS        = (*memFS)(nil)
	_ fs.ReadDirFile   = (*memDirFile)(nil)
	_ types.Watcher    = (*memFS)(nil)
)

func init() {
	ufs.Register(ufs.NewDriver("memory", newMemFS, isMemFSUri, 1, true, true))
}

// memNode holds the stored state for one file or directory.
type memNode struct {
	name    string // base name (path.Base of the full path key)
	content []byte
	mode    fs.FileMode
	modTime time.Time
	isDir   bool
}

func (n *memNode) size() int64 {
	if n.isDir {
		return osutil.EmptyDirSize
	}
	return int64(len(n.content))
}

func (n *memNode) info() fs.FileInfo {
	return types.NewFileInfo(n.name, n.size(), n.mode, n.modTime)
}

// memFS is an in-memory file system. All nodes are stored in a flat map keyed
// by their clean path without trailing slashes (e.g. "." for root, "a/b" for a
// nested file or directory).
type memFS struct {
	mu    sync.RWMutex
	name  string
	nodes map[string]*memNode
	// closed is claimed by Close. The node map stays in place after Close,
	// because an operation that checked closed just before may still be
	// using it: what it then sees is the last tree rather than a nil map that
	// a lookup would crash on or a write would panic on.
	closed atomic.Bool

	notifyBus *notify.Bus
}

// memDirFile is an open directory handle. It snapshots the directory entries at
// Open time so that paginated ReadDir calls are stable even if the filesystem is
// modified concurrently.
type memDirFile struct {
	path    string
	entries []fs.DirEntry
	offset  int
	mode    fs.FileMode
	modTime time.Time
}

func (d *memDirFile) Stat() (fs.FileInfo, error) {
	return types.NewFileInfo(path.Base(d.path), osutil.EmptyDirSize, d.mode, d.modTime), nil
}

func (d *memDirFile) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: string(types.OpRead), Path: d.path, Err: fmt.Errorf("is a directory")}
}

func (d *memDirFile) Close() error {
	return nil
}

func (d *memDirFile) ReadDir(n int) ([]fs.DirEntry, error) {
	if n <= 0 {
		batch := d.entries[d.offset:]
		d.offset = len(d.entries)
		return batch, nil
	}
	if d.offset >= len(d.entries) {
		return nil, io.EOF
	}
	end := d.offset + n
	if end > len(d.entries) {
		end = len(d.entries)
	}
	batch := d.entries[d.offset:end]
	d.offset = end
	return batch, nil
}

func (fsys *memFS) isClosed() bool {
	return fsys.closed.Load()
}

func (fsys *memFS) Open(name string) (fs.File, error) {
	if fsys.isClosed() {
		return nil, ufserrors.NewPathError(types.OpOpen, name, fs.ErrClosed)
	}
	if name == pathutil.CwdPath {
		return fsys.openDir(pathutil.CwdPath)
	}
	if err := pathutil.Validate(types.OpOpen, name); err != nil {
		return nil, err
	}

	// A rewrite of the name resets content and modTime on the node in place, so
	// the node found here is only readable while the lock is still held: the
	// handle is built with a copy taken inside the lock rather than with the
	// node's fields read after it is given back.
	fsys.mu.RLock()
	node, ok := fsys.nodes[name]
	if !ok {
		fsys.mu.RUnlock()
		return nil, ufserrors.NewPathError(types.OpOpen, name, fs.ErrNotExist)
	}
	if node.isDir {
		fsys.mu.RUnlock()
		return fsys.openDir(name)
	}
	file := &memNodeFile{
		fsys: fsys,
		File: buffile.NewMemFile(name, bytes.Clone(node.content), node.mode, node.modTime),
	}
	fsys.mu.RUnlock()
	return file, nil
}

func (fsys *memFS) openDir(name string) (*memDirFile, error) {
	entries, err := fsys.listDir(name)
	if err != nil {
		return nil, err
	}
	mode := fs.ModeDir | fs.ModePerm
	var modTime time.Time
	fsys.mu.RLock()
	if node, ok := fsys.nodes[name]; ok {
		mode = node.mode
		modTime = node.modTime
	}
	fsys.mu.RUnlock()
	return &memDirFile{
		path:    name,
		entries: entries,
		mode:    mode,
		modTime: modTime,
	}, nil
}

// listDir returns a sorted snapshot of the immediate children of dir.
func (fsys *memFS) listDir(dir string) ([]fs.DirEntry, error) {
	fsys.mu.RLock()
	defer fsys.mu.RUnlock()

	prefix := dir + "/"
	if dir == pathutil.CwdPath {
		prefix = ""
	}

	var entries []fs.DirEntry
	seen := make(map[string]struct{})
	for key, node := range fsys.nodes {
		if key == pathutil.CwdPath {
			continue
		}
		rest, ok := strings.CutPrefix(key, prefix)
		if !ok || strings.Contains(rest, "/") {
			continue
		}
		if _, exists := seen[rest]; exists {
			continue
		}
		seen[rest] = struct{}{}
		entries = append(entries, fs.FileInfoToDirEntry(node.info()))
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})
	return entries, nil
}

func (fsys *memFS) Close() error {
	if !fsys.closed.CompareAndSwap(false, true) {
		return nil
	}
	return fsys.notifyBus.Close()
}

// checkDirsLocked verifies that name and each of its ancestors, where they
// already exist, are directories, so that a later mutation cannot place a
// child under a regular file. name must be a valid, non-root path.
// fsys.mu must be held.
func (fsys *memFS) checkDirsLocked(name string) error {
	for i := 0; ; {
		j := strings.IndexByte(name[i:], '/')
		p := name
		if j >= 0 {
			p = name[:i+j]
		}
		if node, ok := fsys.nodes[p]; ok && !node.isDir {
			return fmt.Errorf("%q is not a directory: %w", p, fs.ErrExist)
		}
		if j < 0 {
			return nil
		}
		i += j + 1
	}
}

// ensureParentsLocked creates any missing ancestor directories for the given
// path. Must be called with fsys.mu held for writing.
func (fsys *memFS) ensureParentsLocked(name string, now time.Time) {
	dir := path.Dir(name)
	if dir == pathutil.CwdPath {
		return
	}
	parts := pathutil.Split(dir)
	accum := ""
	for i, part := range parts {
		if part == "" {
			continue
		}
		if i > 0 {
			accum += "/"
		}
		accum += part
		if _, ok := fsys.nodes[accum]; !ok {
			fsys.nodes[accum] = &memNode{
				name:    part,
				mode:    fs.ModeDir | fs.ModePerm,
				modTime: now,
				isDir:   true,
			}
		}
	}
}

func newMemFS(_ context.Context, name string) (types.WriteFS, error) {
	return MakeMemFS(name), nil
}

// MakeMemFS creates a memory FS without a context. (Deprecated; use NewDriver with newMemFS instead.)
func MakeMemFS(name string) types.WriteFS {
	return makeMemFS(name)
}

func makeMemFS(name string) *memFS {
	now := time.Now()
	return &memFS{
		name:      name,
		notifyBus: notify.New(),
		nodes: map[string]*memNode{
			pathutil.CwdPath: {
				name:    pathutil.CwdPath,
				mode:    fs.ModeDir | fs.ModePerm,
				modTime: now,
				isDir:   true,
			},
		},
	}
}

func isMemFSUri(name string) bool {
	return strings.HasPrefix(name, memFSPrefix)
}
