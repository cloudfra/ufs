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

// Package gcsfs provides a ufs file system backed by a Google Cloud Storage
// bucket. Importing it registers the gs:// scheme with [ufs.New]:
//
//	import _ "github.com/cloudfra/ufs/drivers/gcsfs"
//
// The implementation is split by the interface each method belongs to, one file
// per interface: this one holds the file-system value, the handles and what
// [types.SimpleFS] asks for, the siblings named gcsfs_<interface>.go hold the
// rest, and gcsfs_notify.go already holds [types.Watcher].
package gcsfs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cloud.google.com/go/storage"
	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/drivers/uri"
	"github.com/cloudfra/ufs/internal/google"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/iterator"
	"google.golang.org/api/option"
)

const (
	minChunkSize = 512 * 1024
	gcsFSPrefix  = "gs:"

	// subscriptionParam is the URI query parameter that names the Pub/Sub
	// subscription Watch pulls notifications from. It carries the "ufs." prefix
	// because a query parameter written without one names a mount point inside
	// the file system rather than a setting of it.
	subscriptionParam = "ufs.subscription"
)

var (
	_ types.WriteFS = (*gcsFS)(nil)
	_ types.File    = (*gcsFile)(nil)
)

func init() {
	ufs.Register(ufs.NewDriver("gcs", New, isGCSFSUri, 1, true, true))
}

// gcsFS reads ctx, bucket and baseDir on every request, so they stay exactly as
// constructed for the whole life of the value: a caller that reaches a file
// system while another goroutine closes it keeps a usable context and answers
// either success or an error matching [fs.ErrClosed], never a panic.
type gcsFS struct {
	ctx          context.Context
	bucket       string
	baseDir      string
	client       *storage.Client
	subscription string
	psClientOpts []option.ClientOption

	// closed says Close has been called, after which this file system refuses
	// everything it would have put on the wire. It is claimed with
	// CompareAndSwap so that only the first Close reaches the client. Closing
	// the file system while it is still in use is the caller's to avoid: a
	// request already under way may meet the closed client and report its
	// error, and a caller that serves the file system concurrently (a host
	// mount or a grpc server) drains its own requests before it closes it.
	closed atomic.Bool

	// clientMu keeps Close from clearing the client's fields while listObjects
	// reads them: [storage.Client.Close] writes a field that starting a listing
	// reads without a lock. It is never held across a request.
	clientMu sync.RWMutex
}

// gcsFile represents an opened GCS object for reading, a virtual directory, or
// a GCS writer for an in-progress Create.
//
// An object is streamed for as long as it is read in order. The first ReadAt,
// or the first Read after a Seek elsewhere, downloads it whole into content,
// because one request for each small read would cost more than the object.
type gcsFile struct {
	name   string
	offset int64
	// object is pinned to the generation Open found, so that every download
	// for this handle answers with one version of the object.
	object *storage.ObjectHandle
	// reader streams object from readerOffset on, until the handle is loaded or
	// closed.
	reader       *storage.Reader
	readerOffset int64
	// loadMu lets parallel ReadAt calls, which [io.ReaderAt] allows, share one
	// download.
	loadMu     sync.Mutex
	loaded     bool
	closed     bool
	content    []byte
	isDir      bool
	size       int64
	modTime    time.Time
	dirEntries []fs.DirEntry
	dirOffset  int
	fsys       *gcsFS
	writer     *storage.Writer
}

func (f *gcsFile) Stat() (fs.FileInfo, error) {
	mode := fs.ModePerm
	if f.isDir {
		mode = fs.ModeDir | fs.ModePerm
	}
	return types.NewFileInfo(path.Base(f.name), f.size, mode, f.modTime), nil
}

func (f *gcsFile) Read(p []byte) (int, error) {
	if f.isDir {
		return 0, ufserrors.NewPathError(types.OpRead, f.name, fs.ErrInvalid)
	}
	if f.reader != nil && f.offset == f.readerOffset {
		n, err := f.reader.Read(p)
		f.offset += int64(n)
		f.readerOffset += int64(n)
		if err != nil && err != io.EOF {
			err = ufserrors.NewPathError(types.OpRead, f.name, err)
		}
		return n, err
	}
	if err := f.load(types.OpRead); err != nil {
		return 0, err
	}
	if f.offset >= int64(len(f.content)) {
		return 0, io.EOF
	}
	n := copy(p, f.content[f.offset:])
	f.offset += int64(n)
	return n, nil
}

