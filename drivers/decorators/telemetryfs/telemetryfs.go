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

// Package telemetryfs provides the "telemetry" file system decorator, which
// reports an OpenTelemetry span and a duration measurement for each operation
// on the file system it wraps. Importing the package registers the decorator.
//
// The decorator uses the global tracer and meter providers, see
// [go.opentelemetry.io/otel.SetTracerProvider] and
// [go.opentelemetry.io/otel.SetMeterProvider]. Until the application installs
// an SDK they discard everything.
//
// # Traces
//
// Each operation is a span named "ufs." followed by the operation, such as
// "ufs.readfile", with the attributes ufs.operation, ufs.system (the URI
// scheme of the wrapped file system) and ufs.path, which for a rename is the
// old path, with the new one in ufs.new_path, and for a batch create is the
// first file, with the number of files in ufs.files. A failed operation
// records its error and sets the span status.
//
// File system methods take no [context.Context], so a span cannot join the
// span that is current in its caller. Spans are children of the span in the
// context that created the file system, if it has one, and root spans
// otherwise.
//
// # Metrics
//
// The histogram ufs.operation.duration records how long each operation took,
// in seconds, with the attributes ufs.operation and ufs.system, and error.type
// when the operation failed: not_exist, exist, permission, invalid or other.
// The path is never a metric attribute.
//
// # Limitations
//
// Only operations on the file system are reported. Reads and writes on a file
// that Open or Create returned are not.
//
// # Files
//
// The implementation is split by the interface each method belongs to, one file
// per interface: this one holds the decorator registration, the file-system
// values and the reporting they share, what [types.SimpleFS] asks of them, and
// the siblings named telemetryfs_<interface>.go hold the rest.
package telemetryfs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/types"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"gopkg.in/yaml.v3"
)

var (
	_ types.FS            = (*telemetryFS)(nil)
	_ types.RenameFS      = (*telemetryFS)(nil)
	_ types.Watcher       = (*watchTelemetryFS)(nil)
	_ types.BatchCreateFS = (*batchTelemetryFS)(nil)
	_ types.Watcher       = (*watchBatchTelemetryFS)(nil)
	_ types.BatchCreateFS = (*watchBatchTelemetryFS)(nil)
)

const (
	optionName = "telemetry"

	// scopeName is the instrumentation scope of the spans and measurements.
	scopeName = "github.com/cloudfra/ufs/drivers/decorators/telemetryfs"

	durationMetricName = "ufs.operation.duration"

	operationKey = attribute.Key("ufs.operation")
	systemKey    = attribute.Key("ufs.system")
	pathKey      = attribute.Key("ufs.path")
	newPathKey   = attribute.Key("ufs.new_path")
	filesKey     = attribute.Key("ufs.files")
	errorTypeKey = attribute.Key("error.type")
)

// durationBuckets are the histogram boundaries in seconds. They start well
// below the SDK defaults because an operation on a local or in-memory file
// system takes microseconds.
var durationBuckets = []float64{
	0.00001, 0.0001, 0.0005, 0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10,
}

// Options configures the telemetry decorator. In a mount spec it is written
// either as a bare bool, which turns traces and metrics on or off together, or
// as a mapping:
//
//	options:
//	  - telemetry: true
//
//	options:
//	  - telemetry:
//	      traces: true
//	      metrics: false
type Options struct {
	// Traces reports a span for each operation.
	Traces bool `yaml:"traces,omitempty"`

	// Metrics records the duration of each operation.
	Metrics bool `yaml:"metrics,omitempty"`
}

func (o Options) isZero() bool {
	return !o.Traces && !o.Metrics
}

// UnmarshalYAML accepts both the bare bool and the mapping form of [Options].
func (o *Options) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		var enabled bool
		if err := node.Decode(&enabled); err != nil {
			return err
		}
		o.Traces, o.Metrics = enabled, enabled
		return nil
	}
	type plain Options
	return node.Decode((*plain)(o))
}

// MarshalYAML writes [Options] in its bare bool form when traces and metrics
// are both on, and as a mapping otherwise.
func (o Options) MarshalYAML() (any, error) {
	if o.Traces && o.Metrics {
		return true, nil
	}
	type plain Options
	return plain(o), nil
}

func init() {
	ufs.RegisterDecorator(ufs.NewDecorator(optionName, wrap))
}

func wrap(ctx context.Context, inner types.WriteFS, opts Options) (types.WriteFS, error) {
	if opts.isZero() {
		return inner, nil
	}
	return newTelemetryFS(ctx, inner, opts, otel.GetTracerProvider(), otel.GetMeterProvider())
}

// operation identifies a file system operation. It indexes the attributes
// that are built once per file system.
type operation uint8

