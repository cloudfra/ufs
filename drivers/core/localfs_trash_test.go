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

package core

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"
)

// TestLocalFSTrashFallsBack covers which failed trash moves the parameter
// ufs.localfs.trashUnavailable=delete answers with a plain unlink. Every
// operating system reports that it has no trash can for an entry by wrapping
// [errors.ErrUnsupported], which is the case the parameter is about. A move
// that failed for another reason is not answered that way: it may have taken
// the entry already, and unlinking the name again reports that the name is
// missing instead of what went wrong.
func TestLocalFSTrashFallsBack(t *testing.T) {
	noCan := fmt.Errorf("the volume %q has no Recycle Bin, %w", `C:`, errors.ErrUnsupported)
	noRecord := errors.New("cannot record where the entry came from")

	deleteChoice := localFSOptions{trash: true, trashUnavailable: trashOnUnavailableDelete}
	errorChoice := localFSOptions{trash: true}

	testCases := []struct {
		name string
		opts localFSOptions
		err  error
		want bool
	}{
		{name: "the default reports the missing can", opts: errorChoice, err: noCan, want: false},
		{name: "delete answers the missing can", opts: deleteChoice, err: noCan, want: true},
		{name: "delete does not answer a move that went wrong", opts: deleteChoice, err: noRecord, want: false},
		{name: "delete does not answer a name that is not there", opts: deleteChoice, err: fs.ErrNotExist, want: false},
		{name: "delete does not answer a move that worked", opts: deleteChoice, err: nil, want: false},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.opts.trashFallsBack(tc.err); got != tc.want {
				t.Errorf("trashFallsBack(%v) on a file system with %+v = %v, want %v", tc.err, tc.opts, got, tc.want)
			}
		})
	}
}