// load downloads the whole object into content, once, and lets go of the
// stream. A handle with no object behind it has nothing to load.
func (f *gcsFile) load(op types.OpType) error {
	f.loadMu.Lock()
	defer f.loadMu.Unlock()
	if f.closed {
		return ufserrors.NewPathError(op, f.name, fs.ErrClosed)
	}
	if f.loaded || f.object == nil {
		return nil
	}
	if f.readerOffset != 0 {
		_ = f.closeReader() //nolint:errcheck // what was left of the stream is not wanted
	}
	if f.reader == nil {
		reader, err := f.object.NewReader(f.fsys.ctx)
		if err != nil {
			return ufserrors.NewPathError(op, f.name, err)
		}
		f.reader = reader
	}
	content := bytes.NewBuffer(make([]byte, 0, f.size+bytes.MinRead))
	_, err := content.ReadFrom(f.reader)
	// A failed read is reported again by the reader's Close.
	if closeErr := f.closeReader(); err == nil {
		err = closeErr
	}
	if err != nil {
		return ufserrors.NewPathError(op, f.name, err)
	}
	f.content = content.Bytes()
	f.loaded = true
	return nil
}

func (f *gcsFile) closeReader() error {
	if f.reader == nil {
		return nil
	}
	reader := f.reader
	f.reader, f.readerOffset = nil, 0
	return reader.Close()
}

func (f *gcsFile) ReadAt(p []byte, off int64) (int, error) {
	if f.isDir {
		return 0, ufserrors.NewPathError(types.OpReadAt, f.name, fs.ErrInvalid)
	}
	if off < 0 {
		return 0, ufserrors.NewPathError(types.OpReadAt, f.name, fmt.Errorf("offset=%d is before start of file: %w", off, fs.ErrInvalid))
	}
	if err := f.load(types.OpReadAt); err != nil {
		return 0, err
	}
	if off >= int64(len(f.content)) {
		return 0, io.EOF
	}
	n := copy(p, f.content[off:])
	if off+int64(n) >= int64(len(f.content)) {
		return n, io.EOF
	}
	return n, nil
}

func (f *gcsFile) Write(p []byte) (int, error) {
	return f.WriteString(string(p))
}

func (f *gcsFile) WriteString(s string) (int, error) {
	if f.writer == nil {
		return 0, ufserrors.NewPathError(types.OpWrite, f.name, fs.ErrInvalid)
	}
	return f.writer.Write([]byte(s))
}

func (f *gcsFile) Seek(offset int64, whence int) (int64, error) {
	if f.isDir {
		return 0, ufserrors.NewPathError(types.OpSeek, f.name, fs.ErrInvalid)
	}
	switch whence {
	case io.SeekStart:
		f.offset = offset
	case io.SeekCurrent:
		f.offset += offset
	case io.SeekEnd:
		size := f.size
		if f.loaded {
			size = int64(len(f.content))
		}
		f.offset = size + offset
	default:
		return 0, ufserrors.NewPathError(types.OpSeek, f.name, fmt.Errorf("offset=%d whence=%d: invalid whence: %w", offset, whence, fs.ErrInvalid))
	}
	if f.offset < 0 {
		computed := f.offset
		f.offset = 0
		return 0, ufserrors.NewPathError(types.OpSeek, f.name, fmt.Errorf("offset=%d whence=%d: position %d is before start of file: %w", offset, whence, computed, fs.ErrInvalid))
	}
	return f.offset, nil
}

func (f *gcsFile) Close() error {
	if f.writer != nil {
		w := f.writer
		f.writer = nil
		return w.Close()
	}
	f.closed = true
	return f.closeReader()
}

func (f *gcsFile) ReadDir(n int) ([]fs.DirEntry, error) {
	if !f.isDir {
		return nil, ufserrors.NewPathError(types.OpReadDirEntry, f.name, fs.ErrInvalid)
	}
	all := f.dirEntries
	if f.dirOffset >= len(all) {
		if n > 0 {
			return nil, io.EOF
		}
		return nil, nil
	}
	if n <= 0 {
		result := all[f.dirOffset:]
		f.dirOffset = len(all)
		return result, nil
	}
	end := min(f.dirOffset+n, len(all))
	result := all[f.dirOffset:end]
	f.dirOffset = end
	return result, nil
}

func (f *gcsFile) Readdir(n int) ([]fs.FileInfo, error) {
	if !f.isDir {
		return nil, ufserrors.NewPathError(types.OpReadDir, f.name, fs.ErrInvalid)
	}
	entries, err := f.ReadDir(n)
	if err != nil {
		return nil, err
	}
	infos := make([]fs.FileInfo, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		infos = append(infos, info)
	}
	return infos, nil
}

// Open answers a handle on an object, or on the virtual directory in front of
// the objects under a prefix. A closed file system reports [fs.ErrClosed].
func (fsys *gcsFS) Open(name string) (fs.File, error) {
	if name != pathutil.CwdPath {
		if err := pathutil.Validate(types.OpOpen, name); err != nil {
			return nil, err
		}
	}
	if fsys.closed.Load() {
		return nil, ufserrors.NewPathError(types.OpOpen, name, fs.ErrClosed)
	}
	return fsys.openObject(name)
}

