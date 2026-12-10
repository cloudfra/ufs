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

package ufs

import (
	"archive/zip"
	"bytes"
	"path/filepath"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/pathutil"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// zipTestArchive is the bytes of a zip file holding inner/file.txt.
func zipTestArchive(t *testing.T) []byte {
	t.Helper()
	var content bytes.Buffer
	zw := zip.NewWriter(&content)
	w, err := zw.Create("inner/file.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("inside")); err != nil {
		t.Fatal(err)
	}
	ufsTesting.Must(t, zw.Close())
	return content.Bytes()
}

// nativeExternalPathFS names a place of its own for every name, the way a file
// system backed by a store that is not the host does.
type nativeExternalPathFS struct {
	types.WriteFS
}

func (nativeExternalPathFS) ExternalPath(name string) string {
	return "s3://bucket/" + name
}

// TestNestFSExternalPathLocalBase asks a nest with no mount, where the answer
// is the file system below the nest's own: the host path for a local file
// system, and nothing for one that names no place outside itself.
func TestNestFSExternalPathLocalBase(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ufsTesting.Must(t, osutil.MkdirAll(filepath.Join(dir, "here")))
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "here", "file.txt"), []byte("local")))
	fsys := mustNestFS(t, dir)
	defer ufsTesting.ValidateClose(t, fsys)()

	for _, tc := range []struct{ name, want string }{
		{name: pathutil.CwdPath, want: dir},
		{name: "file.txt", want: filepath.Join(dir, "file.txt")},
		{name: "here/file.txt", want: filepath.Join(dir, "here", "file.txt")},
	} {
		if got := fsys.(types.ExternalPathGetFS).ExternalPath(tc.name); got != tc.want {
			t.Errorf("ExternalPath(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}

	memNest := mustNestFS(t, "memory://")
	defer ufsTesting.ValidateClose(t, memNest)()
	if got := memNest.(types.ExternalPathGetFS).ExternalPath("file.txt"); got != "" {
		t.Errorf("ExternalPath of a memory file system = %q, want no answer", got)
	}
}

// TestNestFSExternalPathThroughMount asks a name a mount covers: the mounted
// file system holds the levels the name is missing, so it is the one that
// answers, and the mount point stays out of the answer because the answer is
// not a path in this nest.
func TestNestFSExternalPathThroughMount(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ufsTesting.Must(t, osutil.MkdirAll(filepath.Join(dir, "here")))
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "here", "file.txt"), []byte("mounted")))
	fsys, err := NewFSBuilder("memory://").MountFS("m", mustBaseFS(t, dir)).Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	want := filepath.Join(dir, "here", "file.txt")
	if got := fsys.(types.ExternalPathGetFS).ExternalPath("m/here/file.txt"); got != want {
		t.Errorf("ExternalPath(m/here/file.txt) = %q, want %q", got, want)
	}
	// The mount point itself is the root of the mounted file system, which only
	// that file system can name.
	if got := fsys.(types.ExternalPathGetFS).ExternalPath("m"); got != dir {
		t.Errorf("ExternalPath(m) = %q, want %q, the place the mounted file system holds", got, dir)
	}
}

// TestNestFSExternalPathMountHidesBase asks a name under a mount when the file
// system below the nest could name a place for it: that place is where the
// mount stands, not where the file is, so the base must not answer.
func TestNestFSExternalPathMountHidesBase(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "file.txt"), []byte("base")))
	fsys, err := NewFSBuilder(dir).MountFS("m", mustBaseFS(t, "memory://")).Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	external := fsys.(types.ExternalPathGetFS)

	if got := external.ExternalPath("file.txt"); got != filepath.Join(dir, "file.txt") {
		t.Errorf("ExternalPath(file.txt) = %q, want the host path below %q", got, dir)
	}
	if got := external.ExternalPath("m/file.txt"); got != "" {
		t.Errorf("ExternalPath(m/file.txt) = %q, want no answer for a name the memory mount holds", got)
	}
}

// TestNestFSExternalPathArchive names the archive and a file inside it: the
// archive is a file of the host, but its content directory is a mount of an
// unpacked view that has no place on the host.
func TestNestFSExternalPathArchive(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	archive := filepath.Join(dir, "data.zip")
	ufsTesting.Must(t, osutil.WriteFile(archive, zipTestArchive(t)))
	fsys := mustNestFS(t, dir)
	defer ufsTesting.ValidateClose(t, fsys)()
	external := fsys.(types.ExternalPathGetFS)

	if got := external.ExternalPath("data.zip"); got != archive {
		t.Errorf("ExternalPath(data.zip) = %q, want %q", got, archive)
	}
	if got := external.ExternalPath("data.zip.d/inner/file.txt"); got != "" {
		t.Errorf("ExternalPath(data.zip.d/inner/file.txt) = %q, want no answer inside the archive", got)
	}
}

// TestNestFSExternalPathMountWithoutHostPath mounts a file system that refuses
// to name a place, as a mount over an unpacked archive does: the nest does not
// go looking for an answer above the mount.
func TestNestFSExternalPathMountWithoutHostPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ufsTesting.Must(t, osutil.WriteFile(filepath.Join(dir, "file.txt"), []byte("base")))
	fsys, err := NewFSBuilder(dir).
		MountFS("m", noHostPathFS{mustBaseFS(t, "memory://")}).Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	if got := fsys.(types.ExternalPathGetFS).ExternalPath("m/file.txt"); got != "" {
		t.Errorf("ExternalPath(m/file.txt) = %q, want no answer", got)
	}
}

// TestNestFSExternalPathNestedNest answers through a nest mounted in a nest:
// each level of nesting hands the name to the file system below it, and the
// answer is the innermost one that names a place.
func TestNestFSExternalPathNestedNest(t *testing.T) {
	t.Parallel()
	inner, err := NewFSBuilder("memory://").
		MountFS("deep", mustBaseFS(t, "memory://")).Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	outer, err := NewFSBuilder("memory://").MountFS("m", inner).
		MountFS("s", nativeExternalPathFS{mustBaseFS(t, "memory://")}).Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, outer)()
	external := outer.(types.ExternalPathGetFS)

	if got := external.ExternalPath("s/deep/file.txt"); got != "s3://bucket/deep/file.txt" {
		t.Errorf("ExternalPath(s/deep/file.txt) = %q, want the answer of the mount without the mount point in front", got)
	}
	if got := external.ExternalPath("m/deep/file.txt"); got != "" {
		t.Errorf("ExternalPath(m/deep/file.txt) = %q, want no answer", got)
	}
}

// TestNestFSExternalPathClosedNest and TestNestFSExternalPathInvalidName check
// the two names that are refused before any file system is asked: the interface
// reports an unknown place as the empty string, so neither reaches a mount.
func TestNestFSExternalPathClosedNest(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fsys := mustNestFS(t, dir)
	ufsTesting.Must(t, fsys.Close())
	if got := fsys.(types.ExternalPathGetFS).ExternalPath("file.txt"); got != "" {
		t.Errorf("ExternalPath of a closed nest = %q, want no answer", got)
	}
}

func TestNestFSExternalPathInvalidName(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fsys := mustNestFS(t, dir)
	defer ufsTesting.ValidateClose(t, fsys)()
	external := fsys.(types.ExternalPathGetFS)

	for _, name := range []string{"", "/", "/abs", "..", "../outside", "a/../b", "./here"} {
		if got := external.ExternalPath(name); got != "" {
			t.Errorf("ExternalPath(%q) = %q, want no answer", name, got)
		}
	}
}
