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

//go:build !linux && !darwin && !windows

package core

import (
	"errors"
	"fmt"
)

// localFSTrashMove reports that this operating system has no trash can for ufs
// to move an entry into, which is why a delete asked to trash reports an error
// here rather than deleting the entry.
func localFSTrashMove(src string) error {
	return fmt.Errorf("no trash can is implemented for this operating system, so %q cannot be trashed, %w", src, errors.ErrUnsupported)
}
