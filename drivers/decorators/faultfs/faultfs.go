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

// Package faultfs provides the "fault" file system decorator, which injects
// configurable latency and errors into the file system it wraps. Importing the
// package registers the decorator.
//
// The implementation is split by the interface each method belongs to, one file
// per interface: this one holds the decorator registration, the file-system
// value, what [types.SimpleFS] asks of it and the injection every sibling calls,
// and the siblings named faultfs_<interface>.go hold the rest.
package faultfs

import (
	"context"
	crand "crypto/rand"
	"fmt"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"sync"
	"syscall"
	"time"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var (
	_ types.FS        = (*faultFS)(nil)
	_ types.WrapperFS = (*faultFS)(nil)
)

const (
	optionName = "fault"
)

// Options controls fault injection behavior for a [faultFS] wrapper. In a
// mount spec it is the "fault" section under options:
//
//	options:
//	  - fault:
//	      latency: 100ms
//	      errorRate: 0.25
type Options struct {
	// Latency is a fixed delay added before each operation.
	Latency time.Duration `yaml:"latency,omitempty"`

	// LatencyJitter is the maximum additional random delay added on top of
	// Latency. The actual jitter for each call is drawn uniformly from
	// [0, LatencyJitter).
	LatencyJitter time.Duration `yaml:"latencyJitter,omitempty"`

	// ErrorRate is the probability [0.0, 1.0] that an operation returns an
	// injected error instead of delegating to the inner FS. Values above
	// 1.0 are clamped to 1.0; negative values are clamped to 0.0.
	ErrorRate float64 `yaml:"errorRate,omitempty"`

	// Log enables structured logging each time a fault is injected.
	Log bool `yaml:"log,omitempty"`
}

func (c Options) isZero() bool {
	return c.Latency == 0 && c.LatencyJitter == 0 && c.ErrorRate == 0
}

func (c Options) clampedErrorRate() float64 {
	switch {
	case c.ErrorRate > 1.0:
		return 1.0
	case c.ErrorRate < 0:
		return 0
	default:
		return c.ErrorRate
	}
}

func init() {
	ufs.RegisterDecorator(ufs.NewDecorator(optionName, wrap))
}

func wrap(_ context.Context, inner types.WriteFS, opts Options) (types.WriteFS, error) {
	if opts.isZero() {
		return inner, nil
	}
	return newFaultFS(inner, opts)
}

// faultErrors is a set of realistic errors that applications commonly
// encounter from file system operations.
//
// TODO: allow callers to supply a custom error set via Options.
var faultErrors = []error{
	syscall.EIO,
	syscall.ENOSPC,
	syscall.EACCES,
	syscall.EDQUOT,
	syscall.ECONNRESET,
}

func newCryptoRand() (*rand.Rand, error) {
	var seed [32]byte
	bytesRead, err := crand.Read(seed[:])
	if err != nil {
		return nil, fmt.Errorf("cannot get random seed, %w", err)
	}
	if bytesRead != 32 {
		return nil, fmt.Errorf("read less than the required 32 bytes (read %d bytes) for random seed, %+v", bytesRead, seed)
	}

	return rand.New(rand.NewChaCha8(seed)), nil //nolint:gosec // RNG is used for random jitter latency and error rates.
}

type faultFS struct {
	inner     types.WriteFS
	cfg       Options
	errorRate float64
	// mu guards rng, which is not safe for concurrent use.
	mu  sync.Mutex
	rng *rand.Rand
}

// newFaultFS wraps inner as a [types.WriteFS] that injects configurable latency and
// errors. Close always delegates to inner without fault injection.
func newFaultFS(inner types.WriteFS, cfg Options) (types.WriteFS, error) {
	rng, err := newCryptoRand()
	if err != nil {
		return nil, fmt.Errorf("cannot create faultFS, %w", err)
	}
	fsys := &faultFS{
		inner:     inner,
		cfg:       cfg,
		errorRate: cfg.clampedErrorRate(),
		rng:       rng,
	}
	if w, ok := inner.(types.Watcher); ok {
		return &watchFaultFS{faultFS: fsys, watcher: w}, nil
	}
	return fsys, nil
}

func (fsys *faultFS) maybeInjectFault(op types.OpType, name string) error {
	if err := pathutil.Validate(op, name); err != nil {
		return err
	}

	fsys.mu.Lock()
	var jitter time.Duration
	if fsys.cfg.LatencyJitter > 0 {
		jitter = time.Duration(fsys.rng.Int64N(int64(fsys.cfg.LatencyJitter)))
	}
	var fail bool
	if fsys.errorRate > 0 {
		fail = fsys.rng.Float64() < fsys.errorRate
	}
	var faultErr error
	if fail {
		faultErr = faultErrors[fsys.rng.IntN(len(faultErrors))]
	}
	fsys.mu.Unlock()

	if d := fsys.cfg.Latency + jitter; d > 0 {
		time.Sleep(d)
	}
	if fail {
		if fsys.cfg.Log {
			slog.Info("fault injected", "op", op, "path", name, "error", faultErr)
		}
		return ufserrors.NewPathError(op, name, faultErr)
	}
	return nil
}

func (fsys *faultFS) Open(name string) (fs.File, error) {
	if err := fsys.maybeInjectFault(types.OpOpen, name); err != nil {
		return nil, err
	}
	return fsys.inner.Open(name)
}

func (fsys *faultFS) Close() error {
	return fsys.inner.Close()
}
