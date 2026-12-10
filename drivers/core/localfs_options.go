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
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/cloudfra/ufs/drivers/uri"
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

// localFSParams lists the parameters of localFS for uri.RemoveParameter to
// claim, which it takes from the parameter names of localFSBoolParams.
var localFSParams = slices.Sorted(maps.Keys(localFSBoolParams))

// parseLocalFSOptions takes the parameters of localFS out of the file URI name
// with uri.RemoveParameter, the way the base package takes ufs.ro and
// ufs.options out of a name, and returns the name with them gone and the options
// they set. A parameter written without a value ("?ufs.localfs.trash") reads as
// switched on, which is the rule uri.RemoveParameter states.
//
// A parameter left in the name is an error rather than part of the path: the
// base package turns an un-prefixed query parameter into a mount point before a
// driver sees the name, so one that reaches a driver names nothing.
func parseLocalFSOptions(name string) (reduced string, opts localFSOptions, err error) {
	reduced, claimed, err := uri.RemoveParameter(name, localFSParams)
	if err != nil {
		return name, opts, fmt.Errorf("%w, %w", err, fs.ErrInvalid)
	}
	for param, value := range claimed {
		// A parameter that uri.RemoveParameter claimed is one of
		// localFSParams, which comes from localFSBoolParams.
		set, err := strconv.ParseBool(value)
		if err != nil {
			return name, opts, fmt.Errorf("parameter %s=%q is not a bool, %w", param, value, fs.ErrInvalid)
		}
		*localFSBoolParams[param](&opts) = set
	}
	if _, unknown, ok := strings.Cut(reduced, "?"); ok {
		return name, opts, fmt.Errorf("unknown parameters %q, only ufs. parameters are accepted, %w", unknown, fs.ErrInvalid)
	}
	return reduced, opts, nil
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
