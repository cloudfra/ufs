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

package verifyfs

// What a [types.ReadFS] asks for beyond Open and Close. Only ReadFile returns
// content; the names and metadata are the inner file system's.

import (
	"io"
	"io/fs"
	"log/slog"
	"net/url"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/drivers/uri"
	"github.com/cloudfra/ufs/internal/fsutil"
	"github.com/cloudfra/ufs/internal/pathutil"
)

// ReadFile returns no content at all unless it is the expected one.
func (fsys *verifyFS) ReadFile(name string) ([]byte, error) {
	if err := pathutil.Validate(types.OpReadFile, name); err != nil {
		return nil, err
	}
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := f.Close(); err != nil {
			slog.Error("failed to close file", "path", name, "error", err)
		}
	}()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (fsys *verifyFS) ReadDir(name string) ([]fs.DirEntry, error) { return fsys.inner.ReadDir(name) }

func (fsys *verifyFS) ReadLink(name string) (string, error) { return fsys.inner.ReadLink(name) }

func (fsys *verifyFS) Stat(name string) (fs.FileInfo, error) { return fsys.inner.Stat(name) }

func (fsys *verifyFS) Lstat(name string) (fs.FileInfo, error) { return fsys.inner.Lstat(name) }

func (fsys *verifyFS) DeviceInfo() types.DeviceMap { return fsys.inner.DeviceInfo() }

// IsMountedArchiveDir is [types.MountedArchiveDirFS], which an inner file system
// without archives does not have.
func (fsys *verifyFS) IsMountedArchiveDir(name string) bool {
	inner, ok := fsys.inner.(types.MountedArchiveDirFS)
	return ok && inner.IsMountedArchiveDir(name)
}

// URI is the inner file system's, marked read-only. It does not carry what is
// expected of the files.
func (fsys *verifyFS) URI() (*url.URL, error) {
	u, err := fsys.inner.URI()
	if err != nil {
		return nil, err
	}
	return uri.AddParameter(u, "ufs.ro", "true")
}

func (fsys *verifyFS) String() string {
	return types.Description(map[string]any{
		"verifyFS": map[string]any{"inner": types.Nested(fsutil.String(fsys.inner))},
	})
}

// IsSame reports whether other holds the inner file system's data, since the
// wrapper stores none of its own, see [types.ComparableFS].
func (fsys *verifyFS) IsSame(other fs.FS) bool { return types.SameFS(fsys.inner, other) }

// InnerFS returns the wrapped file system, see [types.WrapperFS].
func (fsys *verifyFS) InnerFS() fs.FS { return fsys.inner }
