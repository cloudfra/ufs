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

package telemetryfs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/core"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

const (
	memFSName = "memory://test"
)

var both = Options{Traces: true, Metrics: true}

// recorder collects what a decorated file system reports.
type recorder struct {
	spans  *tracetest.SpanRecorder
	reader *sdkmetric.ManualReader
	tp     *sdktrace.TracerProvider
	mp     *sdkmetric.MeterProvider
}

func newRecorder() *recorder {
	spans := tracetest.NewSpanRecorder()
	reader := sdkmetric.NewManualReader()
	return &recorder{
		spans:  spans,
		reader: reader,
		tp:     sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans)),
		mp:     sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)),
	}
}

// wrap decorates inner so that it reports to r.
func (r *recorder) wrap(ctx context.Context, t testing.TB, inner types.WriteFS, opts Options) types.WriteFS {
	t.Helper()
	fsys, err := newTelemetryFS(ctx, inner, opts, r.tp, r.mp)
	if err != nil {
		t.Fatalf("newTelemetryFS() = %v, want nil", err)
	}
	return fsys
}

// durations returns the number of recorded operations by their attributes,
// formatted as "operation/system/error.type".
func (r *recorder) durations(t *testing.T) map[string]uint64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.reader.Collect(t.Context(), &rm); err != nil {
		t.Fatalf("Collect() = %v, want nil", err)
	}
	got := map[string]uint64{}
	for _, sm := range rm.ScopeMetrics {
		if sm.Scope.Name != scopeName {
			t.Errorf("scope = %q, want %q", sm.Scope.Name, scopeName)
		}
		for _, m := range sm.Metrics {
			if m.Name != durationMetricName || m.Unit != "s" {
				t.Errorf("metric = %q (%q), want %q (s)", m.Name, m.Unit, durationMetricName)
			}
			hist, ok := m.Data.(metricdata.Histogram[float64])
			if !ok {
				t.Fatalf("metric data is %T, want a float64 histogram", m.Data)
			}
			for _, dp := range hist.DataPoints {
				if dp.Sum < 0 {
					t.Errorf("duration sum = %v, want >= 0", dp.Sum)
				}
				got[attrKey(dp.Attributes.ToSlice())] += dp.Count
			}
		}
	}
	return got
}

func attrKey(attrs []attribute.KeyValue) string {
	set := attribute.NewSet(attrs...)
	op, _ := set.Value(operationKey)
	system, _ := set.Value(systemKey)
	errType, _ := set.Value(errorTypeKey)
	return fmt.Sprintf("%s/%s/%s", op.AsString(), system.AsString(), errType.AsString())
}

// errFS fails every operation with err.
type errFS struct {
	types.WriteFS
	err error
}

func (fsys *errFS) Stat(string) (fs.FileInfo, error) { return nil, fsys.err }

