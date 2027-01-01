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

//go:build linux

package host

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"os"
	"path"
	"sync"
	"syscall"
	"time"

	fusefs "github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"

	"github.com/cloudfra/ufs/drivers/polyfills"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/drivers/wrappers/syncfs"
	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/ufserrors"
	"github.com/cloudfra/ufs/ops"
)

// Every operation that changes the tree goes through the entry point in
// drivers/polyfills (or ops.Rename) for the ufs interface it maps to, so a
// driver that implements the interface natively is used directly and one that
// does not gets the polyfill's emulation, or its unimplemented error, which is
// answered with ENOTSUP:
//
//   - Open, Create: [types.OpenFileFS] through polyfills.OpenFile, so O_TRUNC,
//     O_EXCL and a write that keeps the content are what the driver makes of
//     them, and a new file gets the mode it is created with.
//   - Mkdir: [types.MkdirFS] through polyfills.Mkdir, one level only.
//   - Setattr: [types.ChmodFS]; [types.ChownFS], or [types.LchownFS] for a
//     symbolic link; [types.ChtimesFS]; and a truncate of the handle, of a
//     handle opened for it, or an O_TRUNC open for a truncate to zero.
//   - Symlink: [types.SymlinkFS]. Link: [types.LinkFS].
//   - Unlink, Rmdir: [types.RemoveFS]. Rename: ops.Rename ([types.RenameFS]).
//   - Fsync: the Sync of the driver's handle, when it has one.
//
// Not implemented FUSE operations (ufs has no interface for these):
//   - Mknod    (device nodes, FIFOs and sockets; a regular file is Create)
//   - Rename with RENAME_EXCHANGE or RENAME_WHITEOUT
//   - Xattr    (getxattr, setxattr, listxattr, removexattr)
//   - Locking  (getlk, setlk, setlkw)
//   - Fallocate
//   - CopyFileRange: [types.CopyFileFS] copies a whole file to a name that
//     does not exist yet, while copy_file_range(2) copies a range between two
//     handles that are open already; the kernel falls back to reads and writes.
//   - Statfs: [types.DeviceInfoGet] reports no capacity, so the zeroed answer
//     go-fuse gives is all there is to say.

// roFuseNode is the read-only FUSE node interface: stat, lookup, directory
// listing, file open (read path only), symlink resolution and fsync.
type roFuseNode interface {
	fusefs.NodeGetattrer
	fusefs.NodeLookuper
	fusefs.NodeReaddirer
	fusefs.NodeOpener
	fusefs.NodeReadlinker
	fusefs.NodeFsyncer
}

// rwFuseNode extends roFuseNode with write operations: file creation, directory
// creation, file deletion, directory removal, renaming, links, and changes of
// attributes.
type rwFuseNode interface {
	roFuseNode
	fusefs.NodeCreater
	fusefs.NodeMkdirer
	fusefs.NodeUnlinker
	fusefs.NodeRmdirer
	fusefs.NodeRenamer
	fusefs.NodeSetattrer
	fusefs.NodeSymlinker
	fusefs.NodeLinker
}

// fuseFileHandler provides read, write, and release operations on an open file
// handle within the FUSE mount.
type fuseFileHandler interface {
	fusefs.FileReader
	fusefs.FileWriter
	fusefs.FileReleaser
}

// renameNoReplace is the rename flag RENAME_NOREPLACE, which go-fuse does not
// name.
const renameNoReplace = 0x1

// fuseOpenFlags are the open(2) flags handed on to the driver: the access mode
// and the flags that decide whether a name is created or emptied. O_APPEND is
// left out because the kernel already sends every append write at the end of
// the file, and a handle opened for append refuses a write at an offset (an
// [os.File] does). The rest (O_NONBLOCK, O_DIRECT, O_SYNC, FMODE_EXEC, ...)
// mean nothing to a ufs file system.
const fuseOpenFlags = syscall.O_ACCMODE | syscall.O_CREAT | syscall.O_EXCL | syscall.O_TRUNC

