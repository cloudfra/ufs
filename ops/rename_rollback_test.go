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

package ops_test

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

// hookedOpenFS calls onOpen before it opens a file, which is when another
// writer gets in between the check of a destination and the copy into it.
type hookedOpenFS struct {
	types.WriteFS
	onOpen func(name string) error
}

func (fsys hookedOpenFS) Open(name string) (fs.File, error) {
	if err := fsys.onOpen(name); err != nil {
		return nil, err
	}
	return fsys.WriteFS.Open(name)
}

var errSourceGone = errors.New("the source is gone")

// TestRenameByCopyKeepsOtherWritersFiles lets another writer use the
// destination while the copy into it is under way.
func TestRenameByCopyKeepsOtherWritersFiles(t *testing.T) {
	for _, dstFS := range []struct {
		name string
		new  func(testing.TB) types.WriteFS
	}{{"local", newTestLocalFS}, {"memory", newTestMemFS}} {
		newPair := func(t *testing.T) (src, dst types.WriteFS) {
			src, dst = newTestMemFS(t), dstFS.new(t)
			t.Cleanup(ufsTesting.ValidateClose(t, src))
			t.Cleanup(ufsTesting.ValidateClose(t, dst))
			ufsTesting.Must(t, src.MkdirAll("dir", fs.ModePerm))
			writeTestFile(t, src, "a.txt", []byte("mine"))
			writeTestFile(t, src, "dir/1.txt", []byte("one"))
			writeTestFile(t, src, "dir/2.txt", []byte("two"))
			return src, dst
		}

		for name, openErr := range map[string]error{"copy works": nil, "copy fails": errSourceGone} {
			t.Run(dstFS.name+" file, "+name, func(t *testing.T) {
				src, dst := newPair(t)
				hooked := hookedOpenFS{src, func(string) error {
					writeTestFile(t, dst, "b.txt", []byte("theirs"))
					return openErr
				}}
				want := openErr
				if want == nil {
					want = fs.ErrExist
				}
				if err := ops.RenameByCopy(hooked, "a.txt", dst, "b.txt"); !errors.Is(err, want) {
					t.Errorf("RenameByCopy() = %v, want %v", err, want)
				}
				assertFileContent(t, dst, "b.txt", "theirs")
				assertFileContent(t, src, "a.txt", "mine")
			})
		}

		t.Run(dstFS.name+" directory", func(t *testing.T) {
			src, dst := newPair(t)
			hooked := hookedOpenFS{src, func(name string) error {
				if name != "dir/2.txt" {
					return nil
				}
				writeTestFile(t, dst, "new/theirs.txt", []byte("theirs"))
				return errSourceGone
			}}
			if err := ops.RenameByCopy(hooked, "dir", dst, "new"); !errors.Is(err, errSourceGone) {
				t.Errorf("RenameByCopy() = %v, want %v", err, errSourceGone)
			}
			assertFileContent(t, dst, "new/theirs.txt", "theirs")
			assertNotExist(t, dst, "new/1.txt")
			assertFileContent(t, src, "dir/1.txt", "one")
		})

		t.Run(dstFS.name+" directory, nobody else", func(t *testing.T) {
			src, dst := newPair(t)
			hooked := hookedOpenFS{src, func(name string) error {
				if name == "dir/2.txt" {
					return errSourceGone
				}
				return nil
			}}
			if err := ops.RenameByCopy(hooked, "dir", dst, "new"); !errors.Is(err, errSourceGone) {
				t.Errorf("RenameByCopy() = %v, want %v", err, errSourceGone)
			}
			assertNotExist(t, dst, "new")
		})
	}
}
