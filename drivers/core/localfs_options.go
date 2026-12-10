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
	"fmt"
	"io/fs"
	"net/url"
	"strconv"

	"github.com/cloudfra/ufs/internal/httputil"
)

const (
	// trashParam makes Remove and RemoveAll move the entry into the operating
	// system's trash can instead of unlinking it.
	trashParam = "ufs.localfs.trash"
)

// localFSOptions are the options that a file: URI sets.
type localFSOptions struct {
	trash bool
}

// localFSBoolParams maps each bool parameter to its field of localFSOptions.
var localFSBoolParams = map[string]func(*localFSOptions) *bool{
	trashParam: func(o *localFSOptions) *bool { return &o.trash },
}

// parseLocalFSOptions reads the options from the query of a file: URI with
// httputil.ParseURI, which extracts the "ufs." parameters. It fails for a
// parameter it does not know, so that a misspelled option is not ignored.
// Only the query is parsed, so that a path that is not a valid URL path still
// names its directory.
func parseLocalFSOptions(rawQuery string) (localFSOptions, error) {
	var opts localFSOptions
	if rawQuery == "" {
		return opts, nil
	}
	rest, params, err := httputil.ParseURI("?" + rawQuery)
	if err != nil {
		return opts, fmt.Errorf("%w, %w", err, fs.ErrInvalid)
	}
	if rest.RawQuery != "" {
		return opts, fmt.Errorf("unknown parameters %q, only ufs. parameters are accepted, %w", rest.RawQuery, fs.ErrInvalid)
	}
	for key, value := range params {
		field, ok := localFSBoolParams[key]
		if !ok {
			return opts, fmt.Errorf("unknown parameter %q, %w", key, fs.ErrInvalid)
		}
		trash, err := strconv.ParseBool(value)
		if err != nil {
			return opts, fmt.Errorf("parameter %s=%q is not a bool, %w", key, value, fs.ErrInvalid)
		}
		*field(&opts) = trash
	}
	return opts, nil
}

// query returns the URI query that sets the options of opts that differ from
// the defaults.
func (opts localFSOptions) query() string {
	query := url.Values{}
	for key, field := range localFSBoolParams {
		if *field(&opts) {
			query.Set(key, "true")
		}
	}
	return query.Encode()
}
