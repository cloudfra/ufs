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
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"cloud.google.com/go/storage"
	"github.com/cloudfra/ufs/internal/ufserrors"
	ufsTesting "github.com/cloudfra/ufs/testing"
	"github.com/fsouza/fake-gcs-server/fakestorage"
	"google.golang.org/api/option"
)

// contentCounter counts what a client downloads of the objects themselves,
// leaving out the JSON API that answers for attributes and listings.
type contentCounter struct {
	http.RoundTripper
	requests atomic.Int64
	bytes    atomic.Int64
}

func (c *contentCounter) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := c.RoundTripper.RoundTrip(req)
	if err != nil || strings.HasPrefix(req.URL.Path, "/storage/v1/") {
		return resp, err
	}
	c.requests.Add(1)
	resp.Body = &countedBody{ReadCloser: resp.Body, bytes: &c.bytes}
	return resp, nil
}

type countedBody struct {
	io.ReadCloser
	bytes *atomic.Int64
}

func (b *countedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.bytes.Add(int64(n))
	return n, err
}

// newCountedFS returns a file system on a bucket holding content at big.bin and
// dir/file, and the counter of what is downloaded through it.
func newCountedFS(t *testing.T, content []byte) (*gcsFS, *contentCounter, *fakestorage.Server) {
	t.Helper()
	server := fakestorage.NewServer([]fakestorage.Object{
		{ObjectAttrs: fakestorage.ObjectAttrs{BucketName: "b", Name: "big.bin"}, Content: content},
		{ObjectAttrs: fakestorage.ObjectAttrs{BucketName: "b", Name: "dir/file"}, Content: content},
	})
	t.Cleanup(server.Stop)
	counter := &contentCounter{RoundTripper: server.HTTPClient().Transport}
	client, err := storage.NewClient(t.Context(), option.WithHTTPClient(&http.Client{Transport: counter}))
	if err != nil {
		t.Fatal(err)
	}
	fsys, err := makeGCSFSWithClient(t.Context(), client, "gs://b")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ufsTesting.ValidateClose(t, fsys))
	return fsys, counter, server
}

func testContent(size int) []byte {
	return bytes.Repeat([]byte("0123456789abcdef"), size/16)
}

func TestReadDirDownloadsNothing(t *testing.T) {
	fsys, counter, _ := newCountedFS(t, testContent(1<<20))

	if _, err := fsys.ReadDir("big.bin"); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("ReadDir(big.bin) = %v, want ErrInvalid", err)
	}
	if _, err := fsys.ReadDir("missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadDir(missing) = %v, want ErrNotExist", err)
	}
	if entries, err := fsys.ReadDir("dir"); err != nil || len(entries) != 1 {
		t.Errorf("ReadDir(dir) = %v, %v, want one entry", entries, err)
	}
	if got := counter.requests.Load(); got != 0 {
		t.Errorf("ReadDir downloaded an object %d times, want 0", got)
	}
}

func TestOpenStreams(t *testing.T) {
	content := testContent(16 << 20)
	fsys, counter, _ := newCountedFS(t, content)

	f, err := fsys.Open("big.bin")
	if err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 16)
	if _, err := io.ReadFull(f, head); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Errorf("Close() = %v, want nil", err)
	}
	if !bytes.Equal(head, content[:16]) {
		t.Errorf("Read() = %q, want %q", head, content[:16])
	}
	if got := counter.bytes.Load(); got > int64(len(content))/2 {
		t.Errorf("reading 16 bytes downloaded %d bytes of %d", got, len(content))
	}
	if _, err := f.Read(head); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("Read() after Close = %v, want ErrClosed", err)
	}
}

func TestReadDownloadsOnce(t *testing.T) {
	content := testContent(1 << 20)
	reads := map[string]func(t *testing.T, fsys *gcsFS) []byte{
		"ReadFile": func(t *testing.T, fsys *gcsFS) []byte {
			got, err := fsys.ReadFile("big.bin")
			if err != nil {
				t.Fatal(err)
			}
			return got
		},
		"ReadAll": func(t *testing.T, fsys *gcsFS) []byte {
			f, err := fsys.Open("big.bin")
			if err != nil {
				t.Fatal(err)
			}
			defer ufsTesting.ValidateClose(t, f)()
			got, err := io.ReadAll(f)
			if err != nil {
				t.Fatal(err)
			}
			return got
		},
		"ReadAt in parallel": func(t *testing.T, fsys *gcsFS) []byte {
			f, err := fsys.Open("big.bin")
			if err != nil {
				t.Fatal(err)
			}
			defer ufsTesting.ValidateClose(t, f)()
			got := make([]byte, len(content))
			var wg sync.WaitGroup
			for half := range 2 {
				wg.Go(func() {
					off := half * len(got) / 2
					if _, err := f.(io.ReaderAt).ReadAt(got[off:off+len(got)/2], int64(off)); err != nil && err != io.EOF {
						t.Errorf("ReadAt(%d) = %v", off, err)
					}
				})
			}
			wg.Wait()
			return got
		},
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			fsys, counter, _ := newCountedFS(t, content)
			if got := read(t, fsys); !bytes.Equal(got, content) {
				t.Errorf("read %d bytes that differ from the %d written", len(got), len(content))
			}
			if got := counter.requests.Load(); got != 1 {
				t.Errorf("the object was downloaded %d times, want once", got)
			}
		})
	}
}

