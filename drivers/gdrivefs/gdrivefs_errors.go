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
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/cloudfra/ufs/internal/google"
	"golang.org/x/oauth2"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
)

// ErrCredentialInvalid says the credential Google was given is malformed,
// expired or revoked. The same failure is reported by the credential
// resolution shared with drivers/gcsfs, so the sentinel comes from there.
var ErrCredentialInvalid = google.ErrCredentialInvalid

// The sentinels below classify the reasons a Drive mount can fail to start.
// They are wrapped with detail, so errors.Is finds the class while the
// message still names the cause, and a caller can branch on the class to
// prompt for a new token, to widen scopes, or to point an administrator at
// the Google Workspace console.
var (
	// ErrCredentialScope says the credential is valid but its granted OAuth
	// scopes do not include Google Drive.
	ErrCredentialScope = errors.New("credentials lack Google Drive scope")
	// ErrDriveAPINotEnabled says the Google Cloud project behind the
	// credential has not enabled the Google Drive API.
	ErrDriveAPINotEnabled = errors.New("the Google Drive API is not enabled")
	// ErrAccountNoDrive says the account behind the credential is not
	// permitted to use Google Drive at all.
	ErrAccountNoDrive = errors.New("the account is not permitted to use Google Drive")
	// ErrRootNotFound says the Drive item named as the root does not exist or
	// is not visible to the credential in use.
	ErrRootNotFound = errors.New("the Drive item was not found")
)

// mapDriveError classifies a failure from the Drive API or from the OAuth
// machinery, keeping the server's own message for detail. Classification
// uses the HTTP status and googleapi's reason string; the reason spellings
// are confirmed against live responses by the gated live tests.
func mapDriveError(err error) error {
	var rerr *oauth2.RetrieveError
	if errors.As(err, &rerr) {
		return fmt.Errorf("%w: Google's token endpoint refused the credential (a revoked or expired grant cannot be used): %w", ErrCredentialInvalid, err)
	}

	var gerr *googleapi.Error
	if !errors.As(err, &gerr) {
		return err
	}

	reason := ""
	if len(gerr.Errors) > 0 {
		reason = gerr.Errors[0].Reason
	}
	switch {
	case gerr.Code == http.StatusUnauthorized || reason == "authError":
		return fmt.Errorf("%w: the access token is malformed, expired or revoked: %s", ErrCredentialInvalid, gerr.Message)
	case reason == "accessNotConfigured":
		return fmt.Errorf("%w: the Google Cloud project in use must enable the Google Drive API: %s", ErrDriveAPINotEnabled, gerr.Message)
	case gerr.Code == http.StatusForbidden && strings.Contains(gerr.Message, "not permitted to access this feature"):
		return fmt.Errorf("%w: the account is not licensed or is otherwise not permitted to use Google Drive: %s", ErrAccountNoDrive, gerr.Message)
	case gerr.Code == http.StatusForbidden && (reason == "insufficientPermissions" || strings.Contains(strings.ToLower(gerr.Message), "scope")):
		return fmt.Errorf("%w: authorize with the scope %s: %s", ErrCredentialScope, drive.DriveReadonlyScope, gerr.Message)
	}
	return err
}

// initError explains a Drive client that could not be built at all, naming
// the credential that was tried so the fix is obvious.
func initError(source google.Source, err error) error {
	if classified := mapDriveError(err); classified != err {
		return classified
	}
	switch source {
	case google.SourceADC:
		return fmt.Errorf("%w: no Google application default credentials were found; set GOOGLE_APPLICATION_CREDENTIALS, run gcloud auth application-default login, or provide ufs.credential or %s: %v", ErrCredentialInvalid, accessTokenEnv, err)
	case google.SourceCredentialFile:
		return fmt.Errorf("%w: the credentials file named by ufs.credential could not be used: %v", ErrCredentialInvalid, err)
	case google.SourceAccessToken:
		return fmt.Errorf("%w: the token in %s could not be used: %v", ErrCredentialInvalid, accessTokenEnv, err)
	default:
		return fmt.Errorf("%w: the API key could not be used: %v", ErrCredentialInvalid, err)
	}
}
