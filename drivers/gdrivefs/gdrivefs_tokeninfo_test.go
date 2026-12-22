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
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeTokenInfo serves Google's token introspection shape, answering with
// the given status and body and recording the token it was asked about.
func fakeTokenInfo(tb testing.TB, status int, body string, asked *string) *httptest.Server {
	tb.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked != nil {
			*asked = r.URL.Query().Get("access_token")
		}
		w.WriteHeader(status)
		if _, err := w.Write([]byte(body)); err != nil {
			tb.Errorf("writing fake response: %v", err)
		}
	}))
	tb.Cleanup(server.Close)
	return server
}

func TestInspectAccessToken(t *testing.T) {
	t.Run("answers with the granted scopes", func(t *testing.T) {
		var asked string
		server := fakeTokenInfo(t, http.StatusOK, `{"email":"user@example.com","scope":"https://www.googleapis.com/auth/drive.readonly"}`, &asked)

		info, err := inspectAccessToken(t.Context(), server.URL, "ya29.token")
		if err != nil {
			t.Fatal(err)
		}
		if asked != "ya29.token" {
			t.Errorf("introspection asked about %q, want the token that was passed in", asked)
		}
		if info.Email != "user@example.com" {
			t.Errorf("got email %q, want user@example.com", info.Email)
		}
		if err := info.checkDriveScope(); err != nil {
			t.Errorf("checkDriveScope: %v, want nil", err)
		}
	})

	t.Run("refuses a token the endpoint rejects", func(t *testing.T) {
		server := fakeTokenInfo(t, http.StatusBadRequest, `{"error":"invalid_token","error_description":"Invalid Value"}`, nil)

		_, err := inspectAccessToken(t.Context(), server.URL, "bad")
		if !errors.Is(err, ErrCredentialInvalid) {
			t.Errorf("got %v, want an error wrapping %v", err, ErrCredentialInvalid)
		}
		if !strings.Contains(err.Error(), "Invalid Value") {
			t.Errorf("got %q, want it to carry the endpoint's description", err)
		}
	})

	t.Run("refuses a body that is not the expected JSON", func(t *testing.T) {
		server := fakeTokenInfo(t, http.StatusBadGateway, `<html>unavailable</html>`, nil)

		_, err := inspectAccessToken(t.Context(), server.URL, "tok")
		if err == nil {
			t.Fatal("want an error for a failed introspection, got nil")
		}
		if !errors.Is(err, ErrCredentialInvalid) {
			t.Errorf("got %v, want an error wrapping %v", err, ErrCredentialInvalid)
		}
	})
}

func TestCheckDriveScope(t *testing.T) {
	testCases := []struct {
		name    string
		scope   string
		wantErr bool
	}{
		{
			name:  "full drive",
			scope: "https://www.googleapis.com/auth/drive",
		},
		{
			name:  "drive read-only",
			scope: "https://www.googleapis.com/auth/drive.readonly",
		},
		{
			name:  "drive file",
			scope: "https://www.googleapis.com/auth/drive.file",
		},
		{
			name:  "drive read-only among others",
			scope: "openid email https://www.googleapis.com/auth/drive.readonly",
		},
		{
			name:    "no drive scope",
			scope:   "openid email https://www.googleapis.com/auth/calendar",
			wantErr: true,
		},
		{
			name:    "metadata scope alone cannot read content",
			scope:   "https://www.googleapis.com/auth/drive.metadata.readonly",
			wantErr: true,
		},
		{
			name:    "no scopes at all",
			scope:   "",
			wantErr: true,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			info := &tokenInfo{Scope: tc.scope}
			err := info.checkDriveScope()
			if tc.wantErr && !errors.Is(err, ErrCredentialScope) {
				t.Errorf("got %v, want an error wrapping %v", err, ErrCredentialScope)
			}
			if !tc.wantErr && err != nil {
				t.Errorf("got %v, want nil", err)
			}
		})
	}
}
