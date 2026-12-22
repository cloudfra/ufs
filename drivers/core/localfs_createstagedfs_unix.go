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
	"io/fs"
	"os"
	"syscall"
)

// keepOwnerAndMode gives f the owner, group and permission bits of the file it
// is going to replace.
func keepOwnerAndMode(f *os.File, old fs.FileInfo) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	mode := info.Mode()
	was, wasOK := old.Sys().(*syscall.Stat_t)
	is, isOK := info.Sys().(*syscall.Stat_t)
	if wasOK && isOK && (was.Uid != is.Uid || was.Gid != is.Gid) {
		if err := f.Chown(int(was.Uid), int(was.Gid)); err != nil {
			return err
		}
		// A change of owner drops setuid and setgid.
		mode = 0
	}
	// The umask may have narrowed the mode OpenFile asked for. Where it did not,
	// chmod is left out, since not every mounted file system has it.
	if mode == old.Mode() {
		return nil
	}
	return f.Chmod(old.Mode())
}
