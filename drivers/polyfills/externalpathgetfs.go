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

package polyfills

import (
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
)

// absPathGetter is the method [github.com/cloudfra/ufs.AbsPathGetter] declares.
// This package cannot name that type: the ufs package imports this one.
type absPathGetter interface {
	GetAbsPath(name string) (string, error)
}

// ExternalPath returns the canonical external path of the file at path, keeping
// the contract of [types.ExternalPathGetFS].
//
// fsys's own [types.ExternalPathGetFS] implementation is used when it has one.
// Otherwise the answer is taken from what fsys says about the place where its
// files are: the [absPathGetter] answer when fsys gives one.
//
// The empty string answers for a file system that names no place outside
// itself, which is what [types.ExternalPathGetFS] asks of an implementation
// that cannot answer, so a name that is not a valid file name ([fs.ValidPath])
// is refused the same way rather than reported. An os.Root is not an
// [fs.FS] because its Open method is narrower, so a file system holding one
// answers through [absPathGetter], as localFS does.
func ExternalPath(fsys fs.FS, path string) string {
	if cFS, ok := fsys.(types.ExternalPathGetFS); ok {
		return cFS.ExternalPath(path)
	}
	if !fs.ValidPath(path) {
		return ""
	}
	if aFS, ok := fsys.(absPathGetter); ok {
		if abs, err := aFS.GetAbsPath(path); err == nil {
			return abs
		}
	}
	return ""
}