var (
	fuseAttrTimeout = time.Second

	// processOwner is the owner reported for a node whose file information
	// names none, which is every node of a driver other than the local disk.
	// Without it every such node would belong to root, and the access check
	// go-fuse answers access(2) with would refuse the user who mounted it.
	processOwner = fuse.Owner{Uid: clampToUint32(os.Getuid()), Gid: clampToUint32(os.Getgid())}

	_ rwFuseNode      = (*fuseNode)(nil)
	_ fuseFileHandler = (*fuseFileHandle)(nil)
)

// volumeLimit is one because mounting brings up and tears down a mount helper
// that inherits this process's file descriptors, which the kernel flushes
// against the volume each one belongs to: with two volumes mounted, closing
// one can wait forever on files held open on the other.
const volumeLimit = 1

func mount(ctx context.Context, fsys types.ReadFS, mountPath string) (MountServer, error) {
	// The slot is claimed before mounting so that no other volume can start
	// while this mount's helpers are running, and is held until unmounting.
	claimed, err := volumes.claim(mountPath)
	if err != nil {
		return nil, err
	}

	root := &fuseNode{fsys: fsys}

	// TODO: Accept mount options (e.g. forwarding the URI query parameter
	// "debug" to enable fuse.MountOptions.Debug) so callers can tune behavior.
	opts := &fusefs.Options{
		AttrTimeout:  &fuseAttrTimeout,
		EntryTimeout: &fuseAttrTimeout,
		MountOptions: fuseMountOptions(fsys),
	}

	// fusefs.Mount waits for the mount itself, so waiting again would repeat its
	// blocking open against a live mount. Its calls are spelled out here because
	// it discards the server when that wait fails, leaving a mount this process
	// can neither unmount nor account for.
	server, err := fuse.NewServer(fusefs.NewNodeFS(root, opts), mountPath, &opts.MountOptions)
	if err != nil {
		claimed.release()
		return nil, err
	}

	go server.Serve()
	hostServer := &fuseHostServer{server: server, volume: claimed}
	// Recorded before waiting so that ReleaseMounts can unmount a mount whose
	// wait failed.
	claimed.setServer(hostServer)
	if err := server.WaitMount(); err != nil {
		// The slot stays claimed: this mounted the volume and go-fuse keeps its
		// serve loop running, so an untracked volume would expose it to the next
		// mount.
		return nil, fmt.Errorf("%w: the volume at %q stays held until ReleaseMounts closes it", err, mountPath)
	}

	go func() {
		<-ctx.Done()
		if err := hostServer.Close(); err != nil {
			slog.DebugContext(ctx, "fuse mount server is unmounting volume", "error", err)
		}
	}()

	return hostServer, nil
}

// fuseMountOptions returns the options fsys is mounted with.
//
// With atomic O_TRUNC the kernel sends open(O_TRUNC) of an existing file as one
// OPEN that carries the flag, rather than an OPEN without it followed by a
// SETATTR of size zero. A driver that writes whole files can only empty a file
// by replacing it, which an open can ask for and the truncate of an open
// handle cannot, so without it such a file could not be overwritten.
func fuseMountOptions(fsys types.ReadFS) fuse.MountOptions {
	return fuse.MountOptions{
		FsName:            fsys.String(),
		Name:              "ufs",
		ExtraCapabilities: fuse.CAP_ATOMIC_O_TRUNC,
	}
}

type fuseHostServer struct {
	server *fuse.Server
	volume *volume

	// fuse.Server.Unmount is not safe to call from two goroutines, and both
	// Close and the context watcher in mount call it.
	unmountOnce sync.Once
	unmountErr  error
}

// Close unmounts the file system. It is safe to call more than once and from
// any goroutine; every call returns the result of the first.
func (s *fuseHostServer) Close() error {
	s.unmountOnce.Do(func() {
		s.unmountErr = s.server.Unmount()
		// Unmounting returned, so this volume can no longer affect another
		// mount even if the helper reported an error. A close that never
		// returns keeps the slot claimed and rejects further mounts.
		s.volume.release()
	})
	return s.unmountErr
}

