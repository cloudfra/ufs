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

// Package gdrivefs provides a ufs file system backed by Google Drive.
// It is under construction: the URI grammar, credential chain and
// credential validation are here, but the driver does not register a
// scheme with [github.com/cloudfra/ufs.New] until the read methods land.
//
// A gdrive:// URI names the Drive folder the file system is rooted at.
// Elements are names resolved by walking from the account root, because
// names are what callers have; host and path carry elements alike, case
// preserved:
//
//	gdrive://                    the account's My Drive root
//	gdrive://Reports/2026        a folder by name, in My Drive or a shared drive
//	gdrive://Reports.1AbCd...    pinned to that item's Drive ID
//
// An element whose last dot-separated segment is a full Drive ID — 28
// to 33 characters of [A-Za-z0-9_-] — resolves directly to that item;
// durable mounts (fstab) should pin, because a rename cannot then move
// the mount under itself. Names take percent-encoded form in the URI.
//
// Credentials are resolved in order of specificity: a JSON credentials
// file named by the ufs.credential parameter, a raw OAuth access
// token in the UFS_GDRIVE_ACCESS_TOKEN environment variable, an API key
// named by ufs.apiKey for publicly shared folders, and finally the
// Google Application Default Credentials chain, which is the same one
// drivers/gcsfs uses. Parameters written with the "ufs." prefix name
// settings of the driver, the same convention drivers/gcsfs uses for
// ufs.subscription; a raw token is never taken from the URI because
// URIs end up in logs and mount tables.
package gdrivefs

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/drivers/uri"
	"github.com/cloudfra/ufs/internal/google"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

const (
	gdriveFSPrefix = "gdrive:"

	// driverParamPrefix marks the query parameters that name settings of this
	// driver; a query parameter written without the prefix names a mount
	// point inside the file system rather than a setting of it.
	driverParamPrefix = "ufs."

	// credentialParam and apiKeyParam name the credential settings; the
	// names are shared with drivers/gcsfs through internal/google, which
	// resolves the same chain for both drivers.
	credentialParam = google.ParamCredential
	apiKeyParam     = google.ParamAPIKey
	readOnlyParam   = driverParamPrefix + "readOnly"

	// expandTypesParam lists the export formats each Google-native file
	// is given as virtual files; the read path is what consumes the
	// list, the parser only checks it is a list.
	expandTypesParam = driverParamPrefix + "gdrive.expandTypes"

	// accessTokenEnv carries a raw OAuth access token. It is an environment
	// variable and not a URI parameter because tokens are secrets and URIs
	// are logged.
	accessTokenEnv = "UFS_GDRIVE_ACCESS_TOKEN" //nolint:gosec // the name of an environment variable, not a secret

	// rootName is the Drive API alias for the authenticated user's My Drive
	// root, used when a URI names no item or its first element resolves
	// from it.
	rootName = "root"
)

