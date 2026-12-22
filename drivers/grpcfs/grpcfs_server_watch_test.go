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
	"context"
	"testing"
	"time"

	"github.com/cloudfra/ufs/drivers/grpcfs"
	"github.com/cloudfra/ufs/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
)

// TestServerShutdownEndsWatch checks that Shutdown ends a watch stream rather
// than waiting for its client, which would otherwise keep Shutdown, and a
// grpc.Server's GracefulStop, waiting forever.
func TestServerShutdownEndsWatch(t *testing.T) {
	t.Parallel()
	server := grpcfs.NewServer(servedFS(t))
	stream := &watchStream{ctx: t.Context(), sent: make(chan *proto.WatchResponse, 1)}
	done := make(chan error, 1)
	go func() { done <- server.Watch(&proto.WatchRequest{Name: "."}, stream) }()
	<-stream.sent // the watch is in place

	shut := make(chan struct{})
	go func() {
		server.Shutdown()
		close(shut)
	}()
	select {
	case <-shut:
	case <-time.After(10 * time.Second):
		t.Fatal("Shutdown did not return while a watch was open")
	}
	wantCode(t, <-done, codes.Unavailable)
}

// watchStream is a proto.FS_WatchServer that records what the handler sends.
type watchStream struct {
	grpc.ServerStream
	ctx  context.Context
	sent chan *proto.WatchResponse
}

func (s *watchStream) Context() context.Context { return s.ctx }

func (s *watchStream) Send(resp *proto.WatchResponse) error {
	select {
	case s.sent <- resp:
	default:
	}
	return nil
}