func (s *fuseHostServer) Wait() {
	s.server.Wait()
}

// fuseNode adapts a types.ReadFS path to go-fuse's InodeEmbedder. Its path is
// read from the inode tree rather than stored, so that it follows a rename of
// the node or of a directory above it.
type fuseNode struct {
	fusefs.Inode
	fsys types.ReadFS
}

// fsPath returns the path of n in fsys.
func (n *fuseNode) fsPath() string {
	if p := n.Path(nil); p != "" {
		return p
	}
	return pathutil.CwdPath
}

func (n *fuseNode) childPath(name string) string {
	return path.Join(n.fsPath(), name)
}

func (n *fuseNode) newChild(ctx context.Context, fi fs.FileInfo) *fusefs.Inode {
	child := &fuseNode{fsys: n.fsys}
	return n.NewPersistentInode(ctx, child, fusefs.StableAttr{Mode: fuseMode(fi.Mode())})
}

// writable reports whether the mounted file system can be changed at all. A
// file system that is only a [types.ReadFS] is answered with EROFS before any
// interface for the change is looked for.
func (n *fuseNode) writable() bool {
	_, ok := n.fsys.(types.WriteFS)
	return ok
}

// Getattr reports the node itself rather than what a symbolic link points at:
// the kernel follows links on its own, with Readlink.
func (n *fuseNode) Getattr(_ context.Context, _ fusefs.FileHandle, out *fuse.AttrOut) syscall.Errno {
	fi, err := n.fsys.Lstat(n.fsPath())
	if err != nil {
		return fuseErrno(err)
	}
	fuseAttrFromFileInfo(fi, &out.Attr)
	return 0
}

func (n *fuseNode) Lookup(ctx context.Context, name string, out *fuse.EntryOut) (*fusefs.Inode, syscall.Errno) {
	return n.lookupChild(ctx, name, out)
}

// lookupChild answers a lookup of name, the name of a child of n, with the
// inode the tree already holds for it, or a new inode when it holds none.
// A driver hands over no inode number for go-fuse to deduplicate by, so the
// tree's own child is all there is to keep the name's identity stable, and it
// has to be kept: a lookup revalidating an entry the kernel has cached hands
// the kernel a different file every time when a fresh inode is answered, and
// the open files and notification watches it held against the old one then
// go on looking at a file that no change is ever made to.
func (n *fuseNode) lookupChild(ctx context.Context, name string, out *fuse.EntryOut) (*fusefs.Inode, syscall.Errno) {
	fi, err := n.fsys.Lstat(n.childPath(name))
	if err != nil {
		return nil, fuseErrno(err)
	}
	child := n.GetChild(name)
	if child == nil {
		child = n.newChild(ctx, fi)
	}
	fuseAttrFromFileInfo(fi, &out.Attr)
	return child, 0
}

func (n *fuseNode) Readdir(_ context.Context) (fusefs.DirStream, syscall.Errno) {
	entries, err := n.fsys.ReadDir(n.fsPath())
	if err != nil {
		return nil, fuseErrno(err)
	}
	// The kernel takes only the type of each entry from a listing, which the
	// entry carries itself, so no entry is asked for the full file information
	// that a driver may have to look up.
	fuseEntries := make([]fuse.DirEntry, len(entries))
	for i, e := range entries {
		fuseEntries[i] = fuse.DirEntry{
			Name: e.Name(),
			Mode: fuseMode(e.Type()),
		}
	}
	return fusefs.NewListDirStream(fuseEntries), 0
}

