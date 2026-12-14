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

//go:build unix

package ufs

import (
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// TestNestFSBatchCreatePermOnUnix pins that the Perm a batch asks for reaches
// the local directory a mount stands on as the requested mode, which only the
// mount's own file system taking the whole group at once can do. The exact
// mode lives here because a local directory keeps POSIX permission bits only
// on Unix: a file written asking 0o600 comes back everyone-readable from
// NTFS, whatever the create asked for.
func TestNestFSBatchCreatePermOnUnix(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fsys, err := NewFSBuilder("memory://").MountFS("loc", mustBaseFS(t, dir)).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	ufsTesting.Must(t, BatchCreate(fsys,
		types.BatchFile{Name: "loc/mode.txt", Data: []byte("mode"), Perm: 0o600},
		types.BatchFile{Name: "loc/deep/other.txt", Data: []byte("other")},
	))
	info, err := osutil.Stat(filepath.Join(dir, "mode.txt"))
	ufsTesting.Must(t, err)
	if info.Mode().Perm() != 0o600 {
		t.Errorf("the local directory holds mode %v at mode.txt, want %v", info.Mode().Perm(), fs.FileMode(0o600))
	}
	other, err := osutil.Stat(filepath.Join(dir, "deep", "other.txt"))
	ufsTesting.Must(t, err)
	if other.Mode().Perm()&0o200 == 0 {
		t.Errorf("the local directory holds mode %v at deep/other.txt, want it writable by its owner", other.Mode().Perm())
	}
}
