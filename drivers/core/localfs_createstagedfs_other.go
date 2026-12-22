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

//go:build !unix

package core

import (
	"io/fs"
	"os"
)

// keepOwnerAndMode has nothing to do here: the new file takes its owner and its
// access list from the directory, and the read-only attribute is refused before.
func keepOwnerAndMode(_ *os.File, _ fs.FileInfo) error {
	return nil
}