// Open opens the node's file. A plain read is Open; an open that writes or
// truncates goes to polyfills.OpenFile, which hands the flags to the driver's
// own OpenFile and otherwise emulates them with Create. A write that keeps the
// content needs the driver's OpenFile and is ENOTSUP without it, because Create
// would throw the content away.
func (n *fuseNode) Open(_ context.Context, flags uint32) (fusefs.FileHandle, uint32, syscall.Errno) {
	flag := int(flags & fuseOpenFlags)
	if flag == os.O_RDONLY {
		f, err := n.fsys.Open(n.fsPath())
		if err != nil {
			return nil, 0, fuseErrno(err)
		}
		return newFuseFileHandle(f), 0, 0
	}
	if !n.writable() {
		return nil, 0, syscall.EROFS
	}
	f, err := polyfills.OpenFile(n.fsys, n.fsPath(), flag, 0)
	if err != nil {
		return nil, 0, fuseErrno(err)
	}
	return newFuseFileHandle(f), 0, 0
}

func (n *fuseNode) Readlink(_ context.Context) ([]byte, syscall.Errno) {
	target, err := n.fsys.ReadLink(n.fsPath())
	if err != nil {
		return nil, fuseErrno(err)
	}
	return []byte(target), 0
}

// Create creates and opens name through polyfills.OpenFile with the open flags
// and the mode the kernel passes (the umask already applied): O_EXCL is
// honored, and a driver with its own OpenFile gives the new file that mode.
func (n *fuseNode) Create(ctx context.Context, name string, flags uint32, mode uint32, out *fuse.EntryOut) (*fusefs.Inode, fusefs.FileHandle, uint32, syscall.Errno) {
	if !n.writable() {
		return nil, nil, 0, syscall.EROFS
	}
	childPath := n.childPath(name)
	f, err := polyfills.OpenFile(n.fsys, childPath, int(flags&fuseOpenFlags)|os.O_CREATE, fileModeFromPOSIX(mode))
	if err != nil {
		return nil, nil, 0, fuseErrno(err)
	}
	fi, statErr := n.fsys.Lstat(childPath)
	if errors.Is(statErr, fs.ErrNotExist) {
		// The create was accepted but the driver has nothing to report about the
		// name yet, which is what a Create that delivers at Close means: the
		// whole-file upload of drivers/grpcfs leaves the served file system
		// untouched until the handle is released. The kernel asked for this entry
		// and the driver took the create, so the mode the kernel asked for and an
		// empty file are all that can honestly be answered here; what the name
		// really holds arrives at the next lookup, once the write is in.
		fi = types.NewFileInfo(name, 0, fileModeFromPOSIX(mode), time.Now())
	} else if statErr != nil {
		if err := f.Close(); err != nil {
			slog.WarnContext(ctx, "error closing file", "error", err, "stat.error", statErr, "name", childPath)
		}
		return nil, nil, 0, fuseErrno(statErr)
	}
	child := n.newChild(ctx, fi)
	fuseAttrFromFileInfo(fi, &out.Attr)
	return child, newFuseFileHandle(f), 0, 0
}

// Mkdir creates the one directory name with polyfills.Mkdir, which uses the
// driver's Mkdir, or its MkdirAll once the parent is known to exist. Mkdir
// answers a directory that exists as a no-op where mkdir(2) answers EEXIST, so
// the name is looked up first.
func (n *fuseNode) Mkdir(ctx context.Context, name string, mode uint32, out *fuse.EntryOut) (*fusefs.Inode, syscall.Errno) {
	if !n.writable() {
		return nil, syscall.EROFS
	}
	childPath := n.childPath(name)
	if _, err := n.fsys.Lstat(childPath); err == nil {
		return nil, syscall.EEXIST
	}
	if err := polyfills.Mkdir(n.fsys, childPath, fileModeFromPOSIX(mode)); err != nil {
		return nil, fuseErrno(err)
	}
	return n.lookupChild(ctx, name, out)
}

