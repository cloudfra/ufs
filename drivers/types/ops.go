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

package types

import (
	"io/fs"

	"github.com/cloudfra/ufs/internal/ufserrors"
)

// OpType names the operation a file-system error is about. It is the vocabulary
// of the Op field of an [fs.PathError] and an [os.LinkError], so a driver
// reports the name its interface documents and a caller matches one without
// retyping a literal. The spelling of each value is part of that interface's
// contract: it is fixed once published, and is named after the operation
// rather than the Go method when the two differ. [fs.PathError] declares Op as
// a plain string, so a constant is converted where it fills the field. The
// type itself belongs to the error helpers that take it, and is reached
// through them.
type OpType = ufserrors.OpType

const (
	// OpOpen names Open. The OpenFile polyfill reports its path errors here
	// too; a file system with an OpenFile of its own says "openfile" instead,
	// so that the two handles are told apart in one report.
	OpOpen OpType = "open"
	// OpOpenFile names OpenFile.
	OpOpenFile OpType = "openfile"
	// OpStat names Stat.
	OpStat OpType = "stat"
	// OpLstat names Lstat.
	OpLstat OpType = "lstat"
	// OpReadDir names ReadDir.
	OpReadDir OpType = "readdir"
	// OpReadDirEntry names ReadDirEntry, the handle-level sibling of ReadDir.
	OpReadDirEntry OpType = "readdirent"
	// OpReadFile names ReadFile.
	OpReadFile OpType = "readfile"
	// OpReadLink names ReadLink.
	OpReadLink OpType = "readlink"
	// OpGlob names Glob.
	OpGlob OpType = "glob"
	// OpClosestParent names ClosestParent.
	OpClosestParent OpType = "closestparent"
	// OpExternalPath names ExternalPath.
	OpExternalPath OpType = "externalPath"
	// OpForEachFilename names ForEachFilename, the walk that reports the paths of
	// the files below a directory one at a time. The listings it walks are still
	// reported under [OpReadDir], where they come from.
	OpForEachFilename OpType = "foreachfilename"
	// OpForEachFileInfo names ForEachFileInfo, the walk that reports the files
	// below a directory one at a time with their [fs.FileInfo].
	OpForEachFileInfo OpType = "foreachfileinfo"
)

const (
	// OpCreate names CreateFile.
	OpCreate OpType = "create"
	// OpCreateFile names an operation refused because a file system is not a
	// [CreateFileFS]; the failure is about the interface, so it is spelled
	// apart from the "create" of a CreateFile that was attempted and failed.
	OpCreateFile OpType = "createfile"
	// OpCreateStaged names CreateStaged.
	OpCreateStaged OpType = "createstaged"
	// OpBatchCreate names BatchCreate.
	OpBatchCreate OpType = "batchcreate"
	// OpMkdir names Mkdir, and MkdirAll's path errors too: a caller that needs
	// the two told apart asks for the interface it wants.
	OpMkdir OpType = "mkdir"
	// OpMkdirAll names an operation refused because a file system is not a
	// [MkdirAllFS], where the single-level Mkdir cannot build the parents.
	OpMkdirAll OpType = "mkdirall"
	// OpRemove names Remove.
	OpRemove OpType = "remove"
	// OpRemoveAll names RemoveAll.
	OpRemoveAll OpType = "removeall"
	// OpRename names Rename.
	OpRename OpType = "rename"
	// OpCopy names CopyFile.
	OpCopy OpType = "copy"
	// OpWriteFile names WriteFile.
	OpWriteFile OpType = "writefile"
	// OpChmod names Chmod.
	OpChmod OpType = "chmod"
	// OpChown names Chown.
	OpChown OpType = "chown"
	// OpLchown names Lchown.
	OpLchown OpType = "lchown"
	// OpChtimes names Chtimes.
	OpChtimes OpType = "chtimes"
	// OpSymlink names Symlink.
	OpSymlink OpType = "symlink"
	// OpLink names Link.
	OpLink OpType = "link"
	// OpWatch names Watch.
	OpWatch OpType = "watch"
)

const (
	// OpRead names Read on an open file.
	OpRead OpType = "read"
	// OpReadAt names ReadAt on an open file.
	OpReadAt OpType = "readat"
	// OpWrite names Write on an open file.
	OpWrite OpType = "write"
	// OpSeek names Seek on an open file.
	OpSeek OpType = "seek"
	// OpTruncate names Truncate on an open file.
	OpTruncate OpType = "truncate"
	// OpSync names Sync on an open file.
	OpSync OpType = "sync"
	// OpClose names Close on an open file.
	OpClose OpType = "close"
)

const (
	// OpMount names mounting a file system into a nest, where the path is a
	// mount point rather than a file.
	OpMount OpType = "mount"
	// OpInit names bringing up the connection behind a remote file system,
	// reported against the name that was asked for first.
	OpInit OpType = "init"
)

// ListFilenames is an optional interface that a file system may implement to
// return all file paths under a directory without building an intermediate
// [fs.FileInfo] slice, reducing memory usage for large trees. ops.ListFiles
// uses this interface when available. It must report every file the file system
// also lists through [fs.ReadDirFS], and as for [ForEachFilenameIter] a file
// system whose listings come from ReadDir gains nothing by implementing it.
type ListFilenames interface {
	// ListFilenames returns the paths of all files (not directories) under dir,
	// in unspecified order, with reduced allocations.
	ListFilenames(string) ([]string, error)
}

// ForEachFileInfoIter is an optional interface for streaming [fs.FileInfo]
// values without building a full slice. ops.ForEachFileInfo uses this when the
// file system implements it. The file system must report every file it also
// lists through [fs.ReadDirFS], and a file system whose listings come from
// ReadDir gains nothing by implementing it: the fallback streams the same
// entries without building a slice.
type ForEachFileInfoIter interface {
	// ForEachFileInfo calls f for each file (not directory) under dir. If f
	// returns a non-nil error the walk stops and that error is returned. The
	// names stay paths of this file system, so they keep dir as their prefix.
	ForEachFileInfo(dir string, f func(fs.FileInfo) error) error
}

// ForEachFilenameIter is an optional interface for streaming file names without
// building a full slice. ops.ForEachFilename uses this when the file system
// implements it. As for [ForEachFileInfoIter], the walk must cover everything
// the file system lists through [fs.ReadDirFS].
type ForEachFilenameIter interface {
	// ForEachFilename calls f for each file path (not directory) under dir. If f
	// returns a non-nil error the walk stops and that error is returned. The
	// names stay paths of this file system, so they keep dir as their prefix.
	ForEachFilename(dir string, f func(string) error) error
}