// openObject is the bucket work Open was asked for, once Open has refused a
// closed file system.
func (fsys *gcsFS) openObject(name string) (fs.File, error) {
	if name == pathutil.CwdPath {
		entries, err := fsys.listDir("")
		if err != nil {
			return nil, ufserrors.NewPathError(types.OpOpen, pathutil.CwdPath, err)
		}
		return &gcsFile{
			name:       pathutil.CwdPath,
			isDir:      true,
			dirEntries: entries,
			fsys:       fsys,
		}, nil
	}

	// Use path.Join (not gcsJoin) so backslash characters are not normalized
	// to forward slashes — invalid fs.FS paths must not resolve to real objects.
	objPath := path.Join(fsys.baseDir, name)
	object := fsys.client.Bucket(fsys.bucket).Object(objPath)

	attrs, err := object.Attrs(fsys.ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		dir, err := fsys.openDir(name)
		if err != nil {
			return nil, err
		}
		return dir, nil
	}
	if err != nil {
		return nil, ufserrors.NewPathError(types.OpOpen, name, err)
	}
	f := &gcsFile{
		name:    name,
		object:  object.Generation(attrs.Generation),
		size:    attrs.Size,
		modTime: attrs.Updated,
		fsys:    fsys,
	}
	f.reader, err = f.object.NewReader(fsys.ctx)
	if err != nil {
		return nil, ufserrors.NewPathError(types.OpOpen, name, err)
	}
	if f.reader.Attrs.Decompressed {
		// The stored size says nothing about where the content ends, which Seek
		// has to know.
		if err := f.load(types.OpOpen); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// openDir answers a handle on the virtual directory name, which exists when
// there are objects under it.
func (fsys *gcsFS) openDir(name string) (*gcsFile, error) {
	entries, err := fsys.listDir(name)
	if err != nil {
		return nil, ufserrors.NewPathError(types.OpOpen, name, err)
	}
	if len(entries) == 0 {
		return nil, ufserrors.NewPathError(types.OpOpen, name, fs.ErrNotExist)
	}
	return &gcsFile{
		name:       name,
		isDir:      true,
		dirEntries: entries,
		fsys:       fsys,
		// Zero modTime keeps virtual-directory stat consistent across calls.
	}, nil
}

// listObjects starts a listing of the bucket, or reports [fs.ErrClosed] when
// Close got there first.
func (fsys *gcsFS) listObjects(query *storage.Query) (*storage.ObjectIterator, error) {
	fsys.clientMu.RLock()
	defer fsys.clientMu.RUnlock()
	if fsys.closed.Load() {
		return nil, fs.ErrClosed
	}
	return fsys.client.Bucket(fsys.bucket).Objects(fsys.ctx, query), nil
}

// listDir lists the immediate children of a virtual GCS directory.
// name is the FS-relative path; pass "" or CwdPath for the root. Every caller
// of it — openObject, statObject and removeObject — has already refused a
// closed file system.
func (fsys *gcsFS) listDir(name string) ([]fs.DirEntry, error) {
	var listPrefix string
	if name == "" || name == pathutil.CwdPath {
		if fsys.baseDir != "" {
			listPrefix = fsys.baseDir + "/"
		}
	} else {
		listPrefix = path.Join(fsys.baseDir, name) + "/"
	}

	it, err := fsys.listObjects(&storage.Query{
		Prefix:    listPrefix,
		Delimiter: "/",
	})
	if err != nil {
		return nil, err
	}

	var entries []fs.DirEntry
	for {
		attrs, err := it.Next()
		if err == iterator.Done {
			break
		}
		if err != nil {
			return nil, err
		}
		if attrs.Prefix != "" {
			dirName := strings.TrimSuffix(strings.TrimPrefix(attrs.Prefix, listPrefix), "/")
			if dirName == "" {
				continue
			}
			entries = append(entries, fs.FileInfoToDirEntry(types.NewFileInfo(dirName, 0, fs.ModeDir|fs.ModePerm, time.Time{})))
		} else {
			fileName := strings.TrimPrefix(attrs.Name, listPrefix)
			if fileName == "" {
				continue
			}
			entries = append(entries, fs.FileInfoToDirEntry(types.NewFileInfo(fileName, attrs.Size, fs.ModePerm, attrs.Updated)))
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})
	return entries, nil
}

// Close makes this file system unusable and gives up the storage client it
// holds. Closing twice is not an error, and only the first call reaches the
// client. The context, bucket and prefix are left as constructed: blanking them
// here is what handed a nil context to a caller that had already read the field
// and was mid-request.
//
// An operation that starts after Close reports [fs.ErrClosed].
func (fsys *gcsFS) Close() error {
	if !fsys.closed.CompareAndSwap(false, true) {
		return nil
	}
	fsys.clientMu.Lock()
	defer fsys.clientMu.Unlock()
	return fsys.client.Close()
}

// New returns a file system for the gs://bucket/dir URI name, authenticating
// with the credential the URI names — ufs.credential or ufs.apiKey, resolved
// by the chain internal/google shares with drivers/gdrivefs. With no such
// parameter it uses the default Google Cloud credentials, and when those are
// unavailable it falls back to unauthenticated access, which works for
// public buckets.
func New(ctx context.Context, name string) (types.WriteFS, error) {
	return makeGCSFS(ctx, name)
}

func makeGCSFS(ctx context.Context, name string) (*gcsFS, error) {
	_, params, err := uri.RemoveParameter(name, []string{google.ParamCredential, google.ParamAPIKey})
	if err != nil {
		return nil, err
	}
	settings := google.Settings{}
	if settings.CredentialFile, _ = params[google.ParamCredential]; settings.CredentialFile == "" {
		if _, ok := params[google.ParamCredential]; ok {
			return nil, fmt.Errorf("parameter %q is empty, name the path of a credentials JSON file", google.ParamCredential)
		}
	}
	if settings.APIKey, _ = params[google.ParamAPIKey]; settings.APIKey == "" {
		if _, ok := params[google.ParamAPIKey]; ok {
			return nil, fmt.Errorf("parameter %q is empty", google.ParamAPIKey)
		}
	}
	clientOptions, source, err := google.Resolve(settings)
	if err != nil {
		return nil, err
	}
	gcsClient, err := storage.NewClient(ctx, clientOptions...)
	if err != nil {
		// Only the application default chain's failure to find a credential
		// falls back to unauthenticated access: an explicitly named
		// credential that cannot be used is an error, not a request to go
		// anonymous.
		if source != google.SourceADC || !strings.Contains(err.Error(), "credentials") {
			return nil, err
		}
		noauthGCSClient, noauthErr := storage.NewClient(ctx, option.WithoutAuthentication())
		if noauthErr != nil {
			return nil, err
		}
		gcsClient = noauthGCSClient
	}

	return makeGCSFSWithClient(ctx, gcsClient, name)
}

// NewWithClient returns a file system for the gs://bucket/dir URI name that
// uses gcsClient for every request, for callers that need custom credentials,
// endpoints, or options.
func NewWithClient(ctx context.Context, gcsClient *storage.Client, name string) (types.WriteFS, error) {
	return makeGCSFSWithClient(ctx, gcsClient, name)
}

func makeGCSFSWithClient(ctx context.Context, gcsClient *storage.Client, name string) (*gcsFS, error) {
	bucket, objectDir, err := parseGCSPath(name, types.OpInit)
	if err != nil {
		return nil, err
	}
	var subscription string
	if u, err := url.Parse(name); err == nil {
		subscription = u.Query().Get(subscriptionParam)
	}
	return &gcsFS{
		ctx:          ctx,
		client:       gcsClient,
		bucket:       bucket,
		baseDir:      objectDir,
		subscription: subscription,
	}, nil
}

func getChunkSize(size int) int {
	if size < minChunkSize {
		return minChunkSize
	}
	if size*2 > googleapi.DefaultUploadChunkSize {
		return googleapi.DefaultUploadChunkSize
	}
	return size * 2
}

func gcsJoin(parts ...string) string {
	path := strings.ReplaceAll(strings.Join(parts, "/"), "\\", "/")
	path = strings.TrimLeft(path, "/")
	prefix := ""
	after, ok := strings.CutPrefix(path, "gs://")
	if ok {
		prefix = "gs://"
		path = after
	}
	path = pathutil.CoerceUnix(filepath.Clean(path))
	if path == pathutil.CwdPath {
		return prefix
	}
	return prefix + path
}

func parseGCSPath(p string, op types.OpType) (string, string, error) {
	raw := p
	// Strip query string before parsing bucket/prefix.
	if idx := strings.IndexByte(p, '?'); idx >= 0 {
		p = p[:idx]
	}
	after, ok := strings.CutPrefix(p, "gs://")
	if !ok {
		return "", "", ufserrors.NewPathError(op, raw, fmt.Errorf("'%s' does not contain the gs:// prefix", raw))
	}
	parts := strings.SplitN(after, "/", 2)
	if len(parts) == 0 || parts[0] == "" {
		return "", "", ufserrors.NewPathError(op, raw, fmt.Errorf("'%s' does not have a bucket name", raw))
	}
	if len(parts) == 2 {
		return parts[0], strings.TrimSuffix(parts[1], "/"), nil
	}
	return parts[0], "", nil
}

func isGCSFSUri(name string) bool {
	return strings.HasPrefix(name, gcsFSPrefix)
}
