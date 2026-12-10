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

package core

import (
	"errors"
	"io/fs"
	"testing"

	ufsTesting "github.com/cloudfra/ufs/testing"
)

func TestParseLocalFSOptions(t *testing.T) {
	testCases := []struct {
		name     string
		rawQuery string
		want     localFSOptions
		wantErr  bool
	}{
		{name: "no query", rawQuery: ""},
		{name: "trash true", rawQuery: "ufs.localfs.trash=true", want: localFSOptions{trash: true}},
		{name: "trash one", rawQuery: "ufs.localfs.trash=1", want: localFSOptions{trash: true}},
		{name: "trash false", rawQuery: "ufs.localfs.trash=false"},
		{name: "misspelled parameter", rawQuery: "ufs.localfs.trsh=true", wantErr: true},
		{name: "parameter without the ufs prefix", rawQuery: "localfs.trash=true", wantErr: true},
		{name: "value that is not a bool", rawQuery: "ufs.localfs.trash=yes", wantErr: true},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseLocalFSOptions(tc.rawQuery)
			if tc.wantErr {
				if !errors.Is(err, fs.ErrInvalid) {
					t.Errorf("parseLocalFSOptions(%q) = %v, want an error matching fs.ErrInvalid", tc.rawQuery, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseLocalFSOptions(%q) = %v, want nil", tc.rawQuery, err)
			}
			if got != tc.want {
				t.Errorf("parseLocalFSOptions(%q) = %+v, want %+v", tc.rawQuery, got, tc.want)
			}
		})
	}
}

func TestLocalFSOptionsURI(t *testing.T) {
	dir := t.TempDir()
	fsys, err := makeLocalFS(dir + "?ufs.localfs.trash=true")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	uri, err := fsys.URI()
	if err != nil {
		t.Fatal(err)
	}
	if uri.RawQuery != "ufs.localfs.trash=true" {
		t.Errorf("URI() query = %q, want %q", uri.RawQuery, "ufs.localfs.trash=true")
	}
	// The URI of a file system has to open the same file system again, options
	// included, so the option must survive the trip through the URI.
	again, err := makeLocalFS(uri.String())
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, again)()
	if !again.opts.trash {
		t.Errorf("%s opened again has trash off, want it on", uri)
	}
}

func TestNewLocalFSOptions(t *testing.T) {
	dir := t.TempDir()
	fsys, err := newLocalFS(t.Context(), dir+"?ufs.localfs.trash=true")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	local, ok := fsys.(*localFS)
	if !ok {
		t.Fatalf("newLocalFS returned a %T, want *localFS", fsys)
	}
	if !local.opts.trash {
		t.Error("a file: URI with ufs.localfs.trash=true opened with trash off")
	}
}

func TestNewLocalFSInvalidOptions(t *testing.T) {
	dir := t.TempDir()
	if _, err := newLocalFS(t.Context(), dir+"?ufs.localfs.trsh=true"); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("newLocalFS with a misspelled parameter = %v, want an error matching fs.ErrInvalid", err)
	}
}
