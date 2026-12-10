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

//go:build darwin

package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/cloudfra/ufs/internal/osutil"
)

const (
	// trashHomeDir is the can Finder holds the entries of the user's own volume
	// in, and trashVolumeDir the directory at the top of every other mounted
	// volume that holds one can per user id.
	trashHomeDir   = ".Trash"
	trashVolumeDir = ".Trashes"
)

// localFSTrashMove moves the absolute path src into the trash can Finder uses
// for its volume, which is the user's own when that volume holds it.
func localFSTrashMove(src string) error {
	top, err := localFSTrashVolumeTop(src)
	if err != nil {
		return err
	}
	can := filepath.Join(top, trashVolumeDir, strconv.Itoa(os.Getuid()))
	if home, err := os.UserHomeDir(); err == nil {
		if homeTop, err := localFSTrashVolumeTop(home); err == nil && homeTop == top {
			can = filepath.Join(home, trashHomeDir)
		}
	}
	if err := os.MkdirAll(can, 0o700); err != nil {
		return fmt.Errorf("cannot create the trash can %q, %w", can, err)
	}
	name := localFSTrashName(filepath.Base(src), func(candidate string) bool {
		return osutil.Exists(filepath.Join(can, candidate))
	})
	if err := osutil.Rename(src, filepath.Join(can, name)); err != nil {
		return fmt.Errorf("cannot move %q into the trash can %q, %w", src, can, err)
	}
	return nil
}
