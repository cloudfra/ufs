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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/api/option"
)

// fakeEnv answers getenv from a map, standing in for the environment.
func fakeEnv(values map[string]string) func(string) string {
	return func(key string) string {
		return values[key]
	}
}

// notCredentialsFile writes a file that is not credentials and names it.
func notCredentialsFile(tb testing.TB) string {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "not-credentials.json")
	if err := os.WriteFile(path, []byte(`<html>not a credential</html>`), 0o600); err != nil {
		tb.Fatal(err)
	}
	return path
}

func TestCredentialSourceOf(t *testing.T) {
	testCases := []struct {
		name     string
		settings driveSettings
		env      map[string]string
		want     credentialSource
	}{
		{
			name:     "nothing set falls back to application default credentials",
			settings: driveSettings{rootID: "root"},
			env:      nil,
			want:     sourceNone,
		},
		{
			name:     "credential file",
			settings: driveSettings{rootID: "root", credentialFile: "/secrets/drive.json"},
			env:      nil,
			want:     sourceFile,
		},
		{
			name:     "environment token",
			settings: driveSettings{rootID: "root"},
			env:      map[string]string{accessTokenEnv: "ya29.token"},
			want:     sourceToken,
		},
		{
			name:     "api key",
			settings: driveSettings{rootID: "folderid", apiKey: "AIzaSyTest"},
			env:      nil,
			want:     sourceAPIKey,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := credentialSourceOf(&tc.settings, fakeEnv(tc.env))
			if got != tc.want {
				t.Errorf("got: %v, want: %v", got, tc.want)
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

func TestResolveClientOptions(t *testing.T) {
	t.Run("each source builds options", func(t *testing.T) {
		credentialsFile := filepath.Join(t.TempDir(), "drive.json")
		if err := os.WriteFile(credentialsFile, []byte(`{"type":"service_account"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		settings := []*driveSettings{
			{rootID: "root"},
			{rootID: "root", credentialFile: credentialsFile},
			{rootID: "root"},
			{rootID: "folderid", apiKey: "AIzaSyTest"},
		}
		envs := []map[string]string{
			nil,
			nil,
			{accessTokenEnv: "ya29.token"},
			nil,
		}
		for i, setting := range settings {
			opts, err := resolveClientOptions(setting, fakeEnv(envs[i]))
			if err != nil {
				t.Fatalf("case %d: %v", i, err)
			}
			if len(opts) == 0 {
				t.Errorf("case %d: no client options returned", i)
			}
		}
	})

	testCases := []struct {
		name        string
		settings    driveSettings
		env         map[string]string
		errContains string
	}{
		{
			name:        "api key with credential file",
			settings:    driveSettings{rootID: "folderid", apiKey: "AIzaSyTest", credentialFile: "/secrets/drive.json"},
			errContains: "ufs.apiKey cannot be combined",
		},
		{
			name:        "api key with environment token",
			settings:    driveSettings{rootID: "folderid", apiKey: "AIzaSyTest"},
			env:         map[string]string{accessTokenEnv: "ya29.token"},
			errContains: "ufs.apiKey cannot be combined",
		},
		{
			name:        "credential file with environment token",
			settings:    driveSettings{rootID: "root", credentialFile: "/secrets/drive.json"},
			env:         map[string]string{accessTokenEnv: "ya29.token"},
			errContains: "ufs.credentialFile cannot be combined",
		},
		{
			name:        "credentials file that cannot be read",
			settings:    driveSettings{rootID: "root", credentialFile: "/secrets/missing.json"},
			errContains: "cannot read the credentials file",
		},
		{
			name:        "credentials file that is not a credentials file",
			settings:    driveSettings{rootID: "root", credentialFile: notCredentialsFile(t)},
			errContains: "is not a JSON credentials file",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := resolveClientOptions(&tc.settings, fakeEnv(tc.env))
			if err == nil {
				t.Fatalf("want error containing %q, got nil", tc.errContains)
			}
			if !strings.Contains(err.Error(), tc.errContains) {
				t.Errorf("got: %q, want contains: %q", err, tc.errContains)
			}
		})
	}
}
