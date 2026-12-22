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

package verifyfs_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"strings"
	"testing"

	"github.com/cloudfra/ufs"
	"github.com/cloudfra/ufs/drivers/core"
	ufsdriversTesting "github.com/cloudfra/ufs/drivers/testing"
	"github.com/cloudfra/ufs/drivers/types"
	"github.com/cloudfra/ufs/drivers/wrappers/verifyfs"
	"github.com/cloudfra/ufs/drivers/wrappers/wholefs"
	"github.com/cloudfra/ufs/ops"
	ufsTesting "github.com/cloudfra/ufs/testing"
)

const content = "release content"

func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func TestVerifyFSDriver(t *testing.T) {
	ufsdriversTesting.FS(t, ufsdriversTesting.Args{ReadOnly: true}, func(t *testing.T) types.SimpleFS {
		inner := core.MakeMemFS("memory://test")
		if err := inner.MkdirAll("dir/sub", 0o755); err != nil {
			t.Fatal(err)
		}
		ufsdriversTesting.WriteFile(t, inner, "f.txt", content)
		ufsdriversTesting.WriteFile(t, inner, "dir/sub/g.txt", "g")
		fsys, err := verifyfs.New(inner, verifyfs.Options{MaxSize: 1 << 20})
		if err != nil {
			t.Fatal(err)
		}
		return fsys
	})
}

func TestNewRefuses(t *testing.T) {
	for name, opts := range map[string]verifyfs.Options{
		"no digest":      {Checksums: map[string]string{"f": ""}},
		"weak algorithm": {Checksums: map[string]string{"f": "md5:d41d8cd98f00b204e9800998ecf8427e"}},
		"invalid path":   {Checksums: map[string]string{"/f": digest(content)}},
		"negative limit": {MaxSize: -1},
	} {
		if _, err := verifyfs.New(core.MakeMemFS("memory://test"), opts); err == nil {
			t.Errorf("New() with %s = nil, want an error", name)
		}
	}
}

// TestCopy checks what the wrapper is for: with wholefs on the other end, a copy
// is there if it is verified and otherwise changes nothing.
func TestCopy(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts verifyfs.Options
		want string
	}{
		{name: "just fits", opts: verifyfs.Options{MaxSize: int64(len(content)), Checksums: map[string]string{"f": "sha256:" + digest(content)}}},
		{name: "upper case", opts: verifyfs.Options{MaxSize: math.MaxInt64, Checksums: map[string]string{"f": strings.ToUpper(digest(content))}}},
		{name: "altered", opts: verifyfs.Options{Checksums: map[string]string{"f": digest("other")}}, want: "checksum mismatch"},
		{name: "too large", opts: verifyfs.Options{MaxSize: int64(len(content)) - 1}, want: "larger than 14 bytes"},
		{name: "not listed", opts: verifyfs.Options{Checksums: map[string]string{"g": digest(content)}}, want: "no checksum"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inner := core.MakeMemFS("memory://src")
			t.Cleanup(ufsTesting.ValidateClose(t, inner))
			ufsdriversTesting.WriteFile(t, inner, "f", content)
			src, err := verifyfs.New(inner, tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			local, err := ufs.New(t.Context(), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(ufsTesting.ValidateClose(t, local))
			ufsdriversTesting.WriteFile(t, local, "old", "old")
			dst := wholefs.New(local, wholefs.Options{Sync: true})

			for _, name := range []string{"old", "new"} {
				err := ops.Copy(src, "f", dst, name)
				got, readErr := local.ReadFile(name)
				if tc.want == "" {
					if err != nil || string(got) != content {
						t.Errorf("Copy() to %s = %v and left %q, want the content", name, err, got)
					}
					continue
				}
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Errorf("Copy() to %s = %v, want an error about %q", name, err, tc.want)
				}
				if name == "new" && !errors.Is(readErr, fs.ErrNotExist) || name == "old" && string(got) != "old" {
					t.Errorf("Copy() left %q, %v at %s, want no change", got, readErr, name)
				}
			}
			if data, err := src.ReadFile("f"); (err == nil) != (tc.want == "") || err != nil && data != nil {
				t.Errorf("ReadFile() = %q, %v, want content only if it is verified", data, err)
			}
		})
	}
}
