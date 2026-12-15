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
	"strings"

	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/google"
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
	clientOptions, source, err := resolveClientOptions(settings, os.Getenv)
	if err != nil {
		return nil, ufserrors.NewPathError(types.OpInit, uri, err)
	}

	// Only a raw token can be introspected: the other paths exchange secrets
	// for a token inside the client, and their failures surface from the
	// probes below.
	if source == google.SourceAccessToken {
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

	if err := validateDriveAccess(svc, settings.root, source); err != nil {
		return nil, ufserrors.NewPathError(types.OpInit, uri, err)
	}
	return svc, nil
}

// validateDriveAccess proves the client can reach Drive at all, and that
// the folder the URI roots at is visible to it. about.get is the cheapest
// call that separates "the API is off or the scope is wrong" from "this
// folder is missing"; an API key authenticates no user, so it cannot answer
// about.get and goes straight to the root probe. The calls run on the
// context the client itself was built with.
func validateDriveAccess(svc *drive.Service, root []pathElement, source google.Source) error {
	if source != google.SourceAPIKey {
		if _, err := svc.About.Get().Fields("kind", "user", "storageQuota").Do(); err != nil {
			return mapDriveError(err)
		}
	}

	return resolveRoot(svc, root, source)
}

// resolveRoot walks the URI path the way the read path will: each element is
// either a pinned ID, checked with files.get, or a name, matched among the
// parent's children with files.list. Walking at mount time is what turns a
// root that names nothing into an init error instead of a failure on first
// read. Shared drives are matched by name through drives.list by the read
// path; validation only walks My Drive, so a shared-drive name root fails
// here until then.
func resolveRoot(svc *drive.Service, root []pathElement, source google.Source) error {
	if len(root) == 0 {
		return probeItem(svc, rootName, source)
	}
	parent := rootName
	for _, element := range root {
		if element.id != "" {
			if err := probeItem(svc, element.id, source); err != nil {
				return err
			}
			parent = element.id
			continue
		}
		id, err := findChild(svc, parent, element.name)
		if err != nil {
			return err
		}
		parent = id
	}
	return nil
}

// probeItem checks a single item is visible by ID. Drive answers 404 rather
// than 403 for items the caller may not see, so existence and permission
// share one answer.
func probeItem(svc *drive.Service, id string, source google.Source) error {
	_, err := svc.Files.Get(id).Fields("id", "name", "mimeType").SupportsAllDrives(true).Do()
	if err == nil {
		return nil
	}
	var gerr *googleapi.Error
	if errors.As(err, &gerr) && (gerr.Code == http.StatusNotFound || gerr.Code == http.StatusForbidden) {
		if source == google.SourceCredentialFile && id == rootName {
			return fmt.Errorf("%w: %q is not visible: a service account has no My Drive, name a shared drive or folder ID instead", ErrRootNotFound, rootName)
		}
		return fmt.Errorf("%w: %q does not exist or is not visible to these credentials", ErrRootNotFound, id)
	}
	return mapDriveError(err)
}

// findChild returns the ID of the child of parent named name, or reports
// ErrRootNotFound when the folder has no such child. A name that matches
// more than one child is ambiguous by the collision rules and is refused
// rather than guessed at.
func findChild(svc *drive.Service, parent, name string) (string, error) {
	query := fmt.Sprintf("'%s' in parents and name = '%s' and trashed=false", parent, escapeDriveString(name))
	r, err := svc.Files.List().Q(query).
		Fields("files(id,name,mimeType)").
		SupportsAllDrives(true).IncludeItemsFromAllDrives(true).
		PageSize(2).Do()
	if err != nil {
		return "", mapDriveError(err)
	}
	switch len(r.Files) {
	case 0:
		return "", fmt.Errorf("%w: no folder named %q is visible under this mount", ErrRootNotFound, name)
	case 1:
		return r.Files[0].Id, nil
	default:
		return "", fmt.Errorf("%w: %q names more than one folder; pin the intended one with its ID", ErrRootNotFound, name)
	}
}

// escapeDriveString quotes s for a Drive query string value, escaping the
// backslash and single quote that would otherwise end the quoted literal.
func escapeDriveString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return strings.ReplaceAll(s, "'", `\'`)
}
