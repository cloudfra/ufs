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

// Package restrictfs wraps a file system so that the entries a policy marks stay
// visible and cannot be reached. A restricted entry keeps its name and its type
// in every listing, Stat and Lstat describe it with zero values, and every
// operation that would read, replace, move or remove it fails with
// [ErrProtected]. The policy is separate from the wrapper: [SensitiveFilePolicy]
// is the one it ships, and [Options] takes any other [Policy].
//
// The wrapper decides by the entry a path leads to and not only by its spelling.
// It follows symbolic links itself, and restricts a path whose entry it cannot
// tell: one that leads out of the file system or in a circle, or a short name of
// Windows. An operation on a folder that would move or remove a restricted entry
// with it is refused as well. Hard links are entries of their own, each judged by
// its own name, except for the application's own files in [Options], which are
// found by which file they are.
//
// A policy may also judge content. A small file is looked into when it is opened,
// and refused then; a listing does not know yet and describes it in full. What
// somebody writes to a file that is open already is not looked at again.
//
// Some secrets are not found: a key in a format of its own under a clean name, such
// as an exported key ring of GnuPG, a key store that is larger than what is looked
// into, and what is packed in an archive that somebody downloads whole. "*.pem" on the other hand also marks public
// certificates, which often go by it.
//
// Every component of a path is looked at with a Lstat of its own, which is a
// request each on a remote file system.
//
// Put the wrapper outermost, around the file system that [ufs.New] returned. A
// guard below a mount point does not see what a sibling mount or an archive
// opened above it serves. It is a guard in process and not a sandbox: a caller
// that holds the inner file system, takes it from InnerFS, opens the URI again
// or reads the backing storage is not restricted. A path is judged once per
// operation, before it, so a link that somebody else puts in its place in
// between is followed.
//
// The implementation is split by the interface each method belongs to, one file
// per interface: this one holds what [types.SimpleFS] asks for and the refusals
// the others share, and the siblings named restrictfs_<interface>.go hold the
// rest. The inner file system is never embedded, because a promoted method would
// skip the policy.
//
// [ufs.New]: https://pkg.go.dev/github.com/cloudfra/ufs#New
package restrictfs

import (
	"errors"
	"io/fs"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
)

var _ types.FS = (*restrictFS)(nil)

// ErrProtected says that a file system refused a path because its access policy
// restricts it. It matches [fs.ErrPermission], so a caller that only asks
// whether access is allowed sees a permission failure.
var ErrProtected error = protectedError{}

// protectedError is the reason behind every refusal, told as a permission
// failure so that [errors.Is] finds [fs.ErrPermission] in it.
type protectedError struct{}

func (protectedError) Error() string {
	return "restricted by the access policy"
}

// Is reports a match for [fs.ErrPermission], the standard error a refusal
// stands for.
func (protectedError) Is(target error) bool {
	return target == fs.ErrPermission
}

// Options configures what a wrapper restricts. The zero Options selects the
// shipped policy with its default catalog.
type Options struct {
	// Policy decides what is restricted. Nil selects a [SensitiveFilePolicy]
	// over the other fields, which must be empty beside a Policy.
	Policy Policy `yaml:"-"`
	// Patterns are the names the shipped policy restricts, see
	// [NewSensitiveFilePolicy]. Empty selects [DefaultPatterns].
	Patterns []string `yaml:"patterns"`
	// Markers are the texts the shipped policy restricts a file for, see
	// [NewSensitiveFilePolicy]. Empty selects [DefaultMarkers].
	Markers []string `yaml:"markers"`
	// ScanBytes is the size up to which a file is read when it is opened, so that
	// the policy can judge its content. Zero selects 64 KiB, and a negative one
	// leaves content alone. What is larger is judged by its name only.
	ScanBytes int `yaml:"scanBytes"`
	// Files are paths on the host of files that belong to the application, such
	// as its own key and configuration. Each is restricted beside what the
	// policy marks, whichever name or link leads to it, and also while it does
	// not exist or after it was replaced.
	Files []string `yaml:"files"`
	// MountPoints are paths in the wrapped file system that somebody chose to
	// mount something at, such as "secrets". One that the policy would restrict
	// for its name is not, and what is in it is judged by its path from there.
	MountPoints []string `yaml:"mountPoints"`
}

// restrictFS passes on to an inner file system what its policy leaves alone.
type restrictFS struct {
	inner  types.FS
	policy Policy
	files  hostFiles
	scan   *scanner
}

// New returns a wrapper around inner that restricts the entries its policy
// marks. It reports an error for options that would restrict something other
// than what they say, such as a malformed pattern.
func New(inner types.FS, opts Options) (types.FS, error) {
	policy := opts.Policy
	if policy == nil {
		shipped, err := NewSensitiveFilePolicy(opts.Patterns, opts.Markers)
		if err != nil {
			return nil, err
		}
		policy = shipped
	} else if len(opts.Patterns) > 0 || len(opts.Markers) > 0 {
		return nil, errors.New("restrictfs: Patterns and Markers configure the shipped policy and cannot be combined with a Policy")
	}

	exempted, err := exemptMounts(policy, opts.MountPoints)
	if err != nil {
		return nil, err
	}
	files, err := newHostFiles(opts.Files)
	if err != nil {
		return nil, err
	}
	fsys := &restrictFS{inner: inner, policy: exempted, files: files, scan: newScanner(policy, opts.ScanBytes)}
	if watcher, ok := inner.(types.Watcher); ok {
		return &watchRestrictFS{restrictFS: fsys, watcher: watcher}, nil
	}

	return fsys, nil
}

func (fsys *restrictFS) Open(name string) (fs.File, error) {
	place, err := fsys.admit(types.OpOpen, name)
	if err != nil {
		return nil, err
	}
	file, err := fsys.inner.Open(name)
	if err != nil {
		return nil, err
	}

	return fsys.guardHandle(place, file, access{reads: true, keeps: true})
}

func (fsys *restrictFS) Close() error {
	return fsys.inner.Close()
}

// admit validates name and refuses it when it is restricted, and otherwise
// reports the place it leads to.
func (fsys *restrictFS) admit(op types.OpType, name string) (place, error) {
	return fsys.admitWith(op, name, walk{fsys: fsys})
}

// admitWith is admit by a walk of the caller's choice.
func (fsys *restrictFS) admitWith(op types.OpType, name string, w walk) (place, error) {
	if err := pathutil.Validate(op, name); err != nil {
		return place{}, err
	}
	place, err := fsys.resolveWith(op, name, w)
	if err != nil {
		return place, err
	}
	if place.restricted {
		return place, ufserrors.NewPathError(op, name, ErrProtected)
	}

	return place, nil
}

// admitTree is admit for an operation that takes everything below name along.
func (fsys *restrictFS) admitTree(op types.OpType, name string) error {
	place, err := fsys.admit(op, name)
	if err != nil {
		return err
	}
	held, err := fsys.holdsRestricted(place, fsys.listedIdentities())
	if err != nil {
		return opError(op, name, err)
	}
	if held {
		return ufserrors.NewPathError(op, name, ErrProtected)
	}

	return nil
}

// opError reports err under the operation and the name the caller used, rather
// than under the lookup that met it.
func opError(op types.OpType, name string, err error) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		err = pathErr.Err
	}

	return ufserrors.NewPathError(op, name, err)
}