// driveIDPattern matches a full Google Drive item ID used as a pinning
// suffix: 28 to 33 characters of the base64url alphabet, which is what
// Drive IDs are. A shorter or longer segment is part of a name.
var driveIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{28,33}$`)

// pathElement is one resolved element of a gdrive:// path: a name, or an
// explicit item ID when the element carried a `.<id>` pinning suffix.
type pathElement struct {
	// name is the Drive name to match, decoded from percent-encoding.
	name string
	// id is the pinned item ID from a `.<id>` suffix, "" for a name step.
	id string
}

// driveSettings is a parsed gdrive:// URI: where the file system is rooted
// and how it authenticates.
type driveSettings struct {
	// root is the path walked from the account's My Drive root; empty
	// roots at that root.
	root []pathElement
	// credentialFile is the path named by ufs.credential, "" when unset.
	credentialFile string
	// apiKey is the value of ufs.apiKey, "" when unset.
	apiKey string
	// readOnly says writes are refused even where the credential would allow
	// them.
	readOnly bool
	// expandTypes is the ufs.gdrive.expandTypes list of export formats
	// Google-native files are given; the read path is its consumer.
	expandTypes []string
}

func isGDriveURI(name string) bool {
	return strings.HasPrefix(name, gdriveFSPrefix)
}

// parseGDriveURI splits name into a driveSettings, refusing a URI this
// driver cannot honor so that a mount table typo fails at mount time.
// net/url cannot be used for the whole URI: its host validation rejects
// the percent escapes and colons Drive names need, so the scheme prefix
// and path elements are split by hand and the elements percent-decoded.
// The query belongs to uri.RemoveParameter, the way localFS reads its
// own parameters.
func parseGDriveURI(name string, op types.OpType) (*driveSettings, error) {
	// The scheme prefix is cut by hand: the rest up to the query is the
	// root path. Both gdrive://Reports and gdrive:Reports name the same
	// walk.
	rest, _, _ := strings.Cut(name, "?")
	root, ok := strings.CutPrefix(rest, gdriveFSPrefix)
	if !ok {
		return nil, ufserrors.NewPathError(op, name, fmt.Errorf("'%s' does not contain the gdrive: prefix", name))
	}
	root = strings.TrimPrefix(root, "//")

	settings := &driveSettings{}
	for _, part := range nonEmptySplit(root) {
		element, err := url.PathUnescape(part)
		if err != nil {
			return nil, ufserrors.NewPathError(op, name, fmt.Errorf("'%s' is not a valid percent-encoded path element: %v", part, err))
		}
		settings.root = append(settings.root, splitPinned(element))
	}

	reduced, q, err := uri.RemoveParameter(name, []string{credentialParam, apiKeyParam, readOnlyParam, expandTypesParam})
	if err != nil {
		return nil, ufserrors.NewPathError(op, name, err)
	}
	// The base package resolves mount-point query parameters before a
	// driver sees the name, so a query pair left over names nothing.
	if _, unknown, ok := strings.Cut(reduced, "?"); ok {
		return nil, ufserrors.NewPathError(op, name, fmt.Errorf("unknown parameters %q, only %s parameters are accepted", unknown, driverParamPrefix))
	}
	if value, ok := q[credentialParam]; ok {
		settings.credentialFile = value
		if settings.credentialFile == "" {
			return nil, ufserrors.NewPathError(op, name, fmt.Errorf("parameter %q is empty, name the path of a credentials JSON file", credentialParam))
		}
	}
	if value, ok := q[apiKeyParam]; ok {
		settings.apiKey = value
		if settings.apiKey == "" {
			return nil, ufserrors.NewPathError(op, name, fmt.Errorf("parameter %q is empty", apiKeyParam))
		}
	}
	if value, ok := q[readOnlyParam]; ok {
		readOnly, err := strconv.ParseBool(value)
		if err != nil {
			return nil, ufserrors.NewPathError(op, name, fmt.Errorf("invalid value %q for parameter %q", value, readOnlyParam))
		}
		settings.readOnly = readOnly
	}
	if value, ok := q[expandTypesParam]; ok {
		for _, format := range strings.Split(value, ",") {
			if format == "" {
				return nil, ufserrors.NewPathError(op, name, fmt.Errorf("parameter %q has an empty format name", expandTypesParam))
			}
			settings.expandTypes = append(settings.expandTypes, format)
		}
	}

	// An API key authenticates no user: there is no My Drive to walk from
	// and shared drives need a user, so every element must pin a publicly
	// shared item by ID.
	if settings.apiKey != "" {
		for _, element := range settings.root {
			if element.id == "" {
				return nil, ufserrors.NewPathError(op, name, fmt.Errorf("ufs.apiKey requires each root element to pin a publicly shared ID: %q needs a user credential to resolve", element.name))
			}
		}
		if len(settings.root) == 0 {
			return nil, ufserrors.NewPathError(op, name, fmt.Errorf("ufs.apiKey requires the ID of a publicly shared item: it has no My Drive to root at"))
		}
	}

	return settings, nil
}

// splitPinned splits one URI element into a pathElement: when the last
// dot-separated segment is a full Drive ID it is a pin, and the rest is
// the display name; otherwise the whole element is a name.
func splitPinned(element string) pathElement {
	if dot := strings.LastIndex(element, "."); dot >= 0 {
		if id := element[dot+1:]; driveIDPattern.MatchString(id) {
			return pathElement{name: element[:dot], id: id}
		}
	}
	return pathElement{name: element}
}

// nonEmptySplit splits p on '/' and drops the empty elements a leading,
// trailing or doubled slash produces.
func nonEmptySplit(p string) []string {
	var parts []string
	for _, part := range strings.Split(p, "/") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return parts
}
