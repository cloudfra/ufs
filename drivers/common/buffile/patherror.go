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

package buffile

import (
	"io/fs"
)

// rewritePathError replaces the path of an error the operating system
// reported for the temporary file with the path the File was opened with, so
// a caller only ever meets the path it knows. Only an error that is an
// [*fs.PathError] by itself is rewritten: the message of a wrapped error may
// quote the path. The replacement keeps Op and Err, so errors.Is and
// errors.As keep working, and a nil error comes back nil.
func rewritePathError(err error, name string) error {
	if err == nil {
		return nil
	}
	pathErr, ok := err.(*fs.PathError)
	if !ok {
		return err
	}
	return &fs.PathError{
		Op:   pathErr.Op,
		Path: name,
		Err:  pathErr.Err,
	}
}
