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
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// TestNestFSBatchCreatePermOnUnix pins the exact permission bits a batch asks
// a local directory mount to hold: the requested mode for one file and the
// 0o600 default for a file that names none. The comparison lives here because
// Windows synthesizes FileInfo.Mode() from the NTFS security descriptor, which
// carries no mode narrower than writable; the untagged test checks what
// survives there, that a written file is writable.
func TestNestFSBatchCreatePermOnUnix(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fsys, err := NewFSBuilder("memory://").MountFS("loc", mustBaseFS(t, dir)).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))

	ufsTesting.Must(t, ops.BatchCreate(fsys,
		types.BatchFile{Name: "loc/mode.txt", Data: []byte("mode"), Perm: 0o600},
		types.BatchFile{Name: "loc/plain.txt", Data: []byte("plain")},
	))
	for name, want := range map[string]fs.FileMode{"mode.txt": 0o600, "plain.txt": 0o600} {
		info, err := osutil.Stat(filepath.Join(dir, name))
		ufsTesting.Must(t, err)
		if info.Mode().Perm() != want {
			t.Errorf("the local directory holds mode %v at %s, want %v", info.Mode().Perm(), name, want)
		}
	}
}

// TestNestFSBatchCreatePermThroughNestedNestOnUnix pins the same two modes for
// a batch whose names run through a second nest, so the mode is checked after
// it has been rewritten once and handed on again: the requested bits for one
// file and the 0o600 default for a file that names none.
func TestNestFSBatchCreatePermThroughNestedNestOnUnix(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	inner := WrapNestFS(t.Context(), mustBaseFS(t, dir))
	outer, err := NewFSBuilder("memory://").MountFS("m", inner).Build(t.Context())
	ufsTesting.Must(t, err)
	t.Cleanup(ufsTesting.ValidateClose(t, outer))

	ufsTesting.Must(t, ops.BatchCreate(outer,
		types.BatchFile{Name: "m/mode.txt", Data: []byte("mode"), Perm: 0o640},
		types.BatchFile{Name: "m/plain.txt", Data: []byte("plain")},
	))
	for name, want := range map[string]fs.FileMode{"mode.txt": 0o640, "plain.txt": 0o600} {
		info, err := osutil.Stat(filepath.Join(dir, name))
		ufsTesting.Must(t, err)
		if info.Mode().Perm() != want {
			t.Errorf("the local directory holds mode %v at %s, want %v", info.Mode().Perm(), name, want)
		}
	}
}