func TestTelemetryReportsEachOperation(t *testing.T) {
	t.Parallel()
	r := newRecorder()
	inner := core.MakeMemFS(memFSName)
	fsys := r.wrap(t.Context(), t, inner, both)
	defer ufsTesting.ValidateClose(t, fsys)()

	if err := fsys.MkdirAll("dir", fs.ModePerm); err != nil {
		t.Fatalf("MkdirAll(dir) = %v, want nil", err)
	}
	f, err := fsys.Create("dir/a.txt")
	if err != nil {
		t.Fatalf("Create(dir/a.txt) = %v, want nil", err)
	}
	if _, err := f.WriteString("hello"); err != nil {
		t.Fatalf("WriteString() = %v, want nil", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}
	rf, err := fsys.Open("dir/a.txt")
	if err != nil {
		t.Fatalf("Open(dir/a.txt) = %v, want nil", err)
	}
	// The decorator must not hide what the file of the wrapped file system
	// can do.
	if _, ok := rf.(io.ReaderAt); !ok {
		t.Errorf("Open(dir/a.txt) = %T, want an io.ReaderAt", rf)
	}
	if err := rf.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}
	openFileFS, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatalf("%T does not satisfy types.OpenFileFS, want the reported file system to", fsys)
	}
	of, err := openFileFS.OpenFile("dir/a.txt", os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("OpenFile(dir/a.txt) = %v, want nil", err)
	}
	if err := of.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}
	if _, err := fsys.Stat("dir/a.txt"); err != nil {
		t.Errorf("Stat(dir/a.txt) = %v, want nil", err)
	}
	if _, err := fsys.Lstat("dir/a.txt"); err != nil {
		t.Errorf("Lstat(dir/a.txt) = %v, want nil", err)
	}
	if _, err := fsys.ReadDir("dir"); err != nil {
		t.Errorf("ReadDir(dir) = %v, want nil", err)
	}
	if data, err := fsys.ReadFile("dir/a.txt"); err != nil || string(data) != "hello" {
		t.Errorf("ReadFile(dir/a.txt) = %q, %v, want hello, nil", data, err)
	}
	// Whether memFS supports links is not what is tested here, only that the
	// call is reported with its outcome.
	_, readLinkErr := fsys.ReadLink("dir/a.txt")
	if err := ops.Rename(fsys, "dir/a.txt", "dir/b.txt"); err != nil {
		t.Errorf("Rename(dir/a.txt, dir/b.txt) = %v, want nil", err)
	}
	// Whether the wrapped file system keeps the time it is given is not what is
	// tested here, only that the ask is reported with its outcome.
	chtimesFS, ok := fsys.(types.ChtimesFS)
	if !ok {
		t.Fatalf("%T does not satisfy types.ChtimesFS, want the reported file system to", fsys)
	}
	newTime := time.Date(2001, time.February, 3, 4, 5, 6, 0, time.UTC)
	chtimesErr := chtimesFS.Chtimes("dir/b.txt", time.Time{}, newTime)
	if err := fsys.Remove("dir/b.txt"); err != nil {
		t.Errorf("Remove(dir/b.txt) = %v, want nil", err)
	}
	if err := fsys.RemoveAll("dir"); err != nil {
		t.Errorf("RemoveAll(dir) = %v, want nil", err)
	}

	wantOps := []string{"mkdir", "create", "open", "openfile", "stat", "lstat", "readdir", "readfile", "readlink", "rename", "chtimes", "remove", "removeall"}
	wantPaths := []string{"dir", "dir/a.txt", "dir/a.txt", "dir/a.txt", "dir/a.txt", "dir/a.txt", "dir", "dir/a.txt", "dir/a.txt", "dir/a.txt", "dir/b.txt", "dir/b.txt", "dir"}

	spans := r.spans.Ended()
	if len(spans) != len(wantOps) {
		t.Fatalf("got %d spans, want %d", len(spans), len(wantOps))
	}
	for i, span := range spans {
		if got, want := span.Name(), "ufs."+wantOps[i]; got != want {
			t.Errorf("span %d name = %q, want %q", i, got, want)
		}
		if got := span.InstrumentationScope().Name; got != scopeName {
			t.Errorf("span %d scope = %q, want %q", i, got, scopeName)
		}
		attrs := attribute.NewSet(span.Attributes()...)
		if got, _ := attrs.Value(operationKey); got.AsString() != wantOps[i] {
			t.Errorf("span %d %s = %q, want %q", i, operationKey, got.AsString(), wantOps[i])
		}
		if got, _ := attrs.Value(systemKey); got.AsString() != "memory" {
			t.Errorf("span %d %s = %q, want memory", i, systemKey, got.AsString())
		}
		if got, _ := attrs.Value(pathKey); got.AsString() != wantPaths[i] {
			t.Errorf("span %d %s = %q, want %q", i, pathKey, got.AsString(), wantPaths[i])
		}
		wantNewPath := ""
		if wantOps[i] == "rename" {
			wantNewPath = "dir/b.txt"
		}
		if got, _ := attrs.Value(newPathKey); got.AsString() != wantNewPath {
			t.Errorf("span %d %s = %q, want %q", i, newPathKey, got.AsString(), wantNewPath)
		}
		wantCode := codes.Unset
		if wantOps[i] == "readlink" && readLinkErr != nil {
			wantCode = codes.Error
		}
		if wantOps[i] == "chtimes" && chtimesErr != nil {
			wantCode = codes.Error
		}
		if got := span.Status().Code; got != wantCode {
			t.Errorf("span %d (%s) status = %v, want %v", i, span.Name(), got, wantCode)
		}
	}

	got := r.durations(t)
	if len(got) != len(wantOps) {
		t.Errorf("got %d duration series %v, want %d", len(got), got, len(wantOps))
	}
	for _, op := range wantOps {
		key := op + "/memory/"
		if op == "readlink" && readLinkErr != nil {
			key += errorClassNames[classify(readLinkErr)]
		}
		if op == "chtimes" && chtimesErr != nil {
			key += errorClassNames[classify(chtimesErr)]
		}
		if got[key] != 1 {
			t.Errorf("duration count for %q = %d, want 1 (all: %v)", key, got[key], got)
		}
	}
}

// noRenameFS hides the Rename of the file system it wraps.
type noRenameFS struct {
	types.WriteFS
}

// TestTelemetryRenameFallback checks that a rename on a file system without
// Rename is done by copying, reported as a single rename.
func TestTelemetryRenameFallback(t *testing.T) {
	t.Parallel()
	r := newRecorder()
	inner := core.MakeMemFS(memFSName)
	fsys := r.wrap(t.Context(), t, noRenameFS{inner}, both)
	defer ufsTesting.ValidateClose(t, fsys)()
	f, err := inner.Create("a.txt")
	if err != nil {
		t.Fatalf("Create(a.txt) = %v, want nil", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}

	if err := ops.Rename(fsys, "a.txt", "b.txt"); err != nil {
		t.Fatalf("Rename(a.txt, b.txt) = %v, want nil", err)
	}
	if _, err := inner.Stat("b.txt"); err != nil {
		t.Errorf("Stat(b.txt) = %v, want nil", err)
	}
	if err := ops.Rename(fsys, "a.txt", "c.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Rename(a.txt, c.txt) = %v, want %v", err, fs.ErrNotExist)
	}

	spans := r.spans.Ended()
	if len(spans) != 2 {
		t.Fatalf("got %d spans, want 2", len(spans))
	}
	for i, span := range spans {
		if got := span.Name(); got != "ufs.rename" {
			t.Errorf("span %d name = %q, want ufs.rename", i, got)
		}
	}
	if got := spans[1].Status().Code; got != codes.Error {
		t.Errorf("failed rename status = %v, want %v", got, codes.Error)
	}
	got := r.durations(t)
	for _, key := range []string{"rename/memory/", "rename/memory/not_exist"} {
		if got[key] != 1 {
			t.Errorf("duration count for %q = %d, want 1 (all: %v)", key, got[key], got)
		}
	}
}

func TestTelemetryReportsErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  error
		want string
	}{
		{err: &fs.PathError{Op: "stat", Path: "a", Err: fs.ErrNotExist}, want: "not_exist"},
		{err: &fs.PathError{Op: "stat", Path: "a", Err: fs.ErrExist}, want: "exist"},
		{err: &fs.PathError{Op: "stat", Path: "a", Err: fs.ErrPermission}, want: "permission"},
		{err: &fs.PathError{Op: "stat", Path: "a", Err: fs.ErrInvalid}, want: "invalid"},
		{err: &fs.PathError{Op: "stat", Path: "a", Err: syscall.EIO}, want: "other"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			t.Parallel()
			r := newRecorder()
			fsys := r.wrap(t.Context(), t, &errFS{WriteFS: core.MakeMemFS(memFSName), err: tc.err}, both)
			defer ufsTesting.ValidateClose(t, fsys)()

			// The decorator returns the error of the wrapped file system as is.
			if _, err := fsys.Stat("a"); err != tc.err { //nolint:errorlint // Identity is the point.
				t.Fatalf("Stat(a) = %v, want %v", err, tc.err)
			}

			spans := r.spans.Ended()
			if len(spans) != 1 {
				t.Fatalf("got %d spans, want 1", len(spans))
			}
			if got := spans[0].Status(); got.Code != codes.Error || got.Description != tc.err.Error() {
				t.Errorf("span status = %+v, want Error %q", got, tc.err)
			}
			if got := len(spans[0].Events()); got != 1 {
				t.Errorf("span has %d events, want the recorded error", got)
			}

			if got, key := r.durations(t), "stat/memory/"+tc.want; got[key] != 1 || len(got) != 1 {
				t.Errorf("durations = %v, want only %q = 1", got, key)
			}
		})
	}
}

// TestTelemetryReportsOpenFileError checks that a failed open reports one span
// and one measurement carrying the openfile operation, its path and its error
// class.
func TestTelemetryReportsOpenFileError(t *testing.T) {
	t.Parallel()
	r := newRecorder()
	fsys := r.wrap(t.Context(), t, core.MakeMemFS(memFSName), both)
	defer ufsTesting.ValidateClose(t, fsys)()
	openFileFS, ok := fsys.(types.OpenFileFS)
	if !ok {
		t.Fatalf("%T does not satisfy types.OpenFileFS, want the reported file system to", fsys)
	}

	// memFS has its own OpenFile, so this is its answer for a missing name.
	_, err := openFileFS.OpenFile("missing.txt", os.O_RDONLY, 0)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("OpenFile(missing.txt) = %v, want %v", err, fs.ErrNotExist)
	}

	spans := r.spans.Ended()
	if len(spans) != 1 {
		t.Fatalf("got %d spans, want 1", len(spans))
	}
	span := spans[0]
	if got, want := span.Name(), "ufs.openfile"; got != want {
		t.Errorf("span name = %q, want %q", got, want)
	}
	attrs := attribute.NewSet(span.Attributes()...)
	if got, _ := attrs.Value(operationKey); got.AsString() != "openfile" {
		t.Errorf("%s = %q, want openfile", operationKey, got.AsString())
	}
	if got, _ := attrs.Value(pathKey); got.AsString() != "missing.txt" {
		t.Errorf("%s = %q, want missing.txt", pathKey, got.AsString())
	}
	if got := span.Status().Code; got != codes.Error {
		t.Errorf("span status = %v, want %v", got, codes.Error)
	}
	if got := len(span.Events()); got != 1 {
		t.Errorf("span has %d events, want the recorded error", got)
	}

	if got := r.durations(t); len(got) != 1 || got["openfile/memory/not_exist"] != 1 {
		t.Errorf("durations = %v, want only openfile/memory/not_exist = 1", got)
	}
}

func TestTelemetryOnlyTracesOrMetrics(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		opts        Options
		wantSpans   int
		wantMetrics int
	}{
		{name: "traces", opts: Options{Traces: true}, wantSpans: 1},
		{name: "metrics", opts: Options{Metrics: true}, wantMetrics: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := newRecorder()
			fsys := r.wrap(t.Context(), t, core.MakeMemFS(memFSName), tc.opts)
			defer ufsTesting.ValidateClose(t, fsys)()

			if _, err := fsys.Stat("."); err != nil {
				t.Fatalf("Stat(.) = %v, want nil", err)
			}
			if got := len(r.spans.Ended()); got != tc.wantSpans {
				t.Errorf("got %d spans, want %d", got, tc.wantSpans)
			}
			if got := len(r.durations(t)); got != tc.wantMetrics {
				t.Errorf("got %d duration series, want %d", got, tc.wantMetrics)
			}
		})
	}
}

// TestTelemetrySpanParent verifies that operation spans are children of the
// span in the context the file system was created with, and that they outlive
// that context.
func TestTelemetrySpanParent(t *testing.T) {
	t.Parallel()
	r := newRecorder()
	ctx, cancel := context.WithCancel(t.Context())
	ctx, parent := r.tp.Tracer("test").Start(ctx, "parent")
	fsys := r.wrap(ctx, t, core.MakeMemFS(memFSName), both)
	defer ufsTesting.ValidateClose(t, fsys)()
	parent.End()
	cancel()

	if _, err := fsys.Stat("."); err != nil {
		t.Fatalf("Stat(.) = %v, want nil", err)
	}
	spans := r.spans.Ended()
	if len(spans) != 2 {
		t.Fatalf("got %d spans, want 2", len(spans))
	}
	if got, want := spans[1].Parent().SpanID(), parent.SpanContext().SpanID(); got != want {
		t.Errorf("span parent = %v, want %v", got, want)
	}
	if got := r.durations(t)["stat/memory/"]; got != 1 {
		t.Errorf("duration count = %d, want 1", got)
	}
}

