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
	"io/fs"
	"strconv"
	"testing"
	"time"

	"github.com/cloudfra/ufs/drivers/types"
)

// TestClientWatch watches the served tree through the client and checks that
// changes made on the server arrive, that a burst arrives whole, and that
// closing the watch stops the hook.
func TestClientWatch(t *testing.T) {
	t.Parallel()
	inner := servedFS(t)
	client := clientOver(t, inner)

	events := make(chan string, 1024)
	closer, err := client.(types.Watcher).Watch(t.Context(), ".", func(_ types.NotifyOp, name string) {
		events <- name
	})
	if err != nil {
		t.Fatalf("Watch(.) = %v, want nil", err)
	}
	// memFS's own change bus buffers 256 events per watcher and drops the rest
	// while the watcher is busy, so the burst stays inside that: what is under
	// test is the stream carrying every change it is handed.
	const burst = 50
	for i := range burst {
		mustWrite(t, inner, "f"+strconv.Itoa(i), "x")
	}
	seen := map[string]bool{}
	deadline := time.After(10 * time.Second)
	for len(seen) < burst {
		select {
		case name := <-events:
			seen[name] = true
		case <-deadline:
			t.Fatalf("saw %d of %d changes", len(seen), burst)
		}
	}
	if err := closer.Close(); err != nil {
		t.Errorf("Close = %v, want nil", err)
	}
	mustWrite(t, inner, "after.txt", "x")
	select {
	case name := <-events:
		if name == "after.txt" {
			t.Error("the hook was called after Close returned")
		}
	default:
	}

	if _, err := client.(types.Watcher).Watch(t.Context(), "missing", func(types.NotifyOp, string) {}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Watch(missing) = %v, want fs.ErrNotExist", err)
	}
}

// notWatching hides memFS's Watch.
type notWatching struct{ types.WriteFS }

// TestClientWatchUnsupported checks that a served file system that cannot
// watch is reported as such.
func TestClientWatchUnsupported(t *testing.T) {
	t.Parallel()
	client := clientOver(t, notWatching{servedFS(t)})
	if _, err := client.(types.Watcher).Watch(t.Context(), ".", func(types.NotifyOp, string) {}); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Watch over a file system that cannot watch = %v, want errors.ErrUnsupported", err)
	}
}