func TestSeekAfterRead(t *testing.T) {
	content := testContent(1 << 10)
	fsys, _, _ := newCountedFS(t, content)
	f, err := fsys.Open("big.bin")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, f)()
	if _, err := io.CopyN(io.Discard, f, 100); err != nil {
		t.Fatal(err)
	}
	seeker := f.(io.Seeker)
	if pos, err := seeker.Seek(-10, io.SeekEnd); err != nil || pos != int64(len(content)-10) {
		t.Fatalf("Seek(-10, SeekEnd) = %d, %v, want %d", pos, err, len(content)-10)
	}
	if got, err := io.ReadAll(f); err != nil || !bytes.Equal(got, content[len(content)-10:]) {
		t.Errorf("the last 10 bytes = %q, %v, want %q", got, err, content[len(content)-10:])
	}
	if _, err := seeker.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(f); err != nil || !bytes.Equal(got, content) {
		t.Errorf("the content after seeking back = %d bytes, %v, want all %d", len(got), err, len(content))
	}
}

func TestReadAtNegativeOffset(t *testing.T) {
	fsys, _, _ := newCountedFS(t, testContent(32))
	f, err := fsys.Open("big.bin")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, f)()
	_, err = f.(io.ReaderAt).ReadAt(make([]byte, 1), -1)
	if pathErr, ok := errors.AsType[*fs.PathError](err); !ok || !errors.Is(pathErr, fs.ErrInvalid) {
		t.Errorf("ReadAt(-1) = %v, want an *fs.PathError matching ErrInvalid", err)
	}
}

// brokenClose fails the Close of every object download.
type brokenClose struct{ http.RoundTripper }

func (tr brokenClose) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := tr.RoundTripper.RoundTrip(req)
	if err == nil && !strings.HasPrefix(req.URL.Path, "/storage/v1/") {
		resp.Body = &brokenCloseBody{resp.Body}
	}
	return resp, err
}

type brokenCloseBody struct{ io.ReadCloser }

func (b *brokenCloseBody) Close() error {
	return ufserrors.Join(errBroken, b.ReadCloser.Close())
}

var errBroken = errors.New("the connection broke")

func TestCloseErrorNamesTheFile(t *testing.T) {
	fsys, counter, _ := newCountedFS(t, testContent(32))
	counter.RoundTripper = brokenClose{counter.RoundTripper}

	_, err := fsys.ReadFile("big.bin")
	pathErr, ok := errors.AsType[*fs.PathError](err)
	if !ok || pathErr.Path != "big.bin" || !errors.Is(pathErr.Err, errBroken) {
		t.Errorf("ReadFile() = %v, want an *fs.PathError on big.bin wrapping %v", err, errBroken)
	}
}

func TestReadOneGeneration(t *testing.T) {
	content := testContent(4 << 20)
	fsys, _, server := newCountedFS(t, content)
	f, err := fsys.Open("big.bin")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, f)()
	if _, err := io.CopyN(io.Discard, f, 1); err != nil {
		t.Fatal(err)
	}
	server.CreateObject(fakestorage.Object{
		ObjectAttrs: fakestorage.ObjectAttrs{BucketName: "b", Name: "big.bin"},
		Content:     bytes.ToUpper(content),
	})
	if got, err := io.ReadAll(f); err != nil || !bytes.Equal(got, content[1:]) {
		t.Errorf("the rest of an object replaced while open = %d bytes, %v, want the %d of the object opened", len(got), err, len(content)-1)
	}
}

func TestTrailingSlash(t *testing.T) {
	client := CreateFakeGcsBackend(t)
	fsys, err := makeGCSFSWithClient(t.Context(), client, "gs://first/dir/")
	if err != nil {
		t.Fatal(err)
	}
	defer ufsTesting.ValidateClose(t, fsys)()
	if entries, err := fsys.ReadDir("."); err != nil || len(entries) != 4 {
		t.Errorf("ReadDir(.) of gs://first/dir/ = %v, %v, want the 4 entries of gs://first/dir", entries, err)
	}
}
