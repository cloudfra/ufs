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

package gdrivefs

import (
	"encoding/json"
	"fmt"
	"os"

	"golang.org/x/oauth2"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/option"
)

// readScopes are the OAuth scopes the driver asks Google for. It requests
// the read-only Drive scope in phase one; a full Drive scope is added when
// writes land. The Drive API rejects a request whose token lacks the scope,
// so the scope the token actually carries is reported in errors.
var readScopes = []string{drive.DriveReadonlyScope}

// credentialSource names which of the four credential paths a settings chose,
// in order of specificity.
type credentialSource int

const (
	// sourceNone is the Application Default Credentials chain: whatever Google
	// is configured with (GOOGLE_APPLICATION_CREDENTIALS, gcloud, or the
	// attached service account on GCP).
	sourceNone credentialSource = iota
	// sourceFile is a credentials JSON file named by ufs.credentialFile.
	sourceFile
	// sourceToken is a raw OAuth access token from accessTokenEnv.
	sourceToken
	// sourceAPIKey is an API key from ufs.apiKey, for public folders.
	sourceAPIKey
)

// String names the credential path in errors and test output.
func (s credentialSource) String() string {
	switch s {
	case sourceFile:
		return credentialFileParam
	case sourceToken:
		return accessTokenEnv
	case sourceAPIKey:
		return apiKeyParam
	default:
		return "application default credentials"
	}
}

// resolveClientOptions turns settings and the environment into the options a
// Drive client is built with, picking the most specific credential offered.
func resolveClientOptions(settings *driveSettings, getenv func(string) string) ([]option.ClientOption, error) {
	// An API key and a user credential cannot both apply: Google rejects a
	// request that carries both, so say so instead of choosing silently.
	if settings.apiKey != "" && (settings.credentialFile != "" || getenv(accessTokenEnv) != "") {
		return nil, fmt.Errorf("ufs.apiKey cannot be combined with %s or ufs.credentialFile", accessTokenEnv)
	}
	if settings.credentialFile != "" && getenv(accessTokenEnv) != "" {
		return nil, fmt.Errorf("ufs.credentialFile cannot be combined with %s", accessTokenEnv)
	}

	switch {
	case settings.apiKey != "":
		return []option.ClientOption{option.WithAPIKey(settings.apiKey)}, nil
	case settings.credentialFile != "":
		// The file is read and its credential type checked before the client
		// is built: naming the type to the client library refuses a file that
		// is not the credentials it claims to be, and reading now reports an
		// unreadable file by the name the mount table used.
		data, err := os.ReadFile(settings.credentialFile)
		if err != nil {
			return nil, fmt.Errorf("%w: cannot read the credentials file named by %s: %v", ErrCredentialInvalid, credentialFileParam, err)
		}
		credType, err := credentialTypeOf(data)
		if err != nil {
			return nil, err
		}
		return []option.ClientOption{
			option.WithAuthCredentialsJSON(credType, data),
			option.WithScopes(readScopes...),
		}, nil
	case getenv(accessTokenEnv) != "":
		return []option.ClientOption{
			option.WithTokenSource(oauth2.StaticTokenSource(&oauth2.Token{AccessToken: getenv(accessTokenEnv)})),
		}, nil
	default:
		return []option.ClientOption{option.WithScopes(readScopes...)}, nil
	}
}

// credentialSourceOf reports which credential path resolveClientOptions
// would take, so validation can look at the right one.
func credentialSourceOf(settings *driveSettings, getenv func(string) string) credentialSource {
	switch {
	case settings.apiKey != "":
		return sourceAPIKey
	case settings.credentialFile != "":
		return sourceFile
	case getenv(accessTokenEnv) != "":
		return sourceToken
	default:
		return sourceNone
	}
}

// credentialTypeOf reads the credential type a credentials JSON file
// declares and refuses types this driver will not load. Google's own
// guidance for credential files is to name the type to the client library
// instead of loading the file blind, so a file that is not what its name
// or operator claimed fails here, with a clearer message than the client
// library would give later.
func credentialTypeOf(data []byte) (option.CredentialsType, error) {
	var declared struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &declared); err != nil {
		return "", fmt.Errorf("%w: the credentials file named by %s is not a JSON credentials file: %v", ErrCredentialInvalid, credentialFileParam, err)
	}
	switch credType := option.CredentialsType(declared.Type); credType {
	case option.ServiceAccount, option.AuthorizedUser, option.ImpersonatedServiceAccount, option.ExternalAccount:
		return credType, nil
	default:
		return "", fmt.Errorf("%w: the credentials file named by %s declares type %q, expected one of %q, %q, %q or %q",
			ErrCredentialInvalid, credentialFileParam, declared.Type,
			option.ServiceAccount, option.AuthorizedUser, option.ImpersonatedServiceAccount, option.ExternalAccount)
	}
}