// Symlink creates name as a symbolic link to target with polyfills.Symlink.
// The target is stored as the kernel passes it, unresolved, which is how
// symlink(2) keeps it. A driver without [types.SymlinkFS] is ENOTSUP.
func (n *fuseNode) Symlink(ctx context.Context, target string, name string, out *fuse.EntryOut) (*fusefs.Inode, syscall.Errno) {
	if !n.writable() {
		return nil, syscall.EROFS
	}
	childPath := n.childPath(name)
	if err := polyfills.Symlink(n.fsys, target, childPath); err != nil {
		return nil, fuseErrno(err)
	}
	return n.lookupChild(ctx, name, out)
}

// Link creates name as a hard link to target with polyfills.Link. The new name
// is answered with target's own inode, since the two names are one file now. A
// driver without [types.LinkFS] is ENOTSUP.
func (n *fuseNode) Link(_ context.Context, target fusefs.InodeEmbedder, name string, out *fuse.EntryOut) (*fusefs.Inode, syscall.Errno) {
	if !n.writable() {
		return nil, syscall.EROFS
	}
	src, ok := target.(*fuseNode)
	if !ok {
		return nil, syscall.EXDEV
	}
	childPath := n.childPath(name)
	if err := polyfills.Link(n.fsys, src.fsPath(), childPath); err != nil {
		return nil, fuseErrno(err)
	}
	fi, err := n.fsys.Lstat(childPath)
	if err != nil {
		return nil, fuseErrno(err)
	}
	fuseAttrFromFileInfo(fi, &out.Attr)
	return src.EmbeddedInode(), 0
}

// Setattr carries out chmod, chown, truncate and utimes, in that order (a
// truncate moves the modification time, so a time given in the same call comes
// after it, while a time of now is the truncate's own; see timesNow), and
// answers with the attributes that result. Each change goes
// through the polyfill for its interface, and the first that fails stops the
// rest. A symbolic link is changed itself: its owner through LchownFS, and its
// times not at all (ENOTSUP), since ChtimesFS follows links.
func (n *fuseNode) Setattr(ctx context.Context, f fusefs.FileHandle, in *fuse.SetAttrIn, out *fuse.AttrOut) syscall.Errno {
	if !n.writable() {
		return syscall.EROFS
	}
	name := n.fsPath()
	symlink := n.StableAttr().Mode&syscall.S_IFMT == syscall.S_IFLNK
	if mode, ok := in.GetMode(); ok {
		if err := polyfills.Chmod(n.fsys, name, fileModeFromPOSIX(mode)); err != nil {
			return fuseErrno(err)
		}
	}
	uid, uidOK := in.GetUID()
	gid, gidOK := in.GetGID()
	if uidOK || gidOK {
		// -1 leaves that half of the ownership alone.
		owner, group := -1, -1
		if uidOK {
			owner = int(uid)
		}
		if gidOK {
			group = int(gid)
		}
		chown := polyfills.Chown
		if symlink {
			chown = polyfills.Lchown
		}
		if err := chown(n.fsys, name, owner, group); err != nil {
			return fuseErrno(err)
		}
	}
	size, sizeOK := in.GetSize()
	if sizeOK {
		if errno := n.truncate(f, name, clampToInt64(size)); errno != 0 {
			return errno
		}
	}
	mtime, mtimeOK := in.GetMTime()
	atime, atimeOK := in.GetATime()
	if (mtimeOK || atimeOK) && (!sizeOK || !timesNow(in)) {
		if symlink {
			return syscall.ENOTSUP
		}
		// A time that is not given is the zero time, which Chtimes leaves alone.
		if err := polyfills.Chtimes(n.fsys, name, atime, mtime); err != nil {
			return fuseErrno(err)
		}
	}
	return n.Getattr(ctx, f, out)
}

// timesNow reports whether every time in is set to the current time rather
// than to a time of the caller's. truncate(2) and ftruncate(2) arrive as a size
// together with a modification time of now, which the truncate has already
// given the file, so that time is not set again: a driver without ChtimesFS
// would otherwise fail a truncate that has been carried out.
func timesNow(in *fuse.SetAttrIn) bool {
	if in.Valid&fuse.FATTR_MTIME != 0 && in.Valid&fuse.FATTR_MTIME_NOW == 0 {
		return false
	}
	if in.Valid&fuse.FATTR_ATIME != 0 && in.Valid&fuse.FATTR_ATIME_NOW == 0 {
		return false
	}
	return true
}

