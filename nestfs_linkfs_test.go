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
	"errors"
	"os"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
)

// TestNestFSLink checks that Link within one mount reaches the file system
// mounted below the nest, with the name relative to the mount, and is refused
// once the nest is closed.
func TestNestFSLink(t *testing.T) {
	t.Parallel()
	passesThrough(t, func(fsys FS) error { return fsys.(types.LinkFS).Link("m/a.txt", "m/b.txt") }, "link a.txt b.txt")
	refusedWhenClosed(t, func(fsys FS) error { return fsys.(types.LinkFS).Link("a", "b") })
}

// TestNestFSLinkAcrossMounts checks that a hard link between two mounted file
// systems is refused as unsupported, as link(2) refuses one across devices.
func TestNestFSLinkAcrossMounts(t *testing.T) {
	t.Parallel()
	fsys, err := NewFSBuilder("memory://").MountFS("a", newRecordingFS(t)).MountFS("b", newRecordingFS(t)).Build(t.Context())
	if err != nil {
		t.Fatalf("Build = %v", err)
	}
	t.Cleanup(func() { _ = fsys.Close() }) //nolint:errcheck // the test is about the call
	var linkErr *os.LinkError
	err = fsys.(types.LinkFS).Link("a/x", "b/x")
	if !errors.As(err, &linkErr) || !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Link across mounts = %v, want an *os.LinkError wrapping errors.ErrUnsupported", err)
	}
}
