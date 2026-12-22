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
	home := ""
	homeTop := ""
	if found, err := os.UserHomeDir(); err == nil {
		home = found
		if found, err := localFSTrashVolumeTop(home); err == nil {
			homeTop = found
		}
	}
	can := localFSTrashCanOf(top, home, homeTop)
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

// localFSTrashCanOf returns the trash can of the volume whose top directory is
// top, given the home directory of the user and the top of the volume holding
// it. Finder keeps the entries of the volume that holds the home directory in
// that directory's own trash can, and one can per user id at the top of every
// other volume, which is where an entry of that volume has to go: a rename
// cannot cross one.
func localFSTrashCanOf(top, home, homeTop string) string {
	if home != "" && homeTop == top {
		return filepath.Join(home, trashHomeDir)
	}
	return filepath.Join(top, trashVolumeDir, strconv.Itoa(os.Getuid()))
}
