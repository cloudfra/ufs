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
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/option"

	"github.com/cloudfra/ufs/internal/google"
)

// readScopes are the OAuth scopes the driver asks Google for. It requests
// the read-only Drive scope in phase one; a full Drive scope is added when
// writes land. The Drive API rejects a request whose token lacks the scope,
// so the scope the token actually carries is reported in errors.
var readScopes = []string{drive.DriveReadonlyScope}

// resolveClientOptions turns settings and the environment into the options a
// Drive client is built with. The credential chain itself — a credentials
// file, an environment token, an API key, application default credentials —
// is shared with drivers/gcsfs in internal/google; this adds the Drive
// scopes on top and names the environment variable the token comes from.
func resolveClientOptions(settings *driveSettings, getenv func(string) string) ([]option.ClientOption, google.Source, error) {
	opts, source, err := google.Resolve(google.Settings{
		CredentialFile: settings.credentialFile,
		AccessToken:    getenv(accessTokenEnv),
		APIKey:         settings.apiKey,
	})
	if err != nil {
		return nil, source, err
	}
	if source == google.SourceAPIKey {
		// An API key carries no OAuth scopes; Drive reads the mount
		// read-only with one.
		return opts, source, nil
	}
	return append(opts, option.WithScopes(readScopes...)), source, nil
}
