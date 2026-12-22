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

package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestLocalFSCreateStagedMode(t *testing.T) {
	fsys, dir := newStagedLocalFS(t)
	stageLocal(t, fsys, "tool", "#!/bin/sh", 0o700)
	if err := os.WriteFile(filepath.Join(dir, "kept"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Not a mode the umask would have produced from the one asked for below.
	if err := os.Chmod(filepath.Join(dir, "kept"), 0o622); err != nil { //nolint:gosec // the mode is what the test is about
		t.Fatal(err)
	}
	stageLocal(t, fsys, "kept", "new", 0o755)
	for name, want := range map[string]fs.FileMode{"tool": 0o700, "kept": 0o622} {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.Mode() != want {
			t.Errorf("the mode of %s = %v, %v, want %v", name, info.Mode(), err, want)
		}
	}
}

func TestLocalFSCreateStagedReadOnlyFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may write to a read-only file")
	}
	fsys, dir := newStagedLocalFS(t)
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("old"), 0o400); err != nil {
		t.Fatal(err)
	}
	if _, err := fsys.CreateStaged("f", 0o600); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("CreateStaged over a read-only file = %v, want ErrPermission", err)
	}
}

func TestLocalFSCreateStagedNotAFile(t *testing.T) {
	fsys, dir := newStagedLocalFS(t)
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600); err != nil {
		t.Skipf("cannot create a named pipe here: %v", err)
	}
	if _, err := fsys.CreateStaged("pipe", 0o600); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("CreateStaged over a named pipe = %v, want ErrUnsupported", err)
	}
}