// truncater is the Truncate of an [os.File], which a driver's handle may have.
type truncater interface {
	Truncate(size int64) error
}

// truncate sets the size of the node's file to size.
//
// ftruncate(2) brings the handle it was called on, and that handle is truncated
// itself: emptying the name instead would let a driver that keeps the content
// in the handle, as memFS does, write the old content back. truncate(2) brings
// none, so a truncate to zero is an O_TRUNC open, which a driver that writes
// whole files can do too, and any other size needs a handle that can be
// truncated. A size the file already has needs nothing.
func (n *fuseNode) truncate(f fusefs.FileHandle, name string, size int64) syscall.Errno {
	if fh, ok := f.(*fuseFileHandle); ok {
		err := fh.file.Truncate(size)
		if errors.Is(err, errors.ErrUnsupported) {
			if info, statErr := fh.file.Stat(); statErr == nil && info.Size() == size {
				return 0
			}
			return syscall.ENOTSUP
		}
		return fuseErrno(err)
	}
	info, err := n.fsys.Lstat(name)
	if err != nil {
		return fuseErrno(err)
	}
	if info.IsDir() {
		return syscall.EISDIR
	}
	if info.Size() == size {
		return 0
	}
	flag := os.O_WRONLY
	if size == 0 {
		flag |= os.O_TRUNC
	}
	file, err := polyfills.OpenFile(n.fsys, name, flag, 0)
	if err != nil {
		return fuseErrno(err)
	}
	if size != 0 {
		if t, ok := file.(truncater); ok {
			err = t.Truncate(size)
		} else {
			err = syscall.ENOTSUP
		}
	}
	return fuseErrno(ufserrors.Join(err, file.Close()))
}

// Fsync commits what was written through the handle with the Sync of the
// driver's handle. A handle without one has nothing it can commit before
// Close, so the call succeeds, as it does for a directory: ENOTSUP would fail
// fsync(2) in every program that calls it, and ENOSYS would make the kernel
// stop asking for the whole volume, including the handles that can sync.
func (n *fuseNode) Fsync(_ context.Context, f fusefs.FileHandle, _ uint32) syscall.Errno {
	fh, ok := f.(*fuseFileHandle)
	if !ok {
		return 0
	}
	err := fh.file.Sync()
	if errors.Is(err, errors.ErrUnsupported) {
		return 0
	}
	return fuseErrno(err)
}

func (n *fuseNode) Unlink(_ context.Context, name string) syscall.Errno {
	wfs, ok := n.fsys.(types.WriteFS)
	if !ok {
		return syscall.EROFS
	}
	return fuseErrno(wfs.Remove(n.childPath(name)))
}

func (n *fuseNode) Rmdir(_ context.Context, name string) syscall.Errno {
	wfs, ok := n.fsys.(types.WriteFS)
	if !ok {
		return syscall.EROFS
	}
	return fuseErrno(wfs.Remove(n.childPath(name)))
}

// Rename moves name to newName in newParent. Without RENAME_NOREPLACE an
// existing newName is replaced, as rename(2) does (see renameReplacing).
// RENAME_EXCHANGE and RENAME_WHITEOUT are not supported.
func (n *fuseNode) Rename(ctx context.Context, name string, newParent fusefs.InodeEmbedder, newName string, flags uint32) syscall.Errno {
	wfs, ok := n.fsys.(types.WriteFS)
	if !ok {
		return syscall.EROFS
	}
	parent, ok := newParent.(*fuseNode)
	if !ok {
		return syscall.EXDEV
	}
	oldPath, newPath := n.childPath(name), parent.childPath(newName)
	switch flags {
	case 0:
		return fuseErrno(renameReplacing(ctx, wfs, oldPath, newPath))
	case renameNoReplace:
		return fuseErrno(ops.Rename(wfs, oldPath, newPath))
	default:
		return syscall.EINVAL
	}
}

