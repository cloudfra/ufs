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
	"testing"

	"github.com/cloudfra/ufs/internal/google"
)

// fakeEnv answers getenv from a map, standing in for the environment.
func fakeEnv(values map[string]string) func(string) string {
	return func(key string) string {
		return values[key]
	}
}

// TestResolveClientOptions covers what the gdrivefs wrapper adds to the
// shared chain: the environment variable the token is read from, and the
// Drive scopes on top of the credential's own options. The chain itself is
// tested in internal/google.
func TestResolveClientOptions(t *testing.T) {
	testCases := []struct {
		name       string
		settings   driveSettings
		env        map[string]string
		wantSource google.Source
		wantOpts   int
	}{
		{
			name:       "application default credentials ask for scopes only",
			settings:   driveSettings{},
			wantSource: google.SourceADC,
			wantOpts:   1,
		},
		{
			name:       "environment token",
			settings:   driveSettings{},
			env:        map[string]string{accessTokenEnv: "ya29.token"},
			wantSource: google.SourceAccessToken,
			wantOpts:   2,
		},
		{
			name:       "api key carries no scopes",
			settings:   driveSettings{apiKey: "AIzaSyTest"},
			wantSource: google.SourceAPIKey,
			wantOpts:   1,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts, source, err := resolveClientOptions(&tc.settings, fakeEnv(tc.env))
			if err != nil {
				t.Fatal(err)
			}
			if source != tc.wantSource {
				t.Errorf("got source %v, want %v", source, tc.wantSource)
			}
			if len(opts) != tc.wantOpts {
				t.Errorf("got %d client options, want %d", len(opts), tc.wantOpts)
			}
		})
	}
}

// TestCredentialParamNames pins the parameter names to the shared ones so
// gcsfs and gdrivefs cannot drift apart.
func TestCredentialParamNames(t *testing.T) {
	if credentialParam != google.ParamCredential || apiKeyParam != google.ParamAPIKey {
		t.Errorf("gdrivefs parameters %q and %q differ from the shared %q and %q",
			credentialParam, apiKeyParam, google.ParamCredential, google.ParamAPIKey)
	}
}
