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

package ufs_test

import (
	"errors"
	"testing"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/types"
)

// hostFS is a file system defined outside of the ufs package that reports
// host paths through [types.ExternalPathGetFS].
type hostFS struct {
	err error
}

var _ types.ExternalPathGetFS = hostFS{}

func (fsys hostFS) ExternalPath(name string) (string, error) {
	return "/host/" + name, fsys.err
}

// TestExternalPathUsesExternalPathGetFS checks that ExternalPath resolves names
// through a file system from another package that implements
// [types.ExternalPathGetFS], and passes its error on.
func TestExternalPathUsesExternalPathGetFS(t *testing.T) {
	t.Parallel()

	got, err := ufs.ExternalPath(hostFS{}, "file.txt")
	if err != nil {
		t.Fatalf("ExternalPath() = %v, want nil", err)
	}
	if want := "/host/file.txt"; got != want {
		t.Errorf("ExternalPath() = %q, want %q", got, want)
	}

	wantErr := errors.New("not on the host")
	if _, err := ufs.ExternalPath(hostFS{err: wantErr}, "file.txt"); !errors.Is(err, wantErr) {
		t.Errorf("ExternalPath() = %v, want %v", err, wantErr)
	}
}
