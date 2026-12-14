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
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/ops"
)

// BatchCreate writes files to fsys as described by [types.BatchCreateFS], the
// way [ops.BatchCreate] does: fsys answers with its own [types.BatchCreateFS]
// when it has one, which writes the whole batch as one operation, and otherwise
// every name is checked and the files are then written one at a time. A file
// that names no Perm asks for 0o600, and a file system that cannot take a mode
// keeps whatever mode its own write gave the file. Neither path is a
// transaction, so an error leaves behind whatever the writes so far committed,
// and a file system that routes names may write them in groups of its own, so
// which files a failed batch left written is not something a caller can
// predict from the list.
//
// The fallback is not a transaction: an error can leave the files before it
// written. Writing a single file costs one operation on a file system that
// implements [types.BatchCreateFS], such as a single transaction, instead of one
// each for the parent directory, the create and the close.
func BatchCreate(fsys types.WriteFS, files ...types.BatchFile) error {
	return ops.BatchCreate(fsys, files...)
}
