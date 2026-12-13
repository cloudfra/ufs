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
	"errors"
	"fmt"
	"net/http"
	"os"

	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

// newDriveService builds an authenticated Drive client for settings and
// proves before any file is touched that the credential is real, in scope
// for Drive, and can see the item named as the root. Failures are
// *fs.PathError on op init wrapping one of the sentinels in
// gdrivefs_errors.go, so a mount table answers with the reason the
// credential is unusable rather than with a failure deep in a later read.
func newDriveService(ctx context.Context, uri string, settings *driveSettings) (*drive.Service, error) {
	return newDriveServiceWithEndpoints(ctx, uri, settings, defaultTokenInfoEndpoint, "")
}

// newDriveServiceWithEndpoints is newDriveService with the Google endpoints
// replaced, the seam the tests use to hold the whole bring-up against an
// in-process fake.
func newDriveServiceWithEndpoints(ctx context.Context, uri string, settings *driveSettings, tokenInfoEndpoint string, driveEndpoint string) (*drive.Service, error) {
	clientOptions, err := resolveClientOptions(settings, os.Getenv)
	if err != nil {
		return nil, ufserrors.NewPathError(types.OpInit, uri, err)
	}
	source := credentialSourceOf(settings, os.Getenv)

	// Only a raw token can be introspected: the other paths exchange secrets
	// for a token inside the client, and their failures surface from the
	// probes below.
	if source == sourceToken {
		info, err := inspectAccessToken(ctx, tokenInfoEndpoint, os.Getenv(accessTokenEnv))
		if err != nil {
			return nil, ufserrors.NewPathError(types.OpInit, uri, err)
		}
		if err := info.checkDriveScope(); err != nil {
			return nil, ufserrors.NewPathError(types.OpInit, uri, err)
		}
	}

	if driveEndpoint != "" {
		clientOptions = append(clientOptions, option.WithEndpoint(driveEndpoint))
	}
	svc, err := drive.NewService(ctx, clientOptions...)
	if err != nil {
		return nil, ufserrors.NewPathError(types.OpInit, uri, initError(source, err))
	}

	if err := validateDriveAccess(svc, settings.rootID, source); err != nil {
		return nil, ufserrors.NewPathError(types.OpInit, uri, err)
	}
	return svc, nil
}

// validateDriveAccess proves the client can reach Drive at all, and that
// the root item is visible to it. about.get is the cheapest call that
// separates "the API is off or the scope is wrong" from "this item is
// missing"; an API key authenticates no user, so it cannot answer about.get
// and goes straight to the root probe. The calls run on the context the
// client itself was built with.
func validateDriveAccess(svc *drive.Service, rootID string, source credentialSource) error {
	if source != sourceAPIKey {
		if _, err := svc.About.Get().Fields("kind", "user", "storageQuota").Do(); err != nil {
			return mapDriveError(err)
		}
	}

	_, err := svc.Files.Get(rootID).Fields("id", "name", "mimeType").SupportsAllDrives(true).Do()
	if err == nil {
		return nil
	}
	var gerr *googleapi.Error
	if errors.As(err, &gerr) && (gerr.Code == http.StatusNotFound || gerr.Code == http.StatusForbidden) {
		// Drive answers 404 rather than 403 for items the caller may not see,
		// so existence and permission share one answer here.
		if source == sourceFile && rootID == rootName {
			return fmt.Errorf("%w: %q is not visible: a service account has no My Drive, name a shared drive or folder ID instead", ErrRootNotFound, rootID)
		}
		return fmt.Errorf("%w: %q does not exist or is not visible to these credentials", ErrRootNotFound, rootID)
	}
	return mapDriveError(err)
}
