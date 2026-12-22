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

//go:build !wasm

package boltfs

// ReadDir is the [fs.ReadDirFS] half of [types.ReadFS].

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
	bolt "go.etcd.io/bbolt"
)

func (fsys *boltFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if fsys.isClosed() {
		return nil, ufserrors.NewPathError(types.OpReadDir, name, fs.ErrClosed)
	}
	if err := pathutil.Validate(types.OpReadDir, name); err != nil {
		return nil, err
	}
	var entries []fs.DirEntry
	err := fsys.view(func(tx *bolt.Tx) error {
		bkt, err := lookupDir(tx, name)
		if err != nil {
			return err
		}
		entries, err = listBucket(bkt)
		return err
	})
	if err != nil {
		return nil, ufserrors.NewPathError(types.OpReadDir, name, err)
	}
	return entries, nil
}