func TestTelemetryWithoutSystem(t *testing.T) {
	t.Parallel()
	r := newRecorder()
	fsys := r.wrap(t.Context(), t, &uriFS{WriteFS: core.MakeMemFS(memFSName)}, both)
	defer ufsTesting.ValidateClose(t, fsys)()

	if _, err := fsys.Stat("."); err != nil {
		t.Fatalf("Stat(.) = %v, want nil", err)
	}
	for _, attr := range r.spans.Ended()[0].Attributes() {
		if attr.Key == systemKey {
			t.Errorf("span has %s = %q, want no attribute", systemKey, attr.Value.AsString())
		}
	}
	if got := r.durations(t)["stat//"]; got != 1 {
		t.Errorf("duration count = %d, want 1", got)
	}
}

func TestTelemetryCloseIsNotReported(t *testing.T) {
	t.Parallel()
	r := newRecorder()
	fsys := r.wrap(t.Context(), t, core.MakeMemFS(memFSName), both)
	if err := fsys.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}
	if got := len(r.spans.Ended()); got != 0 {
		t.Errorf("got %d spans, want 0", got)
	}
	if got := r.durations(t); len(got) != 0 {
		t.Errorf("durations = %v, want none", got)
	}
}

// TestTelemetryReleaseIsNotReported checks that Release, which lets go of
// nothing the decorator holds, is not an operation it reports, like Close.
func TestTelemetryReleaseIsNotReported(t *testing.T) {
	t.Parallel()
	r := newRecorder()
	fsys := r.wrap(t.Context(), t, core.MakeMemFS(memFSName), both)
	releaseFS, ok := fsys.(types.ReleaseFS)
	if !ok {
		t.Fatalf("%T does not satisfy types.ReleaseFS, want the reported file system to", fsys)
	}
	if err := releaseFS.Release(); err != nil {
		t.Fatalf("Release() = %v, want nil", err)
	}
	if err := fsys.Close(); err != nil {
		t.Fatalf("Close() = %v, want nil", err)
	}
	if got := len(r.spans.Ended()); got != 0 {
		t.Errorf("got %d spans, want 0", got)
	}
	if got := r.durations(t); len(got) != 0 {
		t.Errorf("durations = %v, want none", got)
	}
}

// TestTelemetryReleaseReachesInner checks that releasing the reported view lets
// go of what the wrapped file system acquired for itself, that the wrapped
// file system's own failure is answered unchanged, and that none of it is
// reported.
func TestTelemetryReleaseReachesInner(t *testing.T) {
	t.Parallel()
	inner := &releaseInner{WriteFS: core.MakeMemFS(memFSName)}
	r := newRecorder()
	fsys := r.wrap(t.Context(), t, inner, both)
	releaseFS, ok := fsys.(types.ReleaseFS)
	if !ok {
		t.Fatalf("%T does not satisfy types.ReleaseFS, want the reported file system to", fsys)
	}

	if err := releaseFS.Release(); err != nil {
		t.Fatalf("Release() = %v, want nil", err)
	}
	if inner.calls != 1 {
		t.Errorf("Release() reached the wrapped file system %d times, want 1", inner.calls)
	}

	wantErr := errors.New("cannot close the archive")
	inner.releaseErr = wantErr
	if err := releaseFS.Release(); !errors.Is(err, wantErr) {
		t.Errorf("Release() = %v, want %v from the wrapped file system", err, wantErr)
	}
	if inner.calls != 2 {
		t.Errorf("Release() reached the wrapped file system %d times, want 2", inner.calls)
	}
	if got := len(r.spans.Ended()); got != 0 {
		t.Errorf("got %d spans, want 0", got)
	}
	if got := r.durations(t); len(got) != 0 {
		t.Errorf("durations = %v, want none", got)
	}
}

// releaseInner is a file system with something of its own to let go of, for the
// tests that check a release is passed down rather than answered on the way.
type releaseInner struct {
	types.WriteFS
	calls      int
	releaseErr error
}

var _ types.ReleaseFS = (*releaseInner)(nil)

func (fsys *releaseInner) Release() error {
	fsys.calls++
	return fsys.releaseErr
}

func TestTelemetryString(t *testing.T) {
	t.Parallel()
	inner := core.MakeMemFS(memFSName)
	fsys := newRecorder().wrap(t.Context(), t, inner, both)
	defer ufsTesting.ValidateClose(t, fsys)()
	if got, want := fsys.String(), `{"telemetryFS":`+inner.String()+`}`; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestWrap(t *testing.T) {
	t.Parallel()
	inner := core.MakeMemFS(memFSName)
	defer ufsTesting.ValidateClose(t, inner)()

	fsys, err := wrap(t.Context(), inner, Options{})
	if err != nil {
		t.Fatalf("wrap() = %v, want nil", err)
	}
	if !types.Equals(fsys, inner) {
		t.Errorf("wrap with zero Options = %s, want the inner file system", fsys)
	}

	// With no SDK installed the global providers discard everything, and the
	// decorator still has to work.
	fsys, err = wrap(t.Context(), inner, both)
	if err != nil {
		t.Fatalf("wrap() = %v, want nil", err)
	}
	if types.Equals(fsys, inner) {
		t.Error("wrap with non-zero Options should decorate the file system")
	}
	if _, err := fsys.Stat("."); err != nil {
		t.Errorf("Stat(.) = %v, want nil", err)
	}
	if _, err := fsys.Stat("missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Stat(missing) = %v, want %v", err, fs.ErrNotExist)
	}
}

