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

//go:build linux

package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/cloudfra/ufs/internal/osutil"
)

const (
	// trashFilesDir and trashInfoDir are the two halves of a freedesktop trash
	// can: the entries it took, and one record per entry saying where it came
	// from, which is what lets it be put back.
	trashFilesDir = "files"
	trashInfoDir  = "info"
	// trashInfoSuffix names the record of the entry of the same name.
	trashInfoSuffix = ".trashinfo"
	// trashVolumeDir is the shared can that the specification lets a volume keep
	// at its top directory, used when it is there already.
	trashVolumeDir = ".Trash"
	// trashUserDirPrefix names the per-user can of the volume's top directory,
	// which every user of that volume may create for themselves.
	trashUserDirPrefix = ".Trash-"
	// trashInfoTimeFormat is the deletion date format the record asks for.
	trashInfoTimeFormat = "2006-01-02T15:04:05"
)

// localFSTrashMove moves the absolute path src into the freedesktop trash can
// for its volume and writes the record that says where to put it back.
func localFSTrashMove(src string) error {
	can, err := localFSTrashCan(src)
	if err != nil {
		return err
	}
	files := filepath.Join(can, trashFilesDir)
	info := filepath.Join(can, trashInfoDir)
	// A trash can holds what its user threw away, so the specification asks for
	// a mode that keeps it out of everyone else's hands.
	if err := os.MkdirAll(files, 0o700); err != nil {
		return fmt.Errorf("cannot create the trash can %q, %w", can, err)
	}
	if err := os.MkdirAll(info, 0o700); err != nil {
		return fmt.Errorf("cannot create the trash can %q, %w", can, err)
	}
	name := localFSTrashName(filepath.Base(src), func(candidate string) bool {
		return osutil.Exists(filepath.Join(files, candidate)) ||
			osutil.Exists(filepath.Join(info, candidate+trashInfoSuffix))
	})
	if err := osutil.Rename(src, filepath.Join(files, name)); err != nil {
		return fmt.Errorf("cannot move %q into the trash can %q, %w", src, can, err)
	}
	record := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n", src, time.Now().Format(trashInfoTimeFormat))
	if err := osutil.WriteFile(filepath.Join(info, name+trashInfoSuffix), []byte(record)); err != nil {
		return fmt.Errorf("cannot record where %q came from, %w", src, err)
	}
	return nil
}

// localFSTrashCan returns the freedesktop trash can that holds src.
func localFSTrashCan(src string) (string, error) {
	top, err := localFSTrashVolumeTop(src)
	if err != nil {
		return "", err
	}
	user := localFSUserTrashCan()
	userTop := ""
	if user != "" {
		if found, err := localFSTrashVolumeTop(user); err == nil {
			userTop = found
		}
	}
	return localFSTrashCanOf(top, user, userTop), nil
}

// localFSTrashCanOf returns the trash can of the volume whose top directory is
// top, given the can that the environment names for the user and the top of the
// volume that holds it. That can only takes an entry of the volume it stands on,
// because a rename cannot cross one, and an empty userTop says the environment
// names no can at all. Failing it, the volume takes the entry into a can it
// already holds, and a volume with no can of its own keeps one for this user.
func localFSTrashCanOf(top, user, userTop string) string {
	if user != "" && userTop == top {
		return user
	}
	if shared := filepath.Join(top, trashVolumeDir); osutil.Exists(shared) {
		return shared
	}
	return filepath.Join(top, trashUserDirPrefix+strconv.Itoa(os.Getuid()))
}

// localFSUserTrashCan returns the per-user trash can that the environment names,
// or an empty string when the environment does not lead to one.
func localFSUserTrashCan() string {
	if dataHome := os.Getenv("XDG_DATA_HOME"); dataHome != "" {
		return filepath.Join(dataHome, "Trash")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "Trash")
}
