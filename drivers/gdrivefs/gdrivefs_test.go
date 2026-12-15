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
	// A Drive ID in examples: 32 characters of the base64url alphabet.
	const id = "1AbCdEfGhIjKl234567890abcdefghij"
	testCases := []struct {
		uri         string
		want        driveSettings
		errContains string
	}{
		{
			uri:  "gdrive:",
			want: driveSettings{},
		},
		{
			uri:  "gdrive://",
			want: driveSettings{},
		},
		{
			uri:  "gdrive://root",
			want: driveSettings{root: []pathElement{{name: "root"}}},
		},
		{
			uri:  "gdrive://Reports/2026",
			want: driveSettings{root: []pathElement{{name: "Reports"}, {name: "2026"}}},
		},
		{
			uri:  "gdrive:///Reports/2026",
			want: driveSettings{root: []pathElement{{name: "Reports"}, {name: "2026"}}},
		},
		{
			uri:  "gdrive:Reports/2026",
			want: driveSettings{root: []pathElement{{name: "Reports"}, {name: "2026"}}},
		},
		{
			uri:  "gdrive://My%20Reports",
			want: driveSettings{root: []pathElement{{name: "My Reports"}}},
		},
		{
			uri:  "gdrive://Reports." + id + "/2026",
			want: driveSettings{root: []pathElement{{name: "Reports", id: id}, {name: "2026"}}},
		},
		{
			uri:  "gdrive://Budget.xlsx",
			want: driveSettings{root: []pathElement{{name: "Budget.xlsx"}}},
		},
		{
			uri:  "gdrive://1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms",
			want: driveSettings{root: []pathElement{{name: "1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms"}}},
		},
		{
			uri:  "gdrive://root?ufs.readOnly=true",
			want: driveSettings{root: []pathElement{{name: "root"}}, readOnly: true},
		},
		{
			uri:  "gdrive://root?ufs.readOnly=0",
			want: driveSettings{root: []pathElement{{name: "root"}}, readOnly: false},
		},
		{
			uri:  "gdrive://root?ufs.credential=/secrets/drive.json",
			want: driveSettings{root: []pathElement{{name: "root"}}, credentialFile: "/secrets/drive.json"},
		},
		{
			uri:  "gdrive://Shared." + id + "?ufs.apiKey=AIzaSyTest",
			want: driveSettings{root: []pathElement{{name: "Shared", id: id}}, apiKey: "AIzaSyTest"},
		},
		{
			uri:         "gdrive://root?memory:=scratch",
			errContains: "unknown parameters",
		},
		{
			uri:  "gdrive://?ufs.gdrive.expandTypes=xlsx,csv",
			want: driveSettings{expandTypes: []string{"xlsx", "csv"}},
		},
		{
			uri:         "gs://bucket",
			errContains: "does not contain the gdrive: prefix",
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
			uri:         "gdrive://root?ufs.credential=",
			errContains: "is empty",
		},
		{
			uri:         "gdrive://root?ufs.apiKey=",
			errContains: "is empty",
		},
		{
			uri:         "gdrive://root?ufs.gdrive.expandTypes=xlsx,",
			errContains: "empty format name",
		},
		{
			// uri.RemoveParameter reads a parameter written without a
			// value as switched on, and takes a repeated one once.
			uri:  "gdrive://root?ufs.readOnly&ufs.credential=/a&ufs.credential=/b",
			want: driveSettings{root: []pathElement{{name: "root"}}, readOnly: true, credentialFile: "/a"},
		},
		{
			uri:         "gdrive://root?ufs.apiKey=AIzaSyTest",
			errContains: "requires each root element to pin a publicly shared ID",
		},
		{
			uri:         "gdrive://?ufs.apiKey=AIzaSyTest",
			errContains: "no My Drive to root at",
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
			if d := cmp.Diff(tc.want, *got, cmp.AllowUnexported(driveSettings{}, pathElement{})); d != "" {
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