// renameReplacing renames oldPath to newPath as rename(2) does: an existing
// newPath is replaced when it is a file and oldPath is too, or when it is an
// empty directory and oldPath is a directory. Renaming a path to itself does
// nothing.
//
// [ops.Rename] never replaces, so an existing file is first renamed aside and
// removed once the rename succeeds, or renamed back if it fails, and an empty
// directory is removed and made again if the rename fails. Unlike rename(2)
// this is not atomic: newPath is missing for a moment.
func renameReplacing(ctx context.Context, fsys types.WriteFS, oldPath, newPath string) error {
	err := ops.Rename(fsys, oldPath, newPath)
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	newInfo, statErr := fsys.Lstat(newPath)
	if statErr != nil {
		// Not an existing newPath, such as a parent of newPath that is a file.
		return err
	}
	oldInfo, statErr := fsys.Lstat(oldPath)
	if statErr != nil {
		return statErr
	}
	switch {
	case oldPath == newPath:
		return nil
	case oldInfo.IsDir() && !newInfo.IsDir():
		return syscall.ENOTDIR
	case !oldInfo.IsDir() && newInfo.IsDir():
		return syscall.EISDIR
	case newInfo.IsDir():
		entries, err := fsys.ReadDir(newPath)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return syscall.ENOTEMPTY
		}
		if err := fsys.Remove(newPath); err != nil {
			return err
		}
		if err := ops.Rename(fsys, oldPath, newPath); err != nil {
			return ufserrors.Join(err, fsys.MkdirAll(newPath, newInfo.Mode().Perm()))
		}
		return nil
	}

	aside := path.Join(path.Dir(newPath), fmt.Sprintf(".%s.ufs-rename-%016x", path.Base(newPath), rand.Uint64())) //nolint:gosec // a unique name, not a secret
	if err := ops.Rename(fsys, newPath, aside); err != nil {
		return err
	}
	if err := ops.Rename(fsys, oldPath, newPath); err != nil {
		return ufserrors.Join(err, ops.Rename(fsys, aside, newPath))
	}
	if err := fsys.Remove(aside); err != nil {
		// The rename itself succeeded, so it is not reported as failed.
		slog.WarnContext(ctx, "cannot remove the file replaced by a rename", "path", aside, "error", err)
	}
	return nil
}

// fuseFileHandle wraps a ufs file for go-fuse. go-fuse hands the reads and
// writes of one handle to several goroutines at once, and an [fs.File] belongs
// to one goroutine at a time, so the file is shared through a [syncfs.File]: a
// read or write at an offset is one call there however the driver's handle
// carries it out, never a seek and a transfer that another request can split.
// A truncate or sync through the node goes through the same [syncfs.File].
type fuseFileHandle struct {
	file *syncfs.File
}

func newFuseFileHandle(f fs.File) *fuseFileHandle {
	return &fuseFileHandle{file: syncfs.NewFile(f)}
}

func (fh *fuseFileHandle) Read(_ context.Context, dest []byte, off int64) (fuse.ReadResult, syscall.Errno) {
	n, err := fh.file.ReadAt(dest, off)
	if err != nil && !errors.Is(err, io.EOF) {
		if errors.Is(err, errors.ErrUnsupported) {
			// A handle that can neither seek nor read at an offset was asked for
			// a place other than where it stands.
			return nil, syscall.ENOTSUP
		}
		return nil, fuseErrno(err)
	}
	return fuse.ReadResultData(dest[:n]), 0
}

// Write writes data at off. A handle that takes its bytes only in order, which
// is what a whole-file upload (github.com/cloudfra/ufs/drivers/grpcfs) hands
// back, accepts the write that continues where it stands and refuses one out of
// order rather than quietly landing it somewhere else in the file.
func (fh *fuseFileHandle) Write(_ context.Context, data []byte, off int64) (uint32, syscall.Errno) {
	n, err := fh.file.WriteAt(data, off)
	if errors.Is(err, errors.ErrUnsupported) {
		return clampToUint32(n), syscall.EINVAL
	}
	return clampToUint32(n), fuseErrno(err)
}

