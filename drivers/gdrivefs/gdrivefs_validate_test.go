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
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cloudfra/ufs/internal/google"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/option"
)

// driveAnswers carries the status and body the fake Drive API answers each
// probe with.
type driveAnswers struct {
	aboutStatus     int
	aboutBody       string
	filesStatus     int
	filesBody       string
	filesListStatus int
	filesListBody   string
	aboutHits       *int
	filesListHits   *int
}

// fakeDriveAPI serves the endpoints validation probes: about.get, files.get
// and files.list.
func fakeDriveAPI(tb testing.TB, answers driveAnswers) *httptest.Server {
	tb.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /drive/v3/about", func(w http.ResponseWriter, _ *http.Request) {
		if answers.aboutHits != nil {
			*answers.aboutHits++
		}
		w.WriteHeader(answers.aboutStatus)
		if _, err := w.Write([]byte(answers.aboutBody)); err != nil {
			tb.Errorf("writing fake about response: %v", err)
		}
	})
	mux.HandleFunc("GET /drive/v3/files", func(w http.ResponseWriter, _ *http.Request) {
		if answers.filesListHits != nil {
			*answers.filesListHits++
		}
		w.WriteHeader(answers.filesListStatus)
		if _, err := w.Write([]byte(answers.filesListBody)); err != nil {
			tb.Errorf("writing fake files.list response: %v", err)
		}
	})
	mux.HandleFunc("GET /drive/v3/files/{id}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(answers.filesStatus)
		if _, err := w.Write([]byte(answers.filesBody)); err != nil {
			tb.Errorf("writing fake files response: %v", err)
		}
	})
	server := httptest.NewServer(mux)
	tb.Cleanup(server.Close)
	return server
}

// fakeDriveService builds a Drive client pointed at the fake answers, with
// no credentials: the fake does not check them.
func fakeDriveService(tb testing.TB, answers driveAnswers) *drive.Service {
	tb.Helper()
	server := fakeDriveAPI(tb, answers)
	svc, err := drive.NewService(tb.Context(), option.WithEndpoint(server.URL+"/drive/v3/"), option.WithoutAuthentication())
	if err != nil {
		tb.Fatalf("cannot build test Drive client: %v", err)
	}
	return svc
}