func TestOptionsDecode(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		raw  any
		want Options
	}{
		{name: "true", raw: true, want: both},
		{name: "false", raw: false, want: Options{}},
		{name: "mapping", raw: map[string]any{"traces": true, "metrics": false}, want: Options{Traces: true}},
		{name: "metrics only", raw: map[string]any{"metrics": true}, want: Options{Metrics: true}},
		{name: "empty mapping", raw: map[string]any{}, want: Options{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := ufs.DecodeOptions[Options](tc.raw)
			if err != nil {
				t.Fatalf("DecodeOptions() = %v, want nil", err)
			}
			if got != tc.want {
				t.Errorf("DecodeOptions() = %+v, want %+v", got, tc.want)
			}
		})
	}

	if _, err := ufs.DecodeOptions[Options]("sometimes"); err == nil {
		t.Error("DecodeOptions() with an invalid bool = nil error, want error")
	}
	if _, err := ufs.DecodeOptions[Options](map[string]any{"traces": "sometimes"}); err == nil {
		t.Error("DecodeOptions() with invalid traces = nil error, want error")
	}
}

// uriFS overrides the URI reported by the file system it embeds.
type uriFS struct {
	types.WriteFS
	u   *url.URL
	err error
}

func (fsys *uriFS) URI() (*url.URL, error) {
	return fsys.u, fsys.err
}

func TestTelemetryURI(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		opts Options
		want string
	}{
		{name: "both", opts: both, want: "[{\"telemetry\":true}]"},
		{name: "traces", opts: Options{Traces: true}, want: "[{\"telemetry\":{\"traces\":true}}]"},
		{name: "metrics", opts: Options{Metrics: true}, want: "[{\"telemetry\":{\"metrics\":true}}]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inner := &uriFS{WriteFS: core.MakeMemFS(memFSName), u: &url.URL{Scheme: "memory", Host: "test"}}
			fsys := newRecorder().wrap(t.Context(), t, inner, tc.opts)
			defer ufsTesting.ValidateClose(t, fsys)()
			u, err := fsys.URI()
			if err != nil {
				t.Fatalf("URI() = %v, want nil", err)
			}
			if got := u.Query().Get("ufs.options"); got != tc.want {
				t.Errorf("URI() options = %q, want %q", got, tc.want)
			}

			// New applies the decorator again from the URI.
			reopened, err := ufs.New(t.Context(), u.String())
			if err != nil {
				t.Fatalf("New(%q) = %v, want nil", u, err)
			}
			defer ufsTesting.ValidateClose(t, reopened)()
			ru, err := reopened.URI()
			if err != nil {
				t.Fatalf("URI() = %v, want nil", err)
			}
			if got := ru.Query().Get("ufs.options"); got != tc.want {
				t.Errorf("reopened URI() options = %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("inner has no URI", func(t *testing.T) {
		t.Parallel()
		fsys := newRecorder().wrap(t.Context(), t, &uriFS{WriteFS: core.MakeMemFS(memFSName)}, both)
		defer ufsTesting.ValidateClose(t, fsys)()
		if u, err := fsys.URI(); u != nil || err != nil {
			t.Errorf("URI() = %v, %v, want nil, nil", u, err)
		}
	})

	t.Run("inner URI fails", func(t *testing.T) {
		t.Parallel()
		wantErr := errors.New("no uri")
		fsys := newRecorder().wrap(t.Context(), t, &uriFS{WriteFS: core.MakeMemFS(memFSName), err: wantErr}, both)
		defer ufsTesting.ValidateClose(t, fsys)()
		if _, err := fsys.URI(); !errors.Is(err, wantErr) {
			t.Errorf("URI() = %v, want %v", err, wantErr)
		}
	})
}

// archiveDirFS reports every name as an archive directory.
type archiveDirFS struct {
	types.WriteFS
}

func (archiveDirFS) IsMountedArchiveDir(string) bool { return true }

// TestTelemetryForwardsIsMountedArchiveDir verifies that the decorator answers
// for the file system it wraps, and reports false when that file system has no
// archive directories.
func TestTelemetryForwardsIsMountedArchiveDir(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		inner types.WriteFS
		want  bool
	}{
		{name: "forwards", inner: archiveDirFS{core.MakeMemFS(memFSName)}, want: true},
		{name: "no_archive_dirs", inner: struct{ types.WriteFS }{core.MakeMemFS(memFSName)}, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fsys := newRecorder().wrap(t.Context(), t, tc.inner, both)
			defer ufsTesting.ValidateClose(t, fsys)()
			got := fsys.(types.MountedArchiveDirFS).IsMountedArchiveDir("data.zip.d")
			if got != tc.want {
				t.Errorf("IsMountedArchiveDir() = %t, want %t", got, tc.want)
			}
		})
	}
}

