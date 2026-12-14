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

// BatchCreateFS is an optional interface for a file system that can write
// several whole files as one atomic operation, such as a database that writes
// them in one transaction. It is not embedded in [WriteFS]; call
// [BatchCreate] to write a batch to any [WriteFS].
type BatchCreateFS interface {
	SimpleFS

	// BatchCreate writes every file in files, in order. Missing parent
	// directories are created, an existing file is replaced, names must be
	// unique within one batch, and an empty batch does nothing.
	// [BatchFile.Perm] is applied where the file system can take a mode, and
	// otherwise the file keeps whatever mode the file system chose.
	//
	// It returns an [*fs.PathError] for the first file that fails: one
	// wrapping [fs.ErrInvalid] if its name is invalid, is the root or repeats
	// a name earlier in files, one wrapping [fs.ErrClosed] if the file system
	// is closed, and an error if its name or one of its parent paths is an
	// existing directory or file of the wrong kind.
	//
	// BatchCreate must be atomic: if it returns an error none of the files
	// was written, and a reader sees either none or all of them. A file system
	// that cannot guarantee this must not implement BatchCreateFS, so that
	// [BatchCreate] falls back to Create. A file system that routes names to
	// others, such as a nest with mounts, is one of them: one batch can name
	// files below several file systems, each committing for itself, so the
	// fallback is what writes each name where it lives. It must be safe to call
	// from several goroutines, and an implementation may commit concurrent
	// batches together.
	//
	// A [Watcher] is notified as Create, MkdirAll and Close would notify it:
	// [NotifyCreate] for each new directory and file and [NotifyWrite] for each
	// replaced file, once the batch is committed.
	BatchCreate(files []BatchFile) error
}
