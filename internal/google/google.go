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

// Package google resolves the Google credentials the Google-backed file
// systems share, drivers/gcsfs and drivers/gdrivefs. They face the same
// credential kinds — a credentials JSON file, a raw OAuth access token, an
// API key, or the Application Default Credentials chain — and operators
// expect the same parameter names and the same order of specificity for
// each.
//
// The package turns those settings into google.golang.org/api/option
// client options, which both the Cloud Storage and the Drive client
// libraries accept; what each client does with the options, which scopes
// it asks for, and what it reports when the credential fails stay the
// driver's own choices.
package google

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"golang.org/x/oauth2"
	"google.golang.org/api/option"
)

const (
	// ParamCredential is the ufs. query parameter naming a Google
	// credentials JSON file, a service-account or authorized-user file.
	ParamCredential = "ufs.credential" //nolint:gosec // the name of a query parameter, not a secret
	// ParamAPIKey is the ufs. query parameter naming an API key, which
	// reaches only publicly shared content.
	ParamAPIKey = "ufs.apiKey" //nolint:gosec // the name of a query parameter, not a secret
)

// ErrCredentialInvalid says the credential Google was given is malformed,
// expired or revoked.
var ErrCredentialInvalid = errors.New("invalid Google credentials")

// Source names which credential path Settings chose, in order of
// specificity. Its String names the path in errors, so an operator is
// told which setting to fix.
type Source int

const (
	// SourceADC is the Google Application Default Credentials chain:
	// GOOGLE_APPLICATION_CREDENTIALS, gcloud application-default login,
	// or the attached service account on GCP.
	SourceADC Source = iota
	// SourceCredentialFile is a credentials JSON file named by
	// ParamCredential.
	SourceCredentialFile
	// SourceAccessToken is a raw OAuth access token a caller already
	// holds, from an environment variable rather than the URI because
	// URIs end up in logs and mount tables while tokens are secrets.
	SourceAccessToken
	// SourceAPIKey is an API key from ParamAPIKey, which authenticates
	// no user.
	SourceAPIKey
)

// String names the credential path in errors and test output.
func (s Source) String() string {
	switch s {
	case SourceCredentialFile:
		return ParamCredential
	case SourceAccessToken:
		return "the environment access token"
	case SourceAPIKey:
		return ParamAPIKey
	default:
		return "application default credentials"
	}
}

// Settings are the credential selections a driver read from its URI and
// environment; the fields carry values, not parameter names. AccessToken
// is a raw OAuth access token, empty when the driver has none.
type Settings struct {
	// CredentialFile is the path named by ParamCredential, "" when unset.
	CredentialFile string
	// AccessToken is a raw OAuth access token, "" when unset.
	AccessToken string
	// APIKey is the value of ParamAPIKey, "" when unset.
	APIKey string
}

// Resolve turns Settings into the client options for a Google API client,
// picking the most specific credential offered and reporting which path it
// took so the driver can name it in failures. ADC asks for no options: the
// client library runs that chain on its own. A driver appends its own
// option.WithScopes after the result, because the scopes belong to the
// API being reached.
func Resolve(settings Settings) ([]option.ClientOption, Source, error) {
	// An API key and a user credential cannot both apply: Google rejects
	// a request that carries both, so say so instead of choosing
	// silently.
	if settings.APIKey != "" && (settings.CredentialFile != "" || settings.AccessToken != "") {
		return nil, SourceADC, fmt.Errorf("%s cannot be combined with %s or %s", ParamAPIKey, ParamCredential, SourceAccessToken)
	}
	if settings.CredentialFile != "" && settings.AccessToken != "" {
		return nil, SourceADC, fmt.Errorf("%s cannot be combined with %s", ParamCredential, SourceAccessToken)
	}

	switch {
	case settings.APIKey != "":
		return []option.ClientOption{option.WithAPIKey(settings.APIKey)}, SourceAPIKey, nil
	case settings.CredentialFile != "":
		// The file is read and its credential type checked before the
		// client is built: naming the type to the client library refuses
		// a file that is not the credentials it claims to be, and reading
		// now reports an unreadable file by the name the mount table used.
		data, err := os.ReadFile(settings.CredentialFile)
		if err != nil {
			return nil, SourceCredentialFile, fmt.Errorf("%w: cannot read the credentials file named by %s: %v", ErrCredentialInvalid, ParamCredential, err)
		}
		credType, err := credentialTypeOf(data)
		if err != nil {
			return nil, SourceCredentialFile, err
		}
		return []option.ClientOption{option.WithAuthCredentialsJSON(credType, data)}, SourceCredentialFile, nil
	case settings.AccessToken != "":
		return []option.ClientOption{
			option.WithTokenSource(oauth2.StaticTokenSource(&oauth2.Token{AccessToken: settings.AccessToken})),
		}, SourceAccessToken, nil
	default:
		return nil, SourceADC, nil
	}
}

// credentialTypeOf reads the credential type a credentials JSON file
// declares and refuses types the client library will not load. Google's
// own guidance for credential files is to name the type to the client
// library instead of loading the file blind, so a file that is not what
// its name or operator claimed fails here, with a clearer message than
// the client library would give later.
func credentialTypeOf(data []byte) (option.CredentialsType, error) {
	var declared struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &declared); err != nil {
		return "", fmt.Errorf("%w: the credentials file named by %s is not a JSON credentials file: %v", ErrCredentialInvalid, ParamCredential, err)
	}
	switch credType := option.CredentialsType(declared.Type); credType {
	case option.ServiceAccount, option.AuthorizedUser, option.ImpersonatedServiceAccount, option.ExternalAccount:
		return credType, nil
	default:
		return "", fmt.Errorf("%w: the credentials file named by %s declares type %q, expected one of %q, %q, %q or %q",
			ErrCredentialInvalid, ParamCredential, declared.Type,
			option.ServiceAccount, option.AuthorizedUser, option.ImpersonatedServiceAccount, option.ExternalAccount)
	}
}