// watchFS records the Watch calls it receives.
type watchFS struct {
	types.WriteFS
	watched []string
}

func (fsys *watchFS) Watch(_ context.Context, name string, _ types.NotifyHook) (io.Closer, error) {
	fsys.watched = append(fsys.watched, name)
	return io.NopCloser(nil), nil
}

// TestTelemetryForwardsWatch verifies that the decorator watches through to
// the file system it wraps, and does not claim to watch when that file system
// cannot.
func TestTelemetryForwardsWatch(t *testing.T) {
	t.Parallel()

	inner := &watchFS{WriteFS: core.MakeMemFS(memFSName)}
	fsys := newRecorder().wrap(t.Context(), t, inner, both)
	defer ufsTesting.ValidateClose(t, fsys)()
	w, ok := fsys.(types.Watcher)
	if !ok {
		t.Fatalf("%T is not a types.Watcher, want it to forward Watch", fsys)
	}
	if _, err := w.Watch(t.Context(), "dir", func(types.NotifyOp, string) {}); err != nil {
		t.Fatalf("Watch(dir) = %v, want nil", err)
	}
	if len(inner.watched) != 1 || inner.watched[0] != "dir" {
		t.Errorf("inner watched %v, want [dir]", inner.watched)
	}

	plain := newRecorder().wrap(t.Context(), t, struct{ types.WriteFS }{core.MakeMemFS(memFSName)}, both)
	defer ufsTesting.ValidateClose(t, plain)()
	if _, ok := plain.(types.Watcher); ok {
		t.Errorf("%T is a types.Watcher, want none when the inner file system is not", plain)
	}
}

// TestTelemetryReportsOptionalOperations checks that each optional method
// beyond those above is reported once under its own name, with its paths, and
// as an error when the call fails: memFS has no Chmod, Chown, Lchown, Symlink
// or Link, so those come back refused and must be reported that way.
func TestTelemetryReportsOptionalOperations(t *testing.T) {
	t.Parallel()
	r := newRecorder()
	inner := core.MakeMemFS(memFSName)
	fsys := r.wrap(t.Context(), t, inner, both)
	defer ufsTesting.ValidateClose(t, fsys)()

	type step struct {
		op, path, newPath string
		call              func() error
	}
	steps := []step{
		{"mkdir.single", "d", "", func() error { return fsys.(types.MkdirFS).Mkdir("d", 0o755) }},
		{"writefile", "d/a.txt", "", func() error { return fsys.(types.WriteFileFS).WriteFile("d/a.txt", []byte("a"), 0o644) }},
		{"copy", "d/a.txt", "d/b.txt", func() error { return fsys.(types.CopyFileFS).CopyFile("d/a.txt", "d/b.txt") }},
		{"chmod", "d/a.txt", "", func() error { return fsys.(types.ChmodFS).Chmod("d/a.txt", 0o600) }},
		{"chown", "d/a.txt", "", func() error { return fsys.(types.ChownFS).Chown("d/a.txt", 0, 0) }},
		{"lchown", "d/a.txt", "", func() error { return fsys.(types.LchownFS).Lchown("d/a.txt", 0, 0) }},
		{"symlink", "d/l", "", func() error { return fsys.(types.SymlinkFS).Symlink("a.txt", "d/l") }},
		{"link", "d/a.txt", "d/h", func() error { return fsys.(types.LinkFS).Link("d/a.txt", "d/h") }},
	}
	errs := make([]error, len(steps))
	for i, s := range steps {
		errs[i] = s.call()
	}
	for i, s := range steps[:3] {
		if errs[i] != nil {
			t.Errorf("%s = %v, want nil over memFS", s.op, errs[i])
		}
	}

	spans := r.spans.Ended()
	if len(spans) != len(steps) {
		t.Fatalf("got %d spans, want %d", len(spans), len(steps))
	}
	for i, span := range spans {
		s := steps[i]
		if got, want := span.Name(), "ufs."+s.op; got != want {
			t.Errorf("span %d name = %q, want %q", i, got, want)
		}
		attrs := attribute.NewSet(span.Attributes()...)
		if got, _ := attrs.Value(pathKey); got.AsString() != s.path {
			t.Errorf("span %s %s = %q, want %q", s.op, pathKey, got.AsString(), s.path)
		}
		if got, _ := attrs.Value(newPathKey); got.AsString() != s.newPath {
			t.Errorf("span %s %s = %q, want %q", s.op, newPathKey, got.AsString(), s.newPath)
		}
		wantCode := codes.Unset
		if errs[i] != nil {
			wantCode = codes.Error
		}
		if got := span.Status().Code; got != wantCode {
			t.Errorf("span %s status = %v, want %v (err %v)", s.op, got, wantCode, errs[i])
		}
	}
}

// plainMemFS is a memFS held as a plain [types.WriteFS], so it claims neither
// [types.Watcher] nor [types.BatchCreateFS].
func plainMemFS() types.WriteFS {
	return struct{ types.WriteFS }{core.MakeMemFS(memFSName)}
}

// batchFS is a file system with its own [types.BatchCreateFS] implementation,
// counting the batches it received.
type batchFS struct {
	types.WriteFS
	batches [][]types.BatchFile
}

func (fsys *batchFS) BatchCreate(files []types.BatchFile) error {
	if err := types.ValidateBatchFiles(types.OpBatchCreate, files); err != nil {
		return err
	}
	fsys.batches = append(fsys.batches, files)
	for _, file := range files {
		if err := fsys.writeFile(file); err != nil {
			return err
		}
	}
	return nil
}

