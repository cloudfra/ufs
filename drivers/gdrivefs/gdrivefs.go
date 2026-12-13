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
// A gdrive:// URI names the Drive item the file system is rooted at:
//
//	gdrive://                the account's My Drive root
//	gdrive://<folderId>      a folder in My Drive or a shared drive
//	gdrive://<sharedDriveId> a shared drive root
//
// Credentials are resolved in order of specificity: a JSON credentials
// file named by the ufs.credentialFile parameter, a raw OAuth access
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
	"github.com/cloudfra/ufs/internal/ufserrors"
)

const (
	gdriveFSPrefix = "gdrive:"
	gdriveFSScheme = "gdrive"

	// driverParamPrefix marks the query parameters that name settings of this
	// driver; a query parameter written without the prefix names a mount
	// point inside the file system rather than a setting of it.
	driverParamPrefix = "ufs."

	credentialFileParam = driverParamPrefix + "credentialFile"
	apiKeyParam         = driverParamPrefix + "apiKey"
	readOnlyParam       = driverParamPrefix + "readOnly"

	// accessTokenEnv carries a raw OAuth access token. It is an environment
	// variable and not a URI parameter because tokens are secrets and URIs
	// are logged.
	accessTokenEnv = "UFS_GDRIVE_ACCESS_TOKEN" //nolint:gosec // the name of an environment variable, not a secret

	// rootName is the Drive API alias for the authenticated user's My Drive
	// root, and the value settings.rootID holds when the URI names no item.
	rootName = "root"
)

// driveIDPattern matches the characters Google Drive item IDs are built
// from: base64url alphabet, no length claim.
var driveIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// driveSettings is a parsed gdrive:// URI: where the file system is rooted
// and how it authenticates.
type driveSettings struct {
	// rootID is the Drive item the file system is rooted at, rootName for My
	// Drive.
	rootID string
	// credentialFile is the path named by ufs.credentialFile, "" when unset.
	credentialFile string
	// apiKey is the value of ufs.apiKey, "" when unset.
	apiKey string
	// readOnly says writes are refused even where the credential would allow
	// them.
	readOnly bool
}

func isGDriveURI(name string) bool {
	return strings.HasPrefix(name, gdriveFSPrefix)
}

// parseGDriveURI splits name into a driveSettings, refusing a URI this
// driver cannot honor so that a mount table typo fails at mount time.
func parseGDriveURI(name string, op types.OpType) (*driveSettings, error) {
	u, err := url.Parse(name)
	if err != nil || u.Scheme != gdriveFSScheme {
		return nil, ufserrors.NewPathError(op, name, fmt.Errorf("'%s' does not contain the gdrive: prefix", name))
	}

	// The Drive item ID is the single path element of the URI. gdrive://<id>
	// puts it in the host, gdrive:///<id> in the path, and gdrive:<id> in
	// the opaque part.
	var parts []string
	if u.Opaque != "" {
		parts = append(parts, nonEmptySplit(u.Opaque)...)
	}
	if u.Host != "" {
		parts = append(parts, u.Host)
	}
	parts = append(parts, nonEmptySplit(u.Path)...)

	settings := &driveSettings{rootID: rootName}
	switch len(parts) {
	case 0:
	case 1:
		settings.rootID = parts[0]
	default:
		return nil, ufserrors.NewPathError(op, name, fmt.Errorf("'%s' names more than one path element; the root is a single Drive item ID", name))
	}
	if settings.rootID != rootName && !driveIDPattern.MatchString(settings.rootID) {
		return nil, ufserrors.NewPathError(op, name, fmt.Errorf("'%s' is not a Google Drive item ID: it must be %q or the characters [A-Za-z0-9_-]", settings.rootID, rootName))
	}

	q := u.Query()
	for _, param := range []string{credentialFileParam, apiKeyParam, readOnlyParam} {
		if len(q[param]) > 1 {
			return nil, ufserrors.NewPathError(op, name, fmt.Errorf("parameter %q given more than once", param))
		}
	}
	for param := range q {
		if strings.HasPrefix(param, driverParamPrefix) && param != credentialFileParam && param != apiKeyParam && param != readOnlyParam {
			return nil, ufserrors.NewPathError(op, name, fmt.Errorf("unknown parameter %q, valid parameters are %q, %q and %q", param, credentialFileParam, apiKeyParam, readOnlyParam))
		}
	}
	if _, ok := q[credentialFileParam]; ok {
		settings.credentialFile = q.Get(credentialFileParam)
		if settings.credentialFile == "" {
			return nil, ufserrors.NewPathError(op, name, fmt.Errorf("parameter %q is empty, name the path of a credentials JSON file", credentialFileParam))
		}
	}
	if _, ok := q[apiKeyParam]; ok {
		settings.apiKey = q.Get(apiKeyParam)
		if settings.apiKey == "" {
			return nil, ufserrors.NewPathError(op, name, fmt.Errorf("parameter %q is empty", apiKeyParam))
		}
	}
	if _, ok := q[readOnlyParam]; ok {
		readOnly, err := strconv.ParseBool(q.Get(readOnlyParam))
		if err != nil {
			return nil, ufserrors.NewPathError(op, name, fmt.Errorf("invalid value %q for parameter %q", q.Get(readOnlyParam), readOnlyParam))
		}
		settings.readOnly = readOnly
	}

	// An API key authenticates no user, so there is no My Drive to root at;
	// only the ID of a publicly shared folder can be.
	if settings.apiKey != "" && settings.rootID == rootName {
		return nil, ufserrors.NewPathError(op, name, fmt.Errorf("ufs.apiKey requires a publicly shared folder ID: %q is not reachable without a user credential", rootName))
	}

	return settings, nil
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