func TestValidateDriveAccess(t *testing.T) {
	folder := `{"id":"folderid","name":"Photos","mimeType":"application/vnd.google-apps.folder"}`
	pinned := []pathElement{{name: "Photos", id: "folderid"}}

	testCases := []struct {
		name      string
		answers   driveAnswers
		root      []pathElement
		source    google.Source
		wantIs    error
		contains  string
		listCalls int
	}{
		{
			name:    "user credential reaches about and the root",
			answers: driveAnswers{aboutStatus: http.StatusOK, aboutBody: `{"kind":"drive#about"}`, filesStatus: http.StatusOK, filesBody: folder},
			root:    pinned,
			source:  google.SourceADC,
		},
		{
			name:    "api key skips about and reaches the root",
			answers: driveAnswers{aboutStatus: http.StatusForbidden, aboutBody: `{"error":{"code":403,"message":"The request is missing a valid API key."}}`, filesStatus: http.StatusOK, filesBody: folder},
			root:    pinned,
			source:  google.SourceAPIKey,
		},
		{
			name:     "drive api not enabled for the project",
			answers:  driveAnswers{aboutStatus: http.StatusForbidden, aboutBody: `{"error":{"code":403,"message":"Drive API has not been used in project 1234567890 or it is not enabled.","errors":[{"domain":"usageLimits","reason":"accessNotConfigured","message":"Drive API has not been used in project 1234567890 or it is not enabled."}]}}`, filesStatus: http.StatusOK, filesBody: folder},
			root:     pinned,
			source:   google.SourceADC,
			wantIs:   ErrDriveAPINotEnabled,
			contains: "enable the Google Drive API",
		},
		{
			name:     "revoked token",
			answers:  driveAnswers{aboutStatus: http.StatusUnauthorized, aboutBody: `{"error":{"code":401,"message":"Invalid Credentials","errors":[{"domain":"global","reason":"authError","message":"Invalid Credentials"}]}}`, filesStatus: http.StatusOK, filesBody: folder},
			root:     pinned,
			source:   google.SourceADC,
			wantIs:   ErrCredentialInvalid,
			contains: "malformed, expired or revoked",
		},
		{
			name:     "scope without drive",
			answers:  driveAnswers{aboutStatus: http.StatusForbidden, aboutBody: `{"error":{"code":403,"message":"Insufficient Authentication Scopes for user user@example.com","errors":[{"domain":"global","reason":"insufficientPermissions"}]}}`, filesStatus: http.StatusOK, filesBody: folder},
			root:     pinned,
			source:   google.SourceADC,
			wantIs:   ErrCredentialScope,
			contains: "authorize with the scope",
		},
		{
			name:     "account without drive",
			answers:  driveAnswers{aboutStatus: http.StatusForbidden, aboutBody: `{"error":{"code":403,"message":"The current user is not permitted to access this feature.","errors":[{"domain":"global","reason":"userAccessNotPermitted"}]}}`, filesStatus: http.StatusOK, filesBody: folder},
			root:     pinned,
			source:   google.SourceADC,
			wantIs:   ErrAccountNoDrive,
			contains: "not licensed",
		},
		{
			name:     "pinned root missing or not shared",
			answers:  driveAnswers{aboutStatus: http.StatusOK, aboutBody: `{"kind":"drive#about"}`, filesStatus: http.StatusNotFound, filesBody: `{"error":{"code":404,"message":"File not found: id (folderid)","errors":[{"domain":"global","reason":"notFound"}]}}`},
			root:     pinned,
			source:   google.SourceADC,
			wantIs:   ErrRootNotFound,
			contains: "does not exist or is not visible",
		},
		{
			name:     "service account naming root has no My Drive",
			answers:  driveAnswers{aboutStatus: http.StatusOK, aboutBody: `{"kind":"drive#about"}`, filesStatus: http.StatusNotFound, filesBody: `{"error":{"code":404,"message":"File not found: id (root)","errors":[{"domain":"global","reason":"notFound"}]}}`},
			source:   google.SourceCredentialFile,
			wantIs:   ErrRootNotFound,
			contains: "service account has no My Drive",
		},
		{
			name:    "folder named by name is walked",
			answers: driveAnswers{aboutStatus: http.StatusOK, aboutBody: `{"kind":"drive#about"}`, filesListStatus: http.StatusOK, filesListBody: `{"files":[` + folder + `]}`},
			root:    []pathElement{{name: "Photos"}},
			source:  google.SourceADC,

			listCalls: 1,
		},
		{
			name:     "name matching nothing under My Drive",
			answers:  driveAnswers{aboutStatus: http.StatusOK, aboutBody: `{"kind":"drive#about"}`, filesListStatus: http.StatusOK, filesListBody: `{"files":[]}`},
			root:     []pathElement{{name: "Photos"}},
			source:   google.SourceADC,
			wantIs:   ErrRootNotFound,
			contains: `no folder named "Photos"`,

			listCalls: 1,
		},
		{
			name:     "name matching two folders is refused",
			answers:  driveAnswers{aboutStatus: http.StatusOK, aboutBody: `{"kind":"drive#about"}`, filesListStatus: http.StatusOK, filesListBody: `{"files":[` + folder + `,` + folder + `]}`},
			root:     []pathElement{{name: "Photos"}},
			source:   google.SourceADC,
			wantIs:   ErrRootNotFound,
			contains: "more than one folder",

			listCalls: 1,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			aboutHits, listHits := 0, 0
			answers := tc.answers
			answers.aboutHits = &aboutHits
			answers.filesListHits = &listHits
			svc := fakeDriveService(t, answers)

			err := validateDriveAccess(svc, tc.root, tc.source)
			if tc.wantIs == nil {
				if err != nil {
					t.Fatalf("got %v, want nil", err)
				}
			} else {
				if !errors.Is(err, tc.wantIs) {
					t.Fatalf("got %v, want an error wrapping %v", err, tc.wantIs)
				}
				if tc.contains != "" && !strings.Contains(err.Error(), tc.contains) {
					t.Errorf("got %q, want it to contain %q", err, tc.contains)
				}
			}
			aboutProbes := map[bool]int{true: 1, false: 0}[tc.source != google.SourceAPIKey]
			if aboutHits != aboutProbes {
				t.Errorf("about.get calls: got %d, want %d for source %v", aboutHits, aboutProbes, tc.source)
			}
			if listHits != tc.listCalls {
				t.Errorf("files.list calls: got %d, want %d", listHits, tc.listCalls)
			}
		})
	}
}