const (
	opOpen operation = iota
	opOpenFile
	opStat
	opLstat
	opReadDir
	opReadFile
	opReadLink
	opCreate
	opMkdirAll
	opRemove
	opRemoveAll
	opRename
	opChtimes
	opChmod
	opChown
	opLchown
	opSymlink
	opLink
	opMkdir
	opCopyFile
	opWriteFile
	opBatchCreate
	opExternalPath
	numOperations
)

// operationNames uses the op names that the path errors of this module use.
// opOpenFile is the exception: the path errors of an OpenFile say "open" like
// Open's do, but the report names it after the method so that the two stay told
// apart.
var operationNames = [numOperations]string{
	opOpen:      "open",
	opOpenFile:  "openfile",
	opStat:      "stat",
	opLstat:     "lstat",
	opReadDir:   "readdir",
	opReadFile:  "readfile",
	opReadLink:  "readlink",
	opCreate:    "create",
	opMkdirAll:  "mkdir",
	opRemove:    "remove",
	opRemoveAll: "removeall",
	opRename:    "rename",
	opChtimes:   "chtimes",
	opChmod:     "chmod",
	opChown:     "chown",
	opLchown:    "lchown",
	opSymlink:   "symlink",
	opLink:      "link",
	// "mkdir" is MkdirAll's, after the op its path errors carry, so the
	// single-level Mkdir is told apart by its own name.
	opMkdir:        "mkdir.single",
	opCopyFile:     "copy",
	opWriteFile:    "writefile",
	opBatchCreate:  "batchcreate",
	opExternalPath: "externalPath",
}

// errorClass groups errors into the few values reported as error.type.
type errorClass uint8

const (
	errNone errorClass = iota
	errNotExist
	errExist
	errPermission
	errInvalid
	errOther
	numErrorClasses
)

var errorClassNames = [numErrorClasses]string{
	errNotExist:   "not_exist",
	errExist:      "exist",
	errPermission: "permission",
	errInvalid:    "invalid",
	errOther:      "other",
}

func classify(err error) errorClass {
	switch {
	case err == nil:
		return errNone
	case errors.Is(err, fs.ErrNotExist):
		return errNotExist
	case errors.Is(err, fs.ErrExist):
		return errExist
	case errors.Is(err, fs.ErrPermission):
		return errPermission
	case errors.Is(err, fs.ErrInvalid):
		return errInvalid
	default:
		return errOther
	}
}

var _ types.WrapperFS = (*telemetryFS)(nil)

type telemetryFS struct {
	inner types.WriteFS
	cfg   Options
	// ctx carries the span that the operation spans are children of. It is
	// never canceled.
	ctx context.Context //nolint:containedctx // File system methods take no context.

	// tracer is nil when traces are off.
	tracer trace.Tracer
	// duration is nil when metrics are off.
	duration metric.Float64Histogram

	// The options below are built once so that reporting an operation does
	// not build an attribute set.
	spanNames   [numOperations]string
	spanOptions [numOperations][]trace.SpanStartOption
	recordAttrs [numOperations][numErrorClasses][]metric.RecordOption
}

var _ types.WrapperFS = (*watchTelemetryFS)(nil)

// watchTelemetryFS is the decorator for a file system that implements
// [types.Watcher]. It is a separate type so that the decorator only claims to
// watch when the file system it wraps does.
type watchTelemetryFS struct {
	*telemetryFS
	watcher types.Watcher
}

// batchTelemetryFS is the decorator for a file system that implements
// [types.BatchCreateFS]. It is a separate type so that the decorator only
// claims to write batches when the file system it wraps does, since the
// atomicity [types.BatchCreateFS] asks for is that file system's to keep.
type batchTelemetryFS struct {
	*telemetryFS
	batch types.BatchCreateFS
}

// watchBatchTelemetryFS is the decorator for a file system that implements both
// [types.Watcher] and [types.BatchCreateFS].
type watchBatchTelemetryFS struct {
	*watchTelemetryFS
	batch types.BatchCreateFS
}

// BatchCreate writes files as one operation reported as ufs.batchcreate, named
// after its first file with ufs.files holding how many there are; an empty batch
// reports none.
func (fsys *batchTelemetryFS) BatchCreate(files []types.BatchFile) error {
	return fsys.reportBatchCreate(fsys.batch, files)
}

// BatchCreate writes files as one operation reported as ufs.batchcreate, named
// after its first file with ufs.files holding how many there are; an empty batch
// reports none.
func (fsys *watchBatchTelemetryFS) BatchCreate(files []types.BatchFile) error {
	return fsys.reportBatchCreate(fsys.batch, files)
}

// reportBatchCreate reports one whole batch as opBatchCreate, which batch writes.
// Checking the names is left to that file system, so a bad name reaches the
// report as the error it returns.
func (fsys *telemetryFS) reportBatchCreate(batch types.BatchCreateFS, files []types.BatchFile) error {
	span, start := fsys.begin(opBatchCreate)
	err := batch.BatchCreate(files)
	var name string
	if len(files) > 0 {
		name = files[0].Name
	}
	fsys.end(opBatchCreate, name, span, start, err, filesKey.Int(len(files)))
	return err
}

