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
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"google.golang.org/api/drive/v3"
)

// defaultTokenInfoEndpoint is Google's OAuth token introspection endpoint.
// Introspecting a raw access token tells whether it is malformed, expired
// or revoked, and which scopes it carries, before any Drive call is made.
const defaultTokenInfoEndpoint = "https://oauth2.googleapis.com/tokeninfo" //nolint:gosec // an endpoint URL, not a credential

// tokenInfo is the part of an introspection response this driver acts on.
type tokenInfo struct {
	// Email is the account the token acts as, "" for a token without a
	// user identity.
	Email string `json:"email"`
	// Scope is the space-separated list of granted OAuth scopes.
	Scope string `json:"scope"`
}

// inspectAccessToken asks the introspection endpoint at endpoint about the
// raw token. A token the endpoint rejects — malformed, expired or revoked —
// is reported as ErrCredentialInvalid without a Drive round trip. The token
// travels as a query parameter because that is the shape Google's
// introspection endpoint takes.
func inspectAccessToken(ctx context.Context, endpoint string, token string) (*tokenInfo, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("token introspection endpoint %q: %w", endpoint, err)
	}
	q := u.Query()
	q.Set("access_token", token)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			slog.Warn("failed to close response body", "error", err)
		}
	}()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var problem struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	// A body that is not the expected JSON leaves problem empty; the status
	// line still names the failure.
	if err := json.Unmarshal(body, &problem); err != nil {
		problem = struct {
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
		}{}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: Google rejected the access token (%s %s): %s", ErrCredentialInvalid, resp.Status, problem.Error, problem.ErrorDescription)
	}

	var info tokenInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return nil, fmt.Errorf("token introspection response: %w", err)
	}
	return &info, nil
}

// checkDriveScope reports whether the introspected token can read Drive.
// A token granted Drive metadata only would fail every content read later,
// so it is refused here with the scopes it does carry.
func (info *tokenInfo) checkDriveScope() error {
	granted := strings.Fields(info.Scope)
	for _, scope := range granted {
		switch scope {
		case drive.DriveScope, drive.DriveReadonlyScope, drive.DriveFileScope:
			return nil
		}
	}
	return fmt.Errorf("%w: the access token grants [%s], none of which can read Google Drive; authorize with the scope %s", ErrCredentialScope, strings.Join(granted, " "), drive.DriveReadonlyScope)
}
