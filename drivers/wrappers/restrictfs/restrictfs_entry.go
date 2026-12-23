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
	"io/fs"
	"strings"
	"time"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// zeroValues describes a restricted entry: what it is called and what kind of
// entry it is, and nothing about its content or its owner.
func zeroValues(info fs.FileInfo) fs.FileInfo {
	return types.NewFileInfo(info.Name(), 0, info.Mode(), time.Time{})
}

// guardedEntry is an entry of a listing. It asks the policy when it is asked for
// its Info, so that a listing whose reader wants the names alone costs nothing
// more.
type guardedEntry struct {
	entry fs.DirEntry
	list  *listing
}

// listing is what the entries of one listing share.
type listing struct {
	fsys       *restrictFS
	dir        place
	identities func() []fs.FileInfo
}

func (e *guardedEntry) Name() string {
	return e.entry.Name()
}

func (e *guardedEntry) IsDir() bool {
	return e.entry.IsDir()
}

func (e *guardedEntry) Type() fs.FileMode {
	return e.entry.Type()
}

func (e *guardedEntry) Info() (fs.FileInfo, error) {
	info, err := e.entry.Info()
	if err != nil {
		return nil, err
	}
	restricted, err := e.list.restricts(e.entry, info)
	if err != nil {
		return nil, err
	}
	if restricted {
		return zeroValues(info), nil
	}

	return info, nil
}

// restricts is resolve for an entry of the listing, whose folder is resolved
// already, so only the entry itself is left to look at.
func (list *listing) restricts(entry fs.DirEntry, info fs.FileInfo) (bool, error) {
	at := list.dir.join(entry.Name())
	if list.fsys.marks(at) {
		return true, nil
	}
	isArchive := entry.IsDir() && strings.HasSuffix(entry.Name(), archiveDirExt)
	if entry.Type()&(fs.ModeSymlink|fs.ModeIrregular) == 0 && !isArchive {
		return list.fsys.isHostFile(at.resolved, info, list.identities), nil
	}
	w := walk{fsys: list.fsys}
	_, restricted, err := w.from(list.dir.resolved, entry.Name())

	return restricted, err
}

// guardEntries wraps the entries of dir. The slice is new because the inner file
// system may keep the one it returned.
func (fsys *restrictFS) guardEntries(dir place, entries []fs.DirEntry) []fs.DirEntry {
	if entries == nil {
		return nil
	}
	list := &listing{fsys: fsys, dir: dir, identities: fsys.listedIdentities()}
	wrapped := make([]guardedEntry, len(entries))
	guarded := make([]fs.DirEntry, len(entries))
	for i, entry := range entries {
		wrapped[i] = guardedEntry{entry: entry, list: list}
		guarded[i] = &wrapped[i]
	}

	return guarded
}

// folderHandle is the open handle of a folder.
type folderHandle interface {
	types.File
	fs.ReadDirFile
}

// guardedFolder is the handle of a folder whose listing is guarded.
type guardedFolder struct {
	folderHandle
	fsys *restrictFS
	dir  place
}

func (f *guardedFolder) ReadDir(count int) ([]fs.DirEntry, error) {
	entries, err := f.folderHandle.ReadDir(count)

	return f.fsys.guardEntries(f.dir, entries), err
}

// access is what a handle was opened for.
type access struct {
	// reads says that the handle can be read.
	reads bool
	// keeps says that opening it left the content of the file as it was.
	keeps bool
}

// guardHandle returns file, the handle opened at place, unless its content is
// restricted. The handle of a folder is guarded and that of a file is passed on
// as it is, with every capability it has. An error closes it.
func (fsys *restrictFS) guardHandle(at place, file fs.File, opened access) (types.File, error) {
	adapted := polyfills.ToFile(file)
	info, err := adapted.Stat()
	if err != nil {
		return nil, ufserrors.Join(err, adapted.Close())
	}
	if folder, ok := adapted.(folderHandle); ok && info.IsDir() {
		return &guardedFolder{folderHandle: folder, fsys: fsys, dir: at}, nil
	}
	if opened.keeps && fsys.scan.judges(info) {
		if err := fsys.refuseContent(types.OpOpen, at.name, adapted, opened.reads); err != nil {
			return nil, ufserrors.Join(err, adapted.Close())
		}
	}

	return adapted, nil
}