// newTelemetryFS wraps inner as a [types.WriteFS] that reports its operations to
// tracerProvider and meterProvider, as selected by cfg. Close always delegates
// to inner without being reported.
func newTelemetryFS(ctx context.Context, inner types.WriteFS, cfg Options, tracerProvider trace.TracerProvider, meterProvider metric.MeterProvider) (types.WriteFS, error) {
	fsys := &telemetryFS{
		inner: inner,
		cfg:   cfg,
		ctx:   context.WithoutCancel(ctx),
	}

	system := systemOf(inner)
	for op, name := range operationNames {
		attrs := make([]attribute.KeyValue, 0, 3)
		attrs = append(attrs, operationKey.String(name))
		if system != "" {
			attrs = append(attrs, systemKey.String(system))
		}
		fsys.spanNames[op] = "ufs." + name
		fsys.spanOptions[op] = []trace.SpanStartOption{trace.WithAttributes(attrs...)}
		for class, className := range errorClassNames {
			classAttrs := attrs
			if className != "" {
				classAttrs = slices.Concat(attrs, []attribute.KeyValue{errorTypeKey.String(className)})
			}
			fsys.recordAttrs[op][class] = []metric.RecordOption{metric.WithAttributeSet(attribute.NewSet(classAttrs...))}
		}
	}

	if cfg.Traces {
		fsys.tracer = tracerProvider.Tracer(scopeName)
	}
	if cfg.Metrics {
		duration, err := meterProvider.Meter(scopeName).Float64Histogram(
			durationMetricName,
			metric.WithUnit("s"),
			metric.WithDescription("Duration of file system operations."),
			metric.WithExplicitBucketBoundaries(durationBuckets...),
		)
		if err != nil {
			return nil, fmt.Errorf("cannot create telemetryFS, %w", err)
		}
		fsys.duration = duration
	}

	watcher, watches := inner.(types.Watcher)
	batch, batches := inner.(types.BatchCreateFS)
	switch {
	case watches && batches:
		return &watchBatchTelemetryFS{
			watchTelemetryFS: &watchTelemetryFS{telemetryFS: fsys, watcher: watcher},
			batch:            batch,
		}, nil
	case watches:
		return &watchTelemetryFS{telemetryFS: fsys, watcher: watcher}, nil
	case batches:
		return &batchTelemetryFS{telemetryFS: fsys, batch: batch}, nil
	}
	return fsys, nil
}

// systemOf returns the URI scheme of fsys, or "" when it has no URI.
func systemOf(fsys types.WriteFS) string {
	u, err := fsys.URI()
	if err != nil || u == nil {
		return ""
	}
	return u.Scheme
}

// begin starts reporting an operation. The results are passed to end once the
// wrapped file system returns.
func (fsys *telemetryFS) begin(op operation) (trace.Span, time.Time) {
	var span trace.Span
	if fsys.tracer != nil {
		_, span = fsys.tracer.Start(fsys.ctx, fsys.spanNames[op], fsys.spanOptions[op]...)
	}
	var start time.Time
	if fsys.duration != nil {
		start = time.Now()
	}
	return span, start
}

func (fsys *telemetryFS) end(op operation, name string, span trace.Span, start time.Time, err error, extra ...attribute.KeyValue) {
	fsys.endRename(op, name, "", span, start, err, extra...)
}

// endRename is end for an operation with a second path, newName, which is
// reported as ufs.new_path unless it is empty. extra carries the attributes of
// one operation only, such as the number of files in a batch.
func (fsys *telemetryFS) endRename(op operation, name, newName string, span trace.Span, start time.Time, err error, extra ...attribute.KeyValue) {
	if fsys.duration != nil {
		fsys.duration.Record(fsys.ctx, time.Since(start).Seconds(), fsys.recordAttrs[op][classify(err)]...)
	}
	if span == nil {
		return
	}
	// The path is set here rather than at the start so that a span that is
	// not sampled does not pay for the attribute.
	if span.IsRecording() {
		span.SetAttributes(pathKey.String(name))
		if newName != "" {
			span.SetAttributes(newPathKey.String(newName))
		}
		if len(extra) > 0 {
			span.SetAttributes(extra...)
		}
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
	}
	span.End()
}

func (fsys *telemetryFS) Open(name string) (fs.File, error) {
	span, start := fsys.begin(opOpen)
	f, err := fsys.inner.Open(name)
	fsys.end(opOpen, name, span, start, err)
	return f, err
}

func (fsys *telemetryFS) Close() error {
	return fsys.inner.Close()
}
