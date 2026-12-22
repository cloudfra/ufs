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

// Package readonlyfs provides the "readOnly" file system decorator, which
// rejects every write to the file system it wraps and reports its files and
// directories without write permission bits. Importing the package registers the
// decorator.
//
// The implementation is split by the interface each method belongs to, one file
// per interface: this one holds the decorator registration, the file-system
// value, what [types.SimpleFS] asks of it, and the mode masking and refusals
// the siblings share, and the siblings named readonlyfs_<interface>.go hold the
// rest.
package readonlyfs

import (
	"context"
	"io/fs"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"gopkg.in/yaml.v3"
)

var (
	_ types.FS        = (*readOnlyFS)(nil)
	_ types.WrapperFS = (*readOnlyFS)(nil)
)

const (
	optionName = "readOnly"
)

// writableModeBits are the permission bits a read-only file system must never
// report, because its own write operations always fail.
const writableModeBits fs.FileMode = 0o222

// Options configures the readOnly decorator. In a mount spec it is written
// either as a bare bool or as a mapping:
//
//	options:
//	  - readOnly: true
//
//	options:
//	  - readOnly:
//	      enabled: true
type Options struct {
	// Enabled makes the file system read-only.
	Enabled bool `yaml:"enabled"`
}

// UnmarshalYAML accepts both the bare bool and the mapping form of [Options].
func (o *Options) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		return node.Decode(&o.Enabled)
	}
	type plain Options
	return node.Decode((*plain)(o))
}

// MarshalYAML writes [Options] in its bare bool form.
func (o Options) MarshalYAML() (any, error) {
	return o.Enabled, nil
}

func init() {
	ufs.RegisterDecorator(ufs.NewDecorator(optionName, wrap))
}

func wrap(_ context.Context, inner types.WriteFS, opts Options) (types.WriteFS, error) {
	if !opts.Enabled {
		return inner, nil
	}
	return New(inner), nil
}

// readOnlyFS wraps a [ReadFS] and satisfies [FS] by returning
// [fs.ErrPermission] for all write operations.
type readOnlyFS struct {
	types.ReadFS
}

// New wraps inner as an [types.WriteFS] whose write operations (Create, MkdirAll,
// Remove, RemoveAll, Rename) always return [fs.ErrPermission], as does an OpenFile
// given a flag that writes, creates or truncates, and whose Stat, Lstat, ReadDir,
// Open and OpenFile results never report write permission bits, so an emulator
// such as a FUSE server does not advertise the files as writable. Every other read
// operation delegates to inner unchanged. The optional interfaces that write
// (Chmod, Chown, Lchown, Chtimes, Symlink, Link, Mkdir, CopyFile, WriteFile)
// are refused the same way, and Watch is passed through when inner watches.
func New(inner types.ReadFS) types.WriteFS {
	fsys := &readOnlyFS{
		ReadFS: inner,
	}
	if w, ok := inner.(types.Watcher); ok {
		return &watchReadOnlyFS{readOnlyFS: fsys, watcher: w}
	}
	return fsys
}

// Open returns a handle whose Stat mode is masked, keeping whatever interfaces
// the wrapped handle already satisfied.
func (fsys *readOnlyFS) Open(name string) (fs.File, error) {
	f, err := fsys.ReadFS.Open(name)
	if err != nil {
		return nil, err
	}
	return maskFileMode(f), nil
}

func maskFileInfo(info fs.FileInfo, err error) (fs.FileInfo, error) {
	if err != nil {
		return nil, err
	}
	return &readOnlyFileInfo{FileInfo: info}, nil
}

func maskDirEntries(entries []fs.DirEntry, err error) ([]fs.DirEntry, error) {
	if err != nil {
		return nil, err
	}
	masked := make([]fs.DirEntry, len(entries))
	for i, entry := range entries {
		masked[i] = &readOnlyDirEntry{DirEntry: entry}
	}
	return masked, nil
}

// readOnlyFileInfo reports the wrapped info's mode without its write bits. Sys
// and Size are the wrapped values: Sys is the wrapped file system's own metadata,
// whose layout only that file system understands.
type readOnlyFileInfo struct {
	fs.FileInfo
}

func (info *readOnlyFileInfo) Mode() fs.FileMode {
	return info.FileInfo.Mode() &^ writableModeBits
}

// readOnlyDirEntry masks the mode of its Info result. Type needs no override
// because it reports only the type bits, never permission bits.
type readOnlyDirEntry struct {
	fs.DirEntry
}

func (entry *readOnlyDirEntry) Info() (fs.FileInfo, error) {
	return maskFileInfo(entry.DirEntry.Info())
}

// readDirTypesFile is a handle that is both a [types.File] and a directory.
type readDirTypesFile interface {
	types.File
	fs.ReadDirFile
}

// maskFileMode hides the write bits reported by a handle's Stat and masks the
// modes of the entries of a directory handle. The handle is adapted with
// [polyfills.ToFile] first, because it never drops a capability: io.ReaderAt and
// io.Seeker are how the FUSE and ProjFS hosts serve a read at an offset, and
// fs.ReadDirFile is how nestFS recognizes a mounted directory. A handle that is
// already a [types.File] is returned by ToFile unchanged, so the usual case costs
// one wrapper. Masking is idempotent, so a handle that already reports no write
// bits is wrapped only to report the same mode.
func maskFileMode(f fs.File) types.File {
	adapted := polyfills.ToFile(f)
	if dir, ok := adapted.(readDirTypesFile); ok {
		return &readOnlyReadDirFile{readDirTypesFile: dir}
	}
	return &readOnlyFile{File: adapted}
}

type readOnlyFile struct {
	types.File
}

func (f *readOnlyFile) Stat() (fs.FileInfo, error) {
	return maskFileInfo(f.File.Stat())
}

type readOnlyReadDirFile struct {
	readDirTypesFile
}

func (f *readOnlyReadDirFile) Stat() (fs.FileInfo, error) {
	return maskFileInfo(f.readDirTypesFile.Stat())
}

func (f *readOnlyReadDirFile) ReadDir(count int) ([]fs.DirEntry, error) {
	return maskDirEntries(f.readDirTypesFile.ReadDir(count))
}

// refuse validates name as op does and refuses the operation.
func refuse(op types.OpType, name string) error {
	if err := pathutil.Validate(op, name); err != nil {
		return err
	}
	return ufserrors.NewPathError(op, name, fs.ErrPermission)
}

// refuseLink is refuse for an operation on two names, which reports an
// *os.LinkError.
func refuseLink(op types.OpType, oldname string, newname string) error {
	if err := pathutil.ValidateNamePair(op, oldname, newname); err != nil {
		return err
	}
	return ufserrors.NewLinkError(op, oldname, newname, fs.ErrPermission)
}
