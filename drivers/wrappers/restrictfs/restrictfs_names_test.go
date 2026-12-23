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

package restrictfs

import (
	"math/rand/v2"
	"path"
	"testing"

	"github.com/cloudfra/ufs/internal/patternutil"
)

// TestNameIndexAgrees compares the index with the matcher it is a shortcut for,
// over names put together from what the patterns are made of.
func TestNameIndexAgrees(t *testing.T) {
	patterns := append([]string{"a/b", "a/*.txt", "*.tar.gz", "*", "[x]y", `\*z`, "*.", "*.?", "x.y"}, DefaultPatterns...)
	parts := []string{"a", "b", ".", "..", "txt", ".tar", ".gz", "key", ".key", ".env", ".env.", "x", "y", "*z", "id_sk_", "id_rsa", ".ssh", "-", "/", "/", ".txt"}
	random := rand.New(rand.NewPCG(1, 2)) // #nosec G404 -- the same names on each run
	matched := 0
	for range 20000 {
		name := ""
		for range 1 + random.IntN(5) {
			name += parts[random.IntN(len(parts))]
		}
		name = path.Clean("/" + name)[1:]
		// Alone, and beside the others: a pattern hides behind one that matches.
		for _, some := range [][]string{{patterns[random.IntN(len(patterns))]}, DefaultPatterns} {
			want := patternutil.Match(some, name)
			if got := newNameIndex(some).match(name); got != want {
				t.Fatalf("match(%q) with %q = %v, want %v", name, some, got, want)
			}
			if want {
				matched++
			}
		}
	}
	if matched < 1000 {
		t.Errorf("only %d names matched, too few to compare", matched)
	}
}
