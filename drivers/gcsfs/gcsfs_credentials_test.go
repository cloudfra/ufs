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

package gcsfs

import (
	"strings"
	"testing"
)

// TestMakeGCSFSCredentialParameters covers the ufs.credential and
// ufs.apiKey parameters of a gs:// URI. Every failure below happens in
// credential resolution, before any storage client is built, so the test
// never reaches Google.
func TestMakeGCSFSCredentialParameters(t *testing.T) {
	testCases := []struct {
		uri         string
		errContains string
	}{
		{
			uri:         "gs://bucket?ufs.credential=",
			errContains: "is empty",
		},
		{
			uri:         "gs://bucket?ufs.apiKey=",
			errContains: "is empty",
		},
		{
			uri:         "gs://bucket?ufs.credential=/nonexistent/drive.json",
			errContains: "cannot read the credentials file",
		},
		{
			uri:         "gs://bucket?ufs.credential=/secrets/drive.json&ufs.apiKey=AIzaSyTest",
			errContains: "cannot be combined",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.uri, func(t *testing.T) {
			t.Parallel()
			fsys, err := makeGCSFS(t.Context(), tc.uri)
			if err == nil {
				if cerr := fsys.Close(); cerr != nil {
					t.Errorf("closing the file system that should have been refused: %v", cerr)
				}
				t.Fatalf("want error containing %q, got nil", tc.errContains)
			}
			if !strings.Contains(err.Error(), tc.errContains) {
				t.Errorf("got: %q, want contains: %q", err, tc.errContains)
			}
		})
	}
}
