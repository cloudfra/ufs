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
		name string
		uri  string
		want localFSOptions
		// wantURI is the name that comes back: the same name with the
		// parameters of localFS taken out of it.
		wantURI string
		wantErr bool
	}{
		{name: "no query", uri: "/data", wantURI: "/data"},
		{name: "trash true", uri: "/data?ufs.localfs.trash=true", want: localFSOptions{trash: true}, wantURI: "/data"},
		{name: "trash one", uri: "/data?ufs.localfs.trash=1", want: localFSOptions{trash: true}, wantURI: "/data"},
		{name: "trash false", uri: "/data?ufs.localfs.trash=false", wantURI: "/data"},
		{name: "trash without a value", uri: "/data?ufs.localfs.trash", want: localFSOptions{trash: true}, wantURI: "/data"},
		{name: "the file scheme", uri: "file:///data?ufs.localfs.trash=true", want: localFSOptions{trash: true}, wantURI: "file:///data"},
		{name: "misspelled parameter", uri: "/data?ufs.localfs.trsh=true", wantErr: true},
		{name: "parameter without the ufs prefix", uri: "/data?localfs.trash=true", wantErr: true},
		{name: "a parameter that is not an option", uri: "/data?x=1&ufs.localfs.trash=true", wantErr: true},
		{name: "value that is not a bool", uri: "/data?ufs.localfs.trash=yes", wantErr: true},
		{name: "trash unavailable delete", uri: "/data?ufs.localfs.trash=true&ufs.localfs.trashUnavailable=delete", want: localFSOptions{trash: true, trashUnavailable: trashOnUnavailableDelete}, wantURI: "/data"},
		// The default is the choice that reports an error, so naming it changes
		// nothing and leaving it out is the same as naming it.
		{name: "trash unavailable error", uri: "/data?ufs.localfs.trash=true&ufs.localfs.trashUnavailable=error", want: localFSOptions{trash: true}, wantURI: "/data"},
		{name: "trash unavailable without trash", uri: "/data?ufs.localfs.trashUnavailable=delete", want: localFSOptions{trashUnavailable: trashOnUnavailableDelete}, wantURI: "/data"},
		{name: "trash unavailable without a value", uri: "/data?ufs.localfs.trashUnavailable", wantErr: true},
		{name: "trash unavailable naming no choice", uri: "/data?ufs.localfs.trashUnavailable=nuke", wantErr: true},
		{name: "trash unavailable misspelled", uri: "/data?ufs.localfs.trashUnavailble=delete", wantErr: true},
		// A name that is not written as a URL keeps every byte of its path,
		// escaping included: only the query of the name is read.
		{name: "a path holding a percent sign", uri: "/data%20dir", wantURI: "/data%20dir"},
		{name: "a path holding a fragment", uri: "/data#one", wantURI: "/data#one"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			uri, got, err := parseLocalFSOptions(tc.uri)
			if tc.wantErr {
				if !errors.Is(err, fs.ErrInvalid) {
					t.Errorf("parseLocalFSOptions(%q) = %v, want an error matching fs.ErrInvalid", tc.uri, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseLocalFSOptions(%q) = %v, want nil", tc.uri, err)
			}
			if got != tc.want {
				t.Errorf("parseLocalFSOptions(%q) = %+v, want %+v", tc.uri, got, tc.want)
			}
			if uri != tc.wantURI {
				t.Errorf("parseLocalFSOptions(%q) = the name %q, want %q", tc.uri, uri, tc.wantURI)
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

// TestLocalFSTrashUnavailableURI covers the trip back out of the options: a
// file system opened with the choice that deletes rather than errors reports it
// in its URI and opens again with it still set.
func TestLocalFSTrashUnavailableURI(t *testing.T) {
	dir := t.TempDir()
	fsys, err := makeLocalFS(dir + "?" + trashParam + "=true&" + trashUnavailableParam + "=delete")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	uri, err := fsys.URI()
	if err != nil {
		t.Fatal(err)
	}
	want := "ufs.localfs.trash=true&ufs.localfs.trashUnavailable=delete"
	if uri.RawQuery != want {
		t.Errorf("URI() query = %q, want %q", uri.RawQuery, want)
	}
	again, err := makeLocalFS(uri.String())
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, again)()
	if again.opts.trashUnavailable != trashOnUnavailableDelete {
		t.Errorf("%s opened again has trash unavailable %q, want %q", uri, again.opts.trashUnavailable, trashOnUnavailableDelete)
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
