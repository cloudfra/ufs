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

// URI is the [types.URIGet] half of [types.ReadFS].

import (
	"net/url"

	"github.com/cloudfra/ufs/internal/pathutil"
)

// URI returns the file:// form of the root path with the parameters that set
// the options of fsys, so the URI reopens the same file system the same way.
func (fsys *localFS) URI() (*url.URL, error) {
	return &url.URL{Scheme: "file", Path: pathutil.CoerceUnix(fsys.osFS.Name()), RawQuery: fsys.opts.query()}, nil
}
