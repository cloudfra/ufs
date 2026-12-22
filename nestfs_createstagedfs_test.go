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

package ufs_test

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/types"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

func TestNestFSCreateStaged(t *testing.T) {
	uri, err := ufs.CreateURI("memory://", map[string]string{"disk": t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	fsys, err := ufs.New(t.Context(), uri)
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	staging, ok := fsys.(types.CreateStagedFS)
	if !ok {
		t.Fatalf("%T does not implement types.CreateStagedFS", fsys)
	}

	f, err := staging.CreateStaged("disk/f.txt", 0o600)
	if err != nil {
		t.Fatalf("CreateStaged(disk/f.txt) = %v, want nil", err)
	}
	if _, err := f.WriteString("whole"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}
	if got, err := fs.ReadFile(fsys, "disk/f.txt"); err != nil || string(got) != "whole" {
		t.Errorf("ReadFile(disk/f.txt) = %q, %v, want whole", got, err)
	}

	if _, err := staging.CreateStaged("f.txt", 0o600); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("CreateStaged in memory = %v, want ErrUnsupported", err)
	}
	_, err = staging.CreateStaged("disk/missing/f.txt", 0o600)
	if pathErr, ok := errors.AsType[*fs.PathError](err); !ok || pathErr.Path != "disk/missing/f.txt" {
		t.Errorf("CreateStaged(disk/missing/f.txt) = %v, want an *fs.PathError on that name", err)
	}
}
