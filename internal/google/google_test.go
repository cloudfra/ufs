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

package google

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/api/option"
)

// notCredentialsFile writes a file that is not credentials and names it.
func notCredentialsFile(tb testing.TB) string {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "not-credentials.json")
	if err := os.WriteFile(path, []byte(`<html>not a credential</html>`), 0o600); err != nil {
		tb.Fatal(err)
	}
	return path
}

func TestResolve(t *testing.T) {
	t.Run("each source builds options and names itself", func(t *testing.T) {
		credentialsFile := filepath.Join(t.TempDir(), "drive.json")
		if err := os.WriteFile(credentialsFile, []byte(`{"type":"service_account"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		settings := []Settings{
			{},
			{CredentialFile: credentialsFile},
			{AccessToken: "ya29.token"},
			{APIKey: "AIzaSyTest"},
		}
		want := []Source{SourceADC, SourceCredentialFile, SourceAccessToken, SourceAPIKey}
		for i, setting := range settings {
			opts, source, err := Resolve(setting)
			if err != nil {
				t.Fatalf("case %d: %v", i, err)
			}
			if source != want[i] {
				t.Errorf("case %d: got source %v, want %v", i, source, want[i])
			}
			// ADC is the client library's own chain, so it asks for no
			// options; every other path must hand the client something.
			if setting.CredentialFile+setting.AccessToken+setting.APIKey != "" && len(opts) == 0 {
				t.Errorf("case %d: no client options returned", i)
			}
		}
	})

	testCases := []struct {
		name        string
		settings    Settings
		errContains string
	}{
		{
			name:        "api key with credential file",
			settings:    Settings{APIKey: "AIzaSyTest", CredentialFile: "/secrets/drive.json"},
			errContains: "ufs.apiKey cannot be combined",
		},
		{
			name:        "api key with environment token",
			settings:    Settings{APIKey: "AIzaSyTest", AccessToken: "ya29.token"},
			errContains: "ufs.apiKey cannot be combined",
		},
		{
			name:        "credential file with environment token",
			settings:    Settings{CredentialFile: "/secrets/drive.json", AccessToken: "ya29.token"},
			errContains: "ufs.credential cannot be combined",
		},
		{
			name:        "credentials file that cannot be read",
			settings:    Settings{CredentialFile: "/secrets/missing.json"},
			errContains: "cannot read the credentials file",
		},
		{
			name:        "credentials file that is not a credentials file",
			settings:    Settings{CredentialFile: notCredentialsFile(t)},
			errContains: "is not a JSON credentials file",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, err := Resolve(tc.settings)
			if err == nil {
				t.Fatalf("want error containing %q, got nil", tc.errContains)
			}
			if !strings.Contains(err.Error(), tc.errContains) {
				t.Errorf("got: %q, want contains: %q", err, tc.errContains)
			}
		})
	}
}

func TestCredentialTypeOf(t *testing.T) {
	testCases := []struct {
		name    string
		json    string
		want    option.CredentialsType
		wantErr bool
	}{
		{
			name: "service account",
			json: `{"type":"service_account","client_email":"sa@project.iam.gserviceaccount.com"}`,
			want: option.ServiceAccount,
		},
		{
			name: "authorized user",
			json: `{"type":"authorized_user","client_id":"x","client_secret":"y","refresh_token":"z"}`,
			want: option.AuthorizedUser,
		},
		{
			name: "external account",
			json: `{"type":"external_account"}`,
			want: option.ExternalAccount,
		},
		{
			name:    "not JSON at all",
			json:    `<html>not a credential</html>`,
			wantErr: true,
		},
		{
			name:    "type missing",
			json:    `{"client_email":"sa@project.iam.gserviceaccount.com"}`,
			wantErr: true,
		},
		{
			name:    "type not accepted",
			json:    `{"type":"gdch_service_account"}`,
			wantErr: true,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := credentialTypeOf([]byte(tc.json))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("want an error, got type %q", got)
				}
				if !errors.Is(err, ErrCredentialInvalid) {
					t.Errorf("got %v, want an error wrapping %v", err, ErrCredentialInvalid)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got: %q, want: %q", got, tc.want)
			}
		})
	}
}
