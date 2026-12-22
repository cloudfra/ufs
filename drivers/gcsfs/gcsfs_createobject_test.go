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

package gcsfs_test

import (
	"bytes"
	"errors"
	"io/fs"
	"testing"

	"cloud.google.com/go/storage"
	"github.com/cloudfra/ufs"
	_ "github.com/cloudfra/ufs/drivers/core"
	"github.com/cloudfra/ufs/drivers/gcsfs"
	"github.com/cloudfra/ufs/drivers/types"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// newObjectFS returns gs://first/dir on the fake server, and its client. The
// object dir/c is there already.
func newObjectFS(t *testing.T) (types.WriteFS, *storage.Client) {
	t.Helper()
	client := gcsfs.CreateFakeGcsBackend(t)
	fsys, err := gcsfs.NewWithClient(t.Context(), client, "gs://first/dir")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	return fsys, client
}

func createObject(t *testing.T, fsys fs.FS, name string, content []byte, opts gcsfs.ObjectOptions) error {
	t.Helper()
	f, err := gcsfs.CreateObject(fsys, name, opts)
	if err != nil {
		t.Fatalf("CreateObject(%q) = %v, want nil", name, err)
	}
	if _, err := f.Write(content); err != nil {
		return errors.Join(err, f.Abort())
	}
	return f.Close()
}

func assertObject(t *testing.T, fsys types.WriteFS, name, want string) {
	t.Helper()
	if got, err := fsys.ReadFile(name); err != nil || string(got) != want {
		t.Errorf("ReadFile(%q) = %q, %v, want %q", name, got, err, want)
	}
}

func TestCreateObjectMetadata(t *testing.T) {
	fsys, client := newObjectFS(t)
	opts := gcsfs.ObjectOptions{ContentType: "application/json", CacheControl: "no-store"}
	if err := createObject(t, fsys, "index.json", []byte("{}"), opts); err != nil {
		t.Fatal(err)
	}
	attrs, err := client.Bucket("first").Object("dir/index.json").Attrs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if attrs.ContentType != opts.ContentType || attrs.CacheControl != opts.CacheControl {
		t.Errorf("the object has type %q and cache control %q, want %+v", attrs.ContentType, attrs.CacheControl, opts)
	}
}

func TestCreateObjectIfNotExist(t *testing.T) {
	fsys, _ := newObjectFS(t)
	opts := gcsfs.ObjectOptions{IfNotExist: true}
	if err := createObject(t, fsys, "new", []byte("first"), opts); err != nil {
		t.Errorf("writing an object that is not there = %v, want nil", err)
	}
	if err := createObject(t, fsys, "new", []byte("second"), opts); !errors.Is(err, fs.ErrExist) {
		t.Errorf("writing an object that is there = %v, want ErrExist", err)
	}
	// Larger than a chunk, so that the upload takes more than one request.
	if err := createObject(t, fsys, "new", bytes.Repeat([]byte("third"), 1<<20), opts); !errors.Is(err, fs.ErrExist) {
		t.Errorf("writing a large object over one that is there = %v, want ErrExist", err)
	}
	assertObject(t, fsys, "new", "first")
}

func TestCreateObjectIfGeneration(t *testing.T) {
	fsys, _ := newObjectFS(t)
	generation, err := gcsfs.Generation(fsys, "c")
	if err != nil || generation == 0 {
		t.Fatalf("Generation(c) = %d, %v, want a generation", generation, err)
	}
	opts := gcsfs.ObjectOptions{IfGeneration: generation}
	if err := createObject(t, fsys, "c", []byte("mine"), opts); err != nil {
		t.Errorf("replacing the generation that was read = %v, want nil", err)
	}
	if err := createObject(t, fsys, "c", []byte("stale"), opts); !errors.Is(err, gcsfs.ErrGenerationChanged) {
		t.Errorf("replacing a generation that is gone = %v, want ErrGenerationChanged", err)
	}
	if err := createObject(t, fsys, "missing", []byte("stale"), opts); !errors.Is(err, gcsfs.ErrGenerationChanged) {
		t.Errorf("replacing an object that is gone = %v, want ErrGenerationChanged", err)
	}
	assertObject(t, fsys, "c", "mine")
}

func TestCreateObjectRefused(t *testing.T) {
	fsys, _ := newObjectFS(t)
	if _, err := gcsfs.CreateObject(fsys, "f", gcsfs.ObjectOptions{IfNotExist: true, IfGeneration: 1}); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("CreateObject with both conditions = %v, want ErrInvalid", err)
	}
	if _, err := gcsfs.CreateObject(fsys, "../f", gcsfs.ObjectOptions{}); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("CreateObject(../f) = %v, want ErrInvalid", err)
	}
	if _, err := gcsfs.Generation(fsys, "missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Generation(missing) = %v, want ErrNotExist", err)
	}

	mem, err := ufs.New(t.Context(), "memory://")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, mem)()
	if _, err := gcsfs.CreateObject(mem, "f", gcsfs.ObjectOptions{}); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("CreateObject in memory = %v, want ErrUnsupported", err)
	}
	if _, err := gcsfs.Generation(mem, "f"); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Generation in memory = %v, want ErrUnsupported", err)
	}
}