// writeFile writes one file of the batch, closing the handle whether or not the
// write got through.
func (fsys *batchFS) writeFile(file types.BatchFile) (err error) {
	f, err := fsys.Create(file.Name)
	if err != nil {
		return err
	}
	defer func() {
		err = ufserrors.Join(err, f.Close())
	}()
	_, err = f.Write(file.Data)
	return err
}

func (fsys *batchFS) batchCalls() int {
	return len(fsys.batches)
}

// watchBatchFS both watches and writes its own batches.
type watchBatchFS struct {
	batchFS
}

func (*watchBatchFS) Watch(_ context.Context, _ string, _ types.NotifyHook) (io.Closer, error) {
	return io.NopCloser(nil), nil
}

// failBatchFS fails every batch with err.
type failBatchFS struct {
	types.WriteFS
	err error
}

func (fsys *failBatchFS) BatchCreate([]types.BatchFile) error {
	return fsys.err
}

// TestTelemetryBatchCreate checks that a batch reaches the file system the
// decorator wraps as one call, and that the decorator claims
// [types.BatchCreateFS] only of a file system that writes its own batches, whose
// BatchCreate it calls rather than emulating the batch itself.
func TestTelemetryBatchCreate(t *testing.T) {
	t.Parallel()

	files := []types.BatchFile{
		{Name: "dir/a.txt", Data: []byte("a")},
		{Name: "dir/b.txt", Data: []byte("b")},
	}

	for _, tc := range []struct {
		name      string
		inner     types.WriteFS
		wantWatch bool
		wantBatch bool
	}{
		{name: "watchOnly", inner: &watchFS{WriteFS: core.MakeMemFS(memFSName)}, wantWatch: true},
		{name: "batchOnly", inner: &batchFS{WriteFS: plainMemFS()}, wantBatch: true},
		{name: "both", inner: &watchBatchFS{batchFS{WriteFS: plainMemFS()}}, wantWatch: true, wantBatch: true},
		{name: "neither", inner: plainMemFS()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inner := tc.inner
			fsys := newRecorder().wrap(t.Context(), t, inner, both)
			defer ufsTesting.ValidateClose(t, fsys)()

			if _, watches := fsys.(types.Watcher); watches != tc.wantWatch {
				t.Errorf("%T is a types.Watcher = %t, want %t", fsys, watches, tc.wantWatch)
			}
			_, batches := fsys.(types.BatchCreateFS)
			if batches != tc.wantBatch {
				t.Errorf("%T is a types.BatchCreateFS = %t, want %t", fsys, batches, tc.wantBatch)
			}

			if err := ops.BatchCreate(fsys, files...); err != nil {
				t.Fatalf("BatchCreate() = %v, want nil", err)
			}

			// A wrapped file system with its own BatchCreate is asked for the
			// whole batch at once, not for one file at a time.
			if c, ok := inner.(interface{ batchCalls() int }); ok {
				if got := c.batchCalls(); got != 1 {
					t.Errorf("inner got %d batches, want 1", got)
				}
			}
			for _, file := range files {
				if _, err := fs.Stat(inner, file.Name); err != nil {
					t.Errorf("Stat(%q) = %v, want the batch to have written it", file.Name, err)
				}
			}
		})
	}
}

// TestTelemetryBatchCreateNotClaimed checks that a batch of a file system with
// no BatchCreate of its own is left to the file-by-file fallback: the decorator
// does not claim [types.BatchCreateFS] it cannot pass through, so the batch is
// written and reported one file at a time.
func TestTelemetryBatchCreateNotClaimed(t *testing.T) {
	t.Parallel()

	r := newRecorder()
	fsys := r.wrap(t.Context(), t, plainMemFS(), both)
	defer ufsTesting.ValidateClose(t, fsys)()

	if _, ok := fsys.(types.BatchCreateFS); ok {
		t.Fatalf("%T is a types.BatchCreateFS, want the batch left to the file-by-file fallback", fsys)
	}
	if err := ops.BatchCreate(fsys,
		types.BatchFile{Name: "a.txt", Data: []byte("a")},
		types.BatchFile{Name: "dir/b.txt", Data: []byte("b")},
	); err != nil {
		t.Fatalf("BatchCreate() = %v, want nil", err)
	}

	names := make(map[string]int)
	for _, span := range r.spans.Ended() {
		names[span.Name()]++
	}
	if got := names["ufs.batchcreate"]; got != 0 {
		t.Errorf("got %d ufs.batchcreate spans, want none", got)
	}
	if got := names["ufs.create"] + names["ufs.openfile"]; got != 2 {
		t.Errorf("got %d spans for writing a file, want one per file of the batch", got)
	}
	for _, name := range []string{"a.txt", "dir/b.txt"} {
		if _, err := fs.Stat(fsys, name); err != nil {
			t.Errorf("Stat(%q) = %v, want the fallback to have written it", name, err)
		}
	}
}

