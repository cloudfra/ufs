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
	"bytes"
	"errors"
	"io"
	"testing"

	"cloud.google.com/go/storage"
	ufsTesting "github.com/cloudfra/ufs/testing"
	"github.com/fsouza/fake-gcs-server/fakestorage"
)

// TestAbortStagedUploadOverHTTP aborts uploads against a server on the network,
// where one that is larger than a chunk is already partly stored by the time it
// is given up.
func TestAbortStagedUploadOverHTTP(t *testing.T) {
	server, err := fakestorage.NewServerWithOptions(fakestorage.Options{Scheme: "http"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Stop)
	server.CreateBucketWithOpts(fakestorage.CreateBucketOpts{Name: "b"})
	client := server.Client()
	fsys, err := makeGCSFSWithClient(t.Context(), client, "gs://b")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()

	for _, size := range []int{0, 1, minChunkSize, 3*minChunkSize + 1} {
		f, err := fsys.CreateStaged("f", 0)
		if err != nil {
			t.Fatal(err)
		}
		if size > 0 {
			if _, err := io.Copy(f, bytes.NewReader(make([]byte, size))); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.Abort(); err != nil {
			t.Errorf("Abort() after %d bytes = %v, want nil", size, err)
		}
		if _, err := client.Bucket("b").Object("f").Attrs(t.Context()); !errors.Is(err, storage.ErrObjectNotExist) {
			t.Errorf("after Abort() of %d bytes the object = %v, want it missing", size, err)
		}
	}
}
