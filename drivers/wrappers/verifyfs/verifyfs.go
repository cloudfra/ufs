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

// Package verifyfs wraps a file system so that a file read through it is the
// expected one: it has a known checksum, a size below a limit, or both. It is for
// content from a place that is not trusted, such as a download.
//
// The verdict comes at the end of the file. A reader is given the content as it
// arrives, and then an error in place of [io.EOF] when it is not the expected
// one, so what was read before is not to be used until [io.EOF] is there. To keep
// a copy only if it is verified, write it through the wholefs wrapper, which
// drops a file whose copy failed:
//
//	src, err := verifyfs.New(downloads, verifyfs.Options{
//		MaxSize:   100 << 20,
//		Checksums: map[string]string{"app.zip": "sha256:9f86d0..."},
//	})
//	if err != nil {
//		return err
//	}
//	dst := wholefs.New(releases, wholefs.Options{Sync: true})
//	return ops.Copy(src, "app.zip", dst, "app.zip")
//
// The implementation is split by the interface each method belongs to, one file
// per interface: this one holds the value and what [types.SimpleFS] asks of it,
// the siblings named verifyfs_<interface>.go hold the rest.
package verifyfs

import (
	"fmt"
	"io/fs"
	"maps"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/hashutil"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var (
	_ types.ReadFS    = (*verifyFS)(nil)
	_ types.WrapperFS = (*verifyFS)(nil)
)

// Options says what is expected of the files.
type Options struct {
	// MaxSize is the most bytes a file may have. Zero sets no limit.
	MaxSize int64 `yaml:"maxSize"`

	// Checksums holds the expected digest in hex of each file by its path, such
	// as "sha256:9f86d0...". sha256 is assumed without a name, and sha384, sha512
	// and the sha3 variants are accepted too. If there is any, a file that has
	// none cannot be read.
	Checksums map[string]string `yaml:"checksums"`
}

type verifyFS struct {
	inner types.ReadFS
	opts  Options
}

// New wraps inner so that its files are verified as they are read. It reports an
// error for a checksum or a path that could never match.
func New(inner types.ReadFS, opts Options) (types.ReadFS, error) {
	if opts.MaxSize < 0 {
		return nil, fmt.Errorf("the size limit %d is negative", opts.MaxSize)
	}
	for name, checksum := range opts.Checksums {
		if err := pathutil.ValidateFileName(types.OpOpen, name); err != nil {
			return nil, err
		}
		if _, err := hashutil.ParseChecksum(checksum); err != nil {
			return nil, fmt.Errorf("%q: %w", name, err)
		}
	}
	opts.Checksums = maps.Clone(opts.Checksums)
	return &verifyFS{inner: inner, opts: opts}, nil
}

func (fsys *verifyFS) Open(name string) (fs.File, error) {
	if err := pathutil.Validate(types.OpOpen, name); err != nil {
		return nil, err
	}
	f, err := fsys.inner.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, ufserrors.Join(err, f.Close())
	}
	if info.IsDir() {
		return f, nil
	}
	vf := &file{inner: f, name: name, maxSize: fsys.opts.MaxSize}
	if len(fsys.opts.Checksums) > 0 {
		checksum, ok := fsys.opts.Checksums[name]
		if !ok {
			err := ufserrors.NewPathError(types.OpOpen, name, fmt.Errorf("no checksum to verify it with: %w", fs.ErrPermission))
			return nil, ufserrors.Join(err, f.Close())
		}
		if vf.sum, err = hashutil.ParseChecksum(checksum); err != nil {
			return nil, ufserrors.Join(err, f.Close())
		}
	}
	return vf, nil
}

func (fsys *verifyFS) Close() error {
	return fsys.inner.Close()
}