// TestTelemetryBatchCreateReported checks that a batch of a file system that
// writes its own batches is reported as one operation, whether it went through
// or was refused.
func TestTelemetryBatchCreateReported(t *testing.T) {
	t.Parallel()

	failed := errors.New("no room left")

	for _, tc := range []struct {
		name       string
		inner      types.WriteFS
		files      []types.BatchFile
		wantPath   string
		wantFiles  int
		wantErrIs  error
		wantErrOp  string
		wantErrPth string
		wantSame   error
		wantType   string
		wantAbsent bool
	}{
		{
			name:      "native",
			inner:     &batchFS{WriteFS: core.MakeMemFS(memFSName)},
			files:     []types.BatchFile{{Name: "a.txt", Data: []byte("a")}, {Name: "b.txt", Data: []byte("b")}},
			wantPath:  "a.txt",
			wantFiles: 2,
		},
		{
			name:      "empty",
			inner:     &batchFS{WriteFS: core.MakeMemFS(memFSName)},
			wantFiles: 0,
		},
		{
			// The name check belongs to the file system that writes the batch,
			// so its refusal of the last name is what the report carries.
			name:       "invalid_name_last",
			inner:      &batchFS{WriteFS: core.MakeMemFS(memFSName)},
			files:      []types.BatchFile{{Name: "a.txt", Data: []byte("a")}, {Name: "../x", Data: []byte("x")}},
			wantPath:   "a.txt",
			wantFiles:  2,
			wantErrIs:  fs.ErrInvalid,
			wantErrOp:  "batchcreate",
			wantErrPth: "../x",
			wantType:   "invalid",
			wantAbsent: true,
		},
		{
			name:       "duplicate_name_last",
			inner:      &batchFS{WriteFS: core.MakeMemFS(memFSName)},
			files:      []types.BatchFile{{Name: "a.txt", Data: []byte("a")}, {Name: "a.txt", Data: []byte("b")}},
			wantPath:   "a.txt",
			wantFiles:  2,
			wantErrIs:  fs.ErrInvalid,
			wantErrOp:  "batchcreate",
			wantErrPth: "a.txt",
			wantType:   "invalid",
			wantAbsent: true,
		},
		{
			name:      "inner_fails",
			inner:     &failBatchFS{WriteFS: core.MakeMemFS(memFSName), err: failed},
			files:     []types.BatchFile{{Name: "a.txt", Data: []byte("a")}},
			wantPath:  "a.txt",
			wantFiles: 1,
			wantErrIs: failed,
			wantSame:  failed,
			wantType:  "other",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inner := tc.inner
			r := newRecorder()
			fsys := r.wrap(t.Context(), t, inner, both)
			defer ufsTesting.ValidateClose(t, fsys)()

			err := fsys.(types.BatchCreateFS).BatchCreate(tc.files)
			if tc.wantErrIs == nil && err != nil {
				t.Fatalf("BatchCreate() = %v, want nil", err)
			}
			if tc.wantErrIs != nil && !errors.Is(err, tc.wantErrIs) {
				t.Fatalf("BatchCreate() = %v, want an error wrapping %v", err, tc.wantErrIs)
			}
			// A bad name is refused by the name check, so it is reported as a
			// path error for that name. The error of a wrapped file system is
			// passed through as it is.
			if tc.wantErrOp != "" {
				perr, ok := errors.AsType[*fs.PathError](err)
				if !ok || perr.Op != tc.wantErrOp || perr.Path != tc.wantErrPth {
					t.Errorf("BatchCreate() = %v, want an *fs.PathError for %q at %q", err, tc.wantErrOp, tc.wantErrPth)
				}
			}
			if tc.wantSame != nil && err != tc.wantSame { //nolint:errorlint // Identity is the point.
				t.Errorf("BatchCreate() = %v, want the error of the wrapped file system as is", err)
			}
			if len(tc.files) > 0 && tc.wantAbsent {
				if _, err := fs.Stat(inner, tc.files[0].Name); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("Stat(%q) = %v, want an invalid batch to have written nothing", tc.files[0].Name, err)
				}
			}

			spans := r.spans.Ended()
			if len(spans) != 1 {
				t.Fatalf("got %d spans, want one for the whole batch", len(spans))
			}
			span := spans[0]
			if got := span.Name(); got != "ufs.batchcreate" {
				t.Errorf("span name = %q, want ufs.batchcreate", got)
			}
			attrs := attribute.NewSet(span.Attributes()...)
			if got, _ := attrs.Value(operationKey); got.AsString() != operationNames[opBatchCreate] {
				t.Errorf("%s = %q, want %q", operationKey, got.AsString(), operationNames[opBatchCreate])
			}
			// A missing attribute reads as the zero value, so presence is what
			// makes an empty batch a report of an empty batch.
			if got, ok := attrs.Value(filesKey); !ok || int(got.AsInt64()) != tc.wantFiles {
				t.Errorf("%s = %d (present: %t), want %d", filesKey, got.AsInt64(), ok, tc.wantFiles)
			}
			if got, ok := attrs.Value(pathKey); !ok || got.AsString() != tc.wantPath {
				t.Errorf("%s = %q (present: %t), want %q", pathKey, got.AsString(), ok, tc.wantPath)
			}
			wantCode := codes.Unset
			if tc.wantErrIs != nil {
				wantCode = codes.Error
				if got := len(span.Events()); got != 1 {
					t.Errorf("span has %d events, want the recorded error", got)
				}
			}
			if got := span.Status().Code; got != wantCode {
				t.Errorf("span status = %v, want %v", got, wantCode)
			}

			key := operationNames[opBatchCreate] + "/memory/" + tc.wantType
			if got := r.durations(t); got[key] != 1 || len(got) != 1 {
				t.Errorf("durations = %v, want only %q = 1", got, key)
			}
		})
	}
}
