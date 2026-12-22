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

package grpcfs_test

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"testing"
)

// TestClientOpenFile checks the generalized open the client builds from Open
// and Create: a create-and-truncate writes, a read-only open reads, an
// exclusive create of an existing file is refused, and a write that would keep
// the content is unsupported rather than silently truncating.
func TestClientOpenFile(t *testing.T) {
	t.Parallel()
	client := clientOver(t, servedFS(t))

	f, err := client.OpenFile("new.txt", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatalf("OpenFile(new.txt, create) = %v, want nil", err)
	}
	if _, err := f.Write([]byte("hello")); err != nil {
		t.Fatalf("Write = %v, want nil", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close = %v, want nil", err)
	}
	if got := mustRead(t, client, "new.txt"); got != "hello" {
		t.Errorf("new.txt = %q, want hello", got)
	}

	r, err := client.OpenFile("new.txt", os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("OpenFile(new.txt, read) = %v, want nil", err)
	}
	data, err := io.ReadAll(r)
	if err != nil || string(data) != "hello" {
		t.Errorf("read through OpenFile = %q, %v, want hello", data, err)
	}
	mustClose(t, r)

	if _, err := client.OpenFile("new.txt", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644); !errors.Is(err, fs.ErrExist) {
		t.Errorf("OpenFile(new.txt, excl) = %v, want fs.ErrExist", err)
	}
	if _, err := client.OpenFile("new.txt", os.O_WRONLY, 0); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("OpenFile(new.txt, write without truncate) = %v, want errors.ErrUnsupported", err)
	}
}
