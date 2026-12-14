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

package types

// BatchCreateFS is an optional interface for a file system that writes several
// whole files in one call, such as a database that carries them in one
// transaction. It is not embedded in [WriteFS]; call [BatchCreate] to write a
// batch to any [WriteFS]. Implementing it is an optimization, not a promise:
// [BatchCreate] also works without it by writing a file at a time, and neither
// path is required to be all or none, so a caller must never assume a failed
// batch wrote nothing. See [BatchCreate] for the guarantees that do hold.
type BatchCreateFS interface {
	SimpleFS

	// BatchCreate writes every file in files. Within the part a single file
	// system writes, the files go in the order they appear in files; a file
	// system that routes names to others, such as a nest with mounts, writes
	// each part separately, so the order across those parts is not the
	// caller's order. Missing parent directories are created, an existing
	// file is replaced, names must be unique within one batch, and an empty
	// batch does nothing. [BatchFile.Perm] is applied where the file system
	// can take a mode, and otherwise the file keeps whatever mode the file
	// system chose.
	//
	// It returns an [*fs.PathError] for the first file that fails: one
	// wrapping [fs.ErrInvalid] if its name is invalid, is the root or repeats
	// a name earlier in files, one wrapping [fs.ErrClosed] if the file system
	// is closed, and an error if its name or one of its parent paths is an
	// existing directory or file of the wrong kind. The names are checked
	// before anything is written, so a batch refused for its names leaves the
	// file system unchanged.
	//
	// BatchCreate is not required to be atomic: when it returns an error, any
	// part of the batch may already be written. Because the batch is not
	// transactional, the order the writes happen in is also the order a
	// failure stops at, so which files a failed batch left written is not
	// something a caller can predict from the list. A file system may commit
	// the batch all at once when its back end allows it, and may write it a
	// file at a time otherwise; a reader may see either, and may catch up
	// while a failure is still being reported. A file system that routes
	// names to others can write one batch to each file system that holds
	// part of it, and the files already written to one stay written when a
	// later file system refuses.
	//
	// It must be safe to call from several goroutines, and an implementation
	// may commit concurrent batches together.
	//
	// A [Watcher] is notified as Create, MkdirAll and Close would notify it:
	// [NotifyCreate] for each new directory and file and [NotifyWrite] for each
	// replaced file, once the batch is committed.
	BatchCreate(files []BatchFile) error
}