// TestNewDriveServiceWithEndpoints walks the whole bring-up: the raw token
// is introspected before Drive is called, and a mount that gets that far
// then fails on the Drive probe as an init path error.
func TestNewDriveServiceWithEndpoints(t *testing.T) {
	folder := `{"id":"folderid","name":"Photos","mimeType":"application/vnd.google-apps.folder"}`

	t.Run("raw token reaches a reachable folder", func(t *testing.T) {
		t.Setenv(accessTokenEnv, "ya29.token")
		tokenServer := fakeTokenInfo(t, http.StatusOK, `{"email":"user@example.com","scope":"https://www.googleapis.com/auth/drive.readonly"}`, nil)
		driveServer := fakeDriveAPI(t, driveAnswers{aboutStatus: http.StatusOK, aboutBody: `{"kind":"drive#about"}`, filesStatus: http.StatusOK, filesBody: folder})

		settings := &driveSettings{root: []pathElement{{name: "Photos", id: "folderid"}}}
		if _, err := newDriveServiceWithEndpoints(t.Context(), "gdrive://folderid", settings, tokenServer.URL, driveServer.URL+"/drive/v3/"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a rejected token fails before Drive is probed", func(t *testing.T) {
		t.Setenv(accessTokenEnv, "expired")
		tokenServer := fakeTokenInfo(t, http.StatusBadRequest, `{"error":"invalid_token","error_description":"Invalid Value"}`, nil)
		aboutCalled := 0
		driveServer := fakeDriveAPI(t, driveAnswers{aboutStatus: http.StatusOK, aboutBody: `{"kind":"drive#about"}`, filesStatus: http.StatusOK, filesBody: folder, aboutHits: &aboutCalled})

		settings := &driveSettings{root: []pathElement{{name: "Photos", id: "folderid"}}}
		_, err := newDriveServiceWithEndpoints(t.Context(), "gdrive://folderid", settings, tokenServer.URL, driveServer.URL+"/drive/v3/")
		if !errors.Is(err, ErrCredentialInvalid) {
			t.Fatalf("got %v, want an error wrapping %v", err, ErrCredentialInvalid)
		}
		if aboutCalled != 0 {
			t.Errorf("Drive was probed %d times, want no Drive call for a token that failed introspection", aboutCalled)
		}
	})

	t.Run("failures are init path errors on the URI", func(t *testing.T) {
		t.Setenv(accessTokenEnv, "ya29.token")
		tokenServer := fakeTokenInfo(t, http.StatusOK, `{"email":"user@example.com","scope":"https://www.googleapis.com/auth/drive.readonly"}`, nil)
		driveServer := fakeDriveAPI(t, driveAnswers{aboutStatus: http.StatusOK, aboutBody: `{"kind":"drive#about"}`, filesStatus: http.StatusNotFound, filesBody: `{"error":{"code":404,"message":"File not found: id (folderid)","errors":[{"domain":"global","reason":"notFound"}]}}`})

		settings := &driveSettings{root: []pathElement{{name: "Photos", id: "folderid"}}}
		_, err := newDriveServiceWithEndpoints(t.Context(), "gdrive://folderid", settings, tokenServer.URL, driveServer.URL+"/drive/v3/")
		var pathErr *fs.PathError
		if !errors.As(err, &pathErr) {
			t.Fatalf("got %v (%T), want an *fs.PathError", err, err)
		}
		if pathErr.Op != "init" || pathErr.Path != "gdrive://folderid" {
			t.Errorf("got op %q path %q, want op %q path %q", pathErr.Op, pathErr.Path, "init", "gdrive://folderid")
		}
		if !errors.Is(err, ErrRootNotFound) {
			t.Errorf("got %v, want an error wrapping %v", err, ErrRootNotFound)
		}
	})

	t.Run("conflicting credentials fail without any network", func(t *testing.T) {
		t.Setenv(accessTokenEnv, "ya29.token")
		settings := &driveSettings{root: []pathElement{{name: "Photos", id: "folderid"}}, apiKey: "AIzaSyTest"}
		_, err := newDriveService(t.Context(), "gdrive://folderid?ufs.apiKey=AIzaSyTest", settings)
		if err == nil || !strings.Contains(err.Error(), "cannot be combined") {
			t.Fatalf("got %v, want the conflict between the API key and the environment token", err)
		}
	})
}
