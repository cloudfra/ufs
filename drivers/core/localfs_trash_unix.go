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

//go:build linux || darwin

package core

import (
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/cloudfra/ufs/internal/osutil"
	"golang.org/x/sys/unix"
)

// localFSTrashVolumeTop returns the top directory of the volume holding the
// absolute path name, which is where a trash can for that volume lives. A can
// that has not been created yet belongs to the volume of the deepest directory
// above it that is there.
func localFSTrashVolumeTop(name string) (string, error) {
	top := filepath.Clean(name)
	for !osutil.Exists(top) {
		parent := filepath.Dir(top)
		if parent == top {
			return "", fmt.Errorf("cannot find the volume of %q, %w", name, fs.ErrNotExist)
		}
		top = parent
	}
	for {
		parent := filepath.Dir(top)
		if parent == top {
			return top, nil
		}
		same, err := localFSTrashSameVolume(top, parent)
		if err != nil {
			return "", err
		}
		if !same {
			return top, nil
		}
		top = parent
	}
}

// localFSTrashSameVolume reports whether one rename can move a file between the
// two absolute paths, which is whether they sit on the same volume.
func localFSTrashSameVolume(a, b string) (bool, error) {
	var statA, statB unix.Stat_t
	if err := unix.Stat(filepath.Clean(a), &statA); err != nil {
		return false, fmt.Errorf("cannot stat %q, %w", a, err)
	}
	if err := unix.Stat(filepath.Clean(b), &statB); err != nil {
		return false, fmt.Errorf("cannot stat %q, %w", b, err)
	}
	return statA.Dev == statB.Dev, nil
}

// localFSTrashName returns the first candidate for base that taken does not
// report as used, numbering base from the second candidate on. A trash can must
// not have an entry it already holds renamed over, which would destroy the
// first entry.
func localFSTrashName(base string, taken func(name string) bool) string {
	for count := 1; ; count++ {
		name := base
		if count > 1 {
			name = fmt.Sprintf("%s.%d", base, count)
		}
		if !taken(name) {
			return name
		}
	}
}
