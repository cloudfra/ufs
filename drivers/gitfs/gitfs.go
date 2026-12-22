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

// Package gitfs provides a read-only ufs file system with the contents of a
// git repository, cloned into a temporary directory when it is opened. Every
// write is refused with fs.ErrPermission: the clone is deleted when the file
// system is closed, so nothing written to it could reach the repository.
// Importing it registers URIs ending in ".git" with [ufs.New]:
//
//	import _ "github.com/cloudfra/ufs/drivers/gitfs"
//
// A repository reached over the network (https://, http://, ssh:// or git://)
// is cloned only from a public address: connections and redirects to the
// loopback interface, a private network or a link-local address such as a
// cloud metadata endpoint are refused, as they are for an archive download. A
// local path or file:// URI is cloned as it is.
//
// The driver is unavailable on GOOS=aix and GOOS=wasip1, where go-git does
// not build; there, these URIs are not matched.
package gitfs

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/core"
	"github.com/cloudfra/ufs/drivers/decorators/readonlyfs"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/drivers/uri"
	"github.com/cloudfra/ufs/internal/httputil"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/client"
)

func init() {
	ufs.Register(ufs.NewDriver("git", New, isGitFSUri, 1, true, false))
}

// prepareGitDirectory clones the repository gitURL into the directory name.
// Each set of clone options is tried in turn until one works; if none does,
// the error holds the error of every attempt.
func prepareGitDirectory(ctx context.Context, name string, gitURL string) error {
	var errs []error
	cloned := false
	for attempt, opts := range cloneOptions(gitURL) {
		// Do not start a clone, or another attempt, once the caller gave up.
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		if attempt > 0 {
			// An interrupted attempt leaves a partial worktree and a .git
			// directory behind, and go-git refuses a target that already holds
			// a repository, so a retry without this trips over the failure it
			// is meant to recover from.
			if err := osutil.RemoveContents(name); err != nil {
				errs = append(errs, fmt.Errorf("could not reset the clone target %s: %w", name, err))
				break
			}
		}
		_, err := git.PlainCloneContext(ctx, name, opts)
		if err == nil {
			cloned = true
			break
		}
		errs = append(errs, err)
	}
	if !cloned {
		return fmt.Errorf("could not clone %s, %w", gitURL, ufserrors.Join(errs...))
	}

	osutil.TryDeleteDirectory(filepath.Join(name, ".git"))
	osutil.TryDeleteFile(filepath.Join(name, ".gitignore"))
	osutil.TryDeleteFile(filepath.Join(name, ".gitmodules"))
	return nil
}

// New returns a read-only file system with the contents of the git repository
// name, which must end in ".git". The repository is cloned into a temporary
// directory that is removed when the file system is closed.
//
// Every write is refused with [fs.ErrPermission], as the package doc
// promises. The clone is scratch space that Close deletes and nothing in it
// ever reaches the repository, so a write it accepted would be lost without a
// word; a caller that wants a writable copy copies the content out.
func New(ctx context.Context, name string) (types.WriteFS, error) {
	if !isGitFSUri(name) {
		return nil, fmt.Errorf("%q is not a valid git repository", name)
	}

	clone, err := core.NewTempMountFS(ctx, name, func(tempDir string) error {
		return prepareGitDirectory(ctx, tempDir, name)
	})
	if err != nil {
		return nil, err
	}
	view, ok := readonlyfs.New(clone).(readOnlyView)
	if !ok {
		return nil, ufserrors.Join(fmt.Errorf("the read-only view of %q does not refuse OpenFile and Rename", name), clone.Close())
	}
	return &gitFS{readOnlyView: view, clone: clone}, nil
}

// readOnlyView is the part of the read-only view that gitFS answers with:
// the read and write surface, every write refused, including the two writes
// beyond types.WriteFS that a caller asks for by type assertion.
type readOnlyView interface {
	types.WriteFS
	types.OpenFileFS
	types.RenameFS
}

// gitFS is the read-only view of a cloned repository. It answers with the
// view's methods, which refuse every write, but reports its own URI and
// identity: the view would record itself as a decorator in the URI, where a
// read-only driver marks itself with ufs.ro=true as archiveFS and embedFS do,
// and the view compares the file system it wraps, which is the clone.
type gitFS struct {
	readOnlyView
	clone types.WriteFS
}

// URI reports the address of the repository, marked read-only.
func (fsys *gitFS) URI() (*url.URL, error) {
	u, err := fsys.clone.URI()
	if err != nil || u == nil {
		return u, err
	}
	return uri.AddParameter(u, "ufs.ro", "true")
}

// IsSame reports whether other is this file system, or a gitfs file system
// over the same clone.
func (fsys *gitFS) IsSame(other fs.FS) bool {
	if o, ok := types.InnermostFS(other).(*gitFS); ok {
		return o == fsys || fsys.clone.IsSame(o.clone)
	}
	return other == fs.FS(fsys)
}

func cloneOptions(filePath string) []*git.CloneOptions {
	network := networkOptions()
	return []*git.CloneOptions{
		{
			URL:           filePath,
			Depth:         1,
			SingleBranch:  true,
			ClientOptions: network,
		},
		{
			URL:           filePath,
			Depth:         1,
			SingleBranch:  true,
			ReferenceName: plumbing.NewBranchReferenceName("main"),
			ClientOptions: network,
		},
	}
}

// networkOptions holds a clone to public addresses, with the same guard an
// archive download goes through ([httputil.RestrictedDialer]): a repository
// named by a URI must not turn ufs into a way to reach the loopback interface,
// a private network or a cloud metadata endpoint. The http and https
// transports use the restricted client, which also checks every redirect, and
// the ssh and git:// transports dial through the restricted dialer. A local
// path or file:// URI is not dialed and is not affected, as a local archive is
// not.
func networkOptions() []client.Option {
	return []client.Option{
		client.WithHTTPClient(httputil.NewRestrictedClient(0)),
		client.WithDialer(httputil.RestrictedDialer().DialContext),
	}
}

func isGitFSUri(uri string) bool {
	return strings.HasSuffix(strings.ToLower(uri), ".git")
}
