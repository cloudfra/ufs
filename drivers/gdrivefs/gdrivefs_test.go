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
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestIsGDriveURI(t *testing.T) {
	testCases := []struct {
		name string
		want bool
	}{
		{
			name: "gdrive:",
			want: true,
		},
		{
			name: "gdrive://",
			want: true,
		},
		{
			name: "gdrive://1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms",
			want: true,
		},
		{
			name: "gs://bucket",
			want: false,
		},
		{
			name: "drive://folder",
			want: false,
		},
		{
			name: "/srv/data",
			want: false,
		},
		{
			name: "memory:",
			want: false,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := isGDriveURI(tc.name)
			if got != tc.want {
				t.Errorf("got: %t, want: %t", got, tc.want)
			}
		})
	}
}

func TestParseGDriveURI(t *testing.T) {
	testCases := []struct {
		uri         string
		want        driveSettings
		errContains string
	}{
		{
			uri:  "gdrive:",
			want: driveSettings{rootID: "root"},
		},
		{
			uri:  "gdrive://",
			want: driveSettings{rootID: "root"},
		},
		{
			uri:  "gdrive://root",
			want: driveSettings{rootID: "root"},
		},
		{
			uri:  "gdrive://1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms",
			want: driveSettings{rootID: "1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms"},
		},
		{
			uri:  "gdrive:///1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms",
			want: driveSettings{rootID: "1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms"},
		},
		{
			uri:  "gdrive:1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms",
			want: driveSettings{rootID: "1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms"},
		},
		{
			uri:  "gdrive://root?ufs.readOnly=true",
			want: driveSettings{rootID: "root", readOnly: true},
		},
		{
			uri:  "gdrive://root?ufs.readOnly=0",
			want: driveSettings{rootID: "root", readOnly: false},
		},
		{
			uri:  "gdrive://root?ufs.credentialFile=/secrets/drive.json",
			want: driveSettings{rootID: "root", credentialFile: "/secrets/drive.json"},
		},
		{
			uri:  "gdrive://folderid?ufs.apiKey=AIzaSyTest",
			want: driveSettings{rootID: "folderid", apiKey: "AIzaSyTest"},
		},
		{
			uri:  "gdrive://root?memory:=scratch",
			want: driveSettings{rootID: "root"},
		},
		{
			uri:         "gs://bucket",
			errContains: "does not contain the gdrive: prefix",
		},
		{
			uri:         "gdrive://a/b",
			errContains: "names more than one path element",
		},
		{
			uri:         "gdrive:a/b",
			errContains: "names more than one path element",
		},
		{
			uri:         "gdrive://not.an.id",
			errContains: "is not a Google Drive item ID",
		},
		{
			uri:         "gdrive://root?ufs.bogus=1",
			errContains: "unknown parameter",
		},
		{
			uri:         "gdrive://root?ufs.readOnly=maybe",
			errContains: `invalid value "maybe"`,
		},
		{
			uri:         "gdrive://root?ufs.credentialFile=",
			errContains: "is empty",
		},
		{
			uri:         "gdrive://root?ufs.apiKey=",
			errContains: "is empty",
		},
		{
			uri:         "gdrive://folderid?ufs.apiKey=a&ufs.apiKey=b",
			errContains: "given more than once",
		},
		{
			uri:         "gdrive://root?ufs.apiKey=AIzaSyTest",
			errContains: "requires a publicly shared folder ID",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.uri, func(t *testing.T) {
			t.Parallel()
			got, err := parseGDriveURI(tc.uri, "test")
			if tc.errContains != "" {
				if err == nil {
					t.Fatalf("want error containing %q, got settings %+v", tc.errContains, got)
				}
				if !strings.Contains(err.Error(), tc.errContains) {
					t.Errorf("got: %q, want contains: %q", err, tc.errContains)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if d := cmp.Diff(tc.want, *got, cmp.AllowUnexported(driveSettings{})); d != "" {
				t.Errorf("got %+v, want %+v diff(-want,+got):\n%s", *got, tc.want, d)
			}
		})
	}
}

func TestNonEmptySplit(t *testing.T) {
	testCases := []struct {
		path string
		want []string
	}{
		{
			path: "",
			want: nil,
		},
		{
			path: "/",
			want: nil,
		},
		{
			path: "/a/b",
			want: []string{"a", "b"},
		},
		{
			path: "a//b/",
			want: []string{"a", "b"},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			got := nonEmptySplit(tc.path)
			if d := cmp.Diff(tc.want, got); d != "" {
				t.Errorf("got %v, want %v diff(-want,+got):\n%s", got, tc.want, d)
			}
		})
	}
}