func (fh *fuseFileHandle) Release(_ context.Context) syscall.Errno {
	return fuseErrno(fh.file.Close())
}

func fuseErrno(err error) syscall.Errno {
	if err == nil {
		return 0
	}
	if errors.Is(err, fs.ErrNotExist) {
		return syscall.ENOENT
	}
	if errors.Is(err, fs.ErrPermission) {
		return syscall.EACCES
	}
	if errors.Is(err, fs.ErrExist) {
		return syscall.EEXIST
	}
	if errors.Is(err, fs.ErrInvalid) {
		return syscall.EINVAL
	}
	if errors.Is(err, fs.ErrClosed) {
		return syscall.EBADF
	}
	if errors.Is(err, ufserrors.ErrDirNotEmpty) {
		return syscall.ENOTEMPTY
	}
	if errors.Is(err, errors.ErrUnsupported) {
		// The driver has no means to perform the operation, which is what the
		// unimplemented error of a polyfill says. ENOSYS lands here too and is
		// answered as ENOTSUP, because the kernel takes ENOSYS to mean that
		// the whole volume lacks the operation and stops asking.
		return syscall.ENOTSUP
	}
	if errno, ok := errors.AsType[syscall.Errno](err); ok {
		return errno
	}
	return syscall.EIO
}

func fuseAttrFromFileInfo(fi fs.FileInfo, attr *fuse.Attr) {
	attr.Size = clampToUint64(fi.Size())
	attr.Mode = fuseMode(fi.Mode())
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		attr.Owner = fuse.Owner{Uid: st.Uid, Gid: st.Gid}
	} else {
		attr.Owner = processOwner
	}
	mt := fi.ModTime()
	attr.SetTimes(&mt, &mt, &mt)
	if fi.IsDir() {
		attr.Nlink = 2
	} else {
		attr.Nlink = 1
		attr.Blocks = (attr.Size + 511) / 512
	}
}

// fuseMode converts Go's fs.FileMode to POSIX mode bits expected by go-fuse.
func fuseMode(m fs.FileMode) uint32 {
	mode := uint32(m.Perm())
	switch {
	case m.IsDir():
		mode |= syscall.S_IFDIR
	case m&fs.ModeSymlink != 0:
		mode |= syscall.S_IFLNK
	case m&fs.ModeNamedPipe != 0:
		mode |= syscall.S_IFIFO
	case m&fs.ModeSocket != 0:
		mode |= syscall.S_IFSOCK
	case m&fs.ModeCharDevice != 0:
		// Before ModeDevice, which a character device carries as well.
		mode |= syscall.S_IFCHR
	case m&fs.ModeDevice != 0:
		mode |= syscall.S_IFBLK
	default:
		mode |= syscall.S_IFREG
	}
	if m&fs.ModeSetuid != 0 {
		mode |= syscall.S_ISUID
	}
	if m&fs.ModeSetgid != 0 {
		mode |= syscall.S_ISGID
	}
	if m&fs.ModeSticky != 0 {
		mode |= syscall.S_ISVTX
	}
	return mode
}

// fileModeFromPOSIX converts the permission, setuid, setgid and sticky bits of
// a POSIX mode to an [fs.FileMode]. The file type bits are dropped: the call
// the mode comes with says what is created.
func fileModeFromPOSIX(mode uint32) fs.FileMode {
	m := fs.FileMode(mode & 0o777)
	if mode&syscall.S_ISUID != 0 {
		m |= fs.ModeSetuid
	}
	if mode&syscall.S_ISGID != 0 {
		m |= fs.ModeSetgid
	}
	if mode&syscall.S_ISVTX != 0 {
		m |= fs.ModeSticky
	}
	return m
}
