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

package restrictfs

import (
	"path"
	"strings"

	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/patternutil"
)

// nameIndex answers what [patternutil.Match] does for a fixed set of patterns.
// A listing asks about every entry, so the usual kinds of pattern, a plain name
// and "*.ext", are looked up instead of tried one after the other.
type nameIndex struct {
	exact      map[string]bool
	extensions map[string]bool
	globs      []string
}

func newNameIndex(patterns []string) nameIndex {
	index := nameIndex{exact: map[string]bool{}, extensions: map[string]bool{}}
	for _, pattern := range patterns {
		extension, isExtension := strings.CutPrefix(pattern, "*")
		switch {
		case !strings.ContainsAny(pattern, `*?[\`):
			index.exact[pattern] = true
		case isExtension && extension != "" && path.Ext(extension) == extension && !strings.ContainsAny(extension, `*?[\/`):
			index.extensions[extension] = true
		default:
			index.globs = append(index.globs, pattern)
		}
	}

	return index
}

// match reports whether a pattern matches name or one of its components.
func (index nameIndex) match(name string) bool {
	if index.exact[name] {
		return true
	}
	for rest, more := name, true; more; {
		var component string
		component, rest, more = strings.Cut(rest, pathutil.UnixSeparator)
		if index.exact[component] || index.extensions[path.Ext(component)] {
			return true
		}
	}

	return patternutil.Match(index.globs, name)
}
