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

import "io/fs"

// CreateStagedFS is an optional interface that a file system may implement to
// replace a file in one step, so that nobody ever finds a partly written file at
// its name. It is not embedded in [WriteFS]: a caller asks for it with a type
// assertion.
type CreateStagedFS interface {
	SimpleFS

	// CreateStaged returns a file to write the new content of name into. Until
	// it is closed, name keeps what it had, or stays missing. perm gives the
	// permission bits of a file that is created; a file that already exists
	// keeps the permissions it has. A symbolic link at name is replaced rather
	// than followed. Parent directories are not created.
	//
	// It returns an error wrapping [errors.ErrUnsupported] when name cannot be
	// replaced in one step, for example because it is a device.
	CreateStaged(name string, perm fs.FileMode) (StagedFile, error)
}

// StagedFile is a file being written that takes its name only when it is
// closed. A caller that fails to write all of it calls Abort instead of Close:
//
//	f, err := fsys.CreateStaged("app.zip", 0o644)
//	if err != nil {
//		return err
//	}
//	defer f.Abort()
//	if _, err := io.Copy(f, src); err != nil {
//		return err
//	}
//	return f.Close()
type StagedFile interface {
	File

	// Sync asks for the content to be on stable storage, and makes Close put
	// the new name there too, so that the file survives a crash of the machine
	// once Close has returned nil. Call it after the last write.
	// A back end without stable storage, or with no way to ask for it, reports
	// an error wrapping [errors.ErrUnsupported].
	Sync() error

	// Abort drops what was written and leaves name as it was. It does nothing
	// once the file is closed, so it can be deferred.
	Abort() error
}
