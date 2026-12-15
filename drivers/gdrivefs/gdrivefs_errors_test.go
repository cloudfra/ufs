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
	"net/http"
	"strings"
	"testing"

	"github.com/cloudfra/ufs/internal/google"
	"golang.org/x/oauth2"
	"google.golang.org/api/googleapi"
)

// TestMapDriveError pins the classification of Drive API failures. The
// bodies mirror the JSON Google returns; the live gated tests confirm the
// reason spellings against the real API.
func TestMapDriveError(t *testing.T) {
	testCases := []struct {
		name     string
		err      error
		wantIs   error
		contains string
	}{
		{
			name:     "unauthorized",
			err:      &googleapi.Error{Code: http.StatusUnauthorized, Message: "Invalid Credentials", Errors: []googleapi.ErrorItem{{Reason: "authError", Message: "Invalid Credentials"}}},
			wantIs:   ErrCredentialInvalid,
			contains: "malformed, expired or revoked",
		},
		{
			name:     "auth error without status",
			err:      &googleapi.Error{Code: http.StatusForbidden, Message: "Invalid Credentials", Errors: []googleapi.ErrorItem{{Reason: "authError"}}},
			wantIs:   ErrCredentialInvalid,
			contains: "malformed, expired or revoked",
		},
		{
			name:     "api not enabled for project",
			err:      &googleapi.Error{Code: http.StatusForbidden, Message: "Drive API has not been used in project 1234567890 or it is not enabled.", Errors: []googleapi.ErrorItem{{Reason: "accessNotConfigured"}}},
			wantIs:   ErrDriveAPINotEnabled,
			contains: "enable the Google Drive API",
		},
		{
			name:     "account without drive",
			err:      &googleapi.Error{Code: http.StatusForbidden, Message: "The current user is not permitted to access this feature."},
			wantIs:   ErrAccountNoDrive,
			contains: "not permitted to use Google Drive",
		},
		{
			name:     "missing drive scope",
			err:      &googleapi.Error{Code: http.StatusForbidden, Message: "Insufficient Authentication Scopes for user user@example.com", Errors: []googleapi.ErrorItem{{Reason: "insufficientPermissions"}}},
			wantIs:   ErrCredentialScope,
			contains: "authorize with the scope",
		},
		{
			name:   "rate limit is left for the client to retry",
			err:    &googleapi.Error{Code: http.StatusTooManyRequests, Message: "User Rate Limit Exceeded", Errors: []googleapi.ErrorItem{{Reason: "userRateLimitExceeded"}}},
			wantIs: nil,
		},
		{
			name:   "missing item is left for the probe site to name",
			err:    &googleapi.Error{Code: http.StatusNotFound, Message: "File not found: id (1BxiM)", Errors: []googleapi.ErrorItem{{Reason: "notFound"}}},
			wantIs: nil,
		},
		{
			name:     "token endpoint refusal",
			err:      &oauth2.RetrieveError{Response: &http.Response{Status: "400 Bad Request"}, Body: []byte(`{"error":"invalid_grant"}`)},
			wantIs:   ErrCredentialInvalid,
			contains: "token endpoint refused",
		},
		{
			name:   "other errors pass through",
			err:    errors.New("dial tcp: no route to host"),
			wantIs: nil,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := mapDriveError(tc.err)
			if tc.wantIs == nil {
				if got != tc.err {
					t.Errorf("want the error passed through unchanged, got %v", got)
				}
				return
			}
			if !errors.Is(got, tc.wantIs) {
				t.Errorf("got %v, want an error wrapping %v", got, tc.wantIs)
			}
			if tc.contains != "" && !strings.Contains(got.Error(), tc.contains) {
				t.Errorf("got %q, want it to contain %q", got, tc.contains)
			}
		})
	}
}

func TestInitError(t *testing.T) {
	t.Run("names the credential that was tried", func(t *testing.T) {
		cases := []struct {
			source   google.Source
			contains string
		}{
			{source: google.SourceADC, contains: "GOOGLE_APPLICATION_CREDENTIALS"},
			{source: google.SourceCredentialFile, contains: "ufs.credential"},
			{source: google.SourceAccessToken, contains: accessTokenEnv},
			{source: google.SourceAPIKey, contains: "API key"},
		}
		for _, tc := range cases {
			err := initError(tc.source, errors.New("bad credentials"))
			if !errors.Is(err, ErrCredentialInvalid) {
				t.Errorf("source %v: got %v, want an error wrapping %v", tc.source, err, ErrCredentialInvalid)
			}
			if !strings.Contains(err.Error(), tc.contains) {
				t.Errorf("source %v: got %q, want it to contain %q", tc.source, err, tc.contains)
			}
		}
	})

	t.Run("classifies an error the Drive API answered", func(t *testing.T) {
		gerr := &googleapi.Error{Code: http.StatusForbidden, Message: "Drive API has not been used in project 1234567890 or it is not enabled.", Errors: []googleapi.ErrorItem{{Reason: "accessNotConfigured"}}}
		err := initError(google.SourceADC, gerr)
		if !errors.Is(err, ErrDriveAPINotEnabled) {
			t.Errorf("got %v, want an error wrapping %v", err, ErrDriveAPINotEnabled)
		}
	})
}
