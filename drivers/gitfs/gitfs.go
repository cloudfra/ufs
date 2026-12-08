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
// git repository, cloned into a temporary directory when it is opened.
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
	"path/filepath"
	"strings"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/core"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/httputil"
	"github.com/cloudfra/ufs/internal/osutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"github.com/go-git/go-git/v6"
	"github.com/go-git/go-git/v6/plumbing"
	"github.com/go-git/go-git/v6/plumbing/client"
)

func init() {
	ufs.Register(ufs.NewDriver("git", New, isGitFSUri, 1, true, true))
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

// New returns a file system with the contents of the git repository name,
// which must end in ".git". The repository is cloned into a temporary
// directory that is removed when the file system is closed.
func New(ctx context.Context, name string) (types.WriteFS, error) {
	if !isGitFSUri(name) {
		return nil, fmt.Errorf("%q is not a valid git repository", name)
	}

	return core.NewTempMountFS(ctx, name, func(tempDir string) error {
		return prepareGitDirectory(ctx, tempDir, name)
	})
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
