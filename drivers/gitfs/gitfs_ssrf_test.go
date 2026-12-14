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

//go:build !aix && !wasip1

package gitfs

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// countingListener accepts connections on the loopback interface and counts
// them, so a test can show that a clone refused there never reached it.
func countingListener(t *testing.T) (addr string, accepted *atomic.Int32) {
	t.Helper()
	var lc net.ListenConfig
	lis, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lis.Close() }) //nolint:errcheck // the listener is only counted
	accepted = &atomic.Int32{}
	go func() {
		for {
			conn, err := lis.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = conn.Close() //nolint:errcheck // nothing is served
		}
	}()
	return lis.Addr().String(), accepted
}

// TestCloneRefusesPrivateAddresses clones from the loopback interface over
// each network transport and checks that the clone is refused with the
// private-address error, before anything reaches the address: the same
// protection an archive download has.
func TestCloneRefusesPrivateAddresses(t *testing.T) {
	t.Parallel()
	var served atomic.Int32
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		served.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(httpServer.Close)
	gitAddr, gitAccepted := countingListener(t)
	sshAddr, sshAccepted := countingListener(t)

	// ssh dials through the same restricted dialer as git://, but go-git
	// looks for an SSH agent before it dials and fails without one, so where
	// there is none (as on CI) the refusal is that error rather than the
	// dialer's; either way the address must not be reached.
	for _, tc := range []struct {
		name, uri       string
		reached         func() int32
		wantDialRefusal bool
	}{
		{"http", httpServer.URL + "/repo.git", served.Load, true},
		{"git", "git://" + gitAddr + "/repo.git", gitAccepted.Load, true},
		{"ssh", "ssh://git@" + sshAddr + "/repo.git", sshAccepted.Load, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(t.Context(), tc.uri)
			if err == nil {
				t.Fatalf("New(%q) = nil, want the clone refused", tc.uri)
			}
			if tc.wantDialRefusal && !strings.Contains(err.Error(), "is not allowed") {
				t.Errorf("New(%q) = %v, want the clone refused for a private address", tc.uri, err)
			}
			if n := tc.reached(); n != 0 {
				t.Errorf("the clone of %q reached the loopback address %d times, want 0", tc.uri, n)
			}
		})
	}
}
