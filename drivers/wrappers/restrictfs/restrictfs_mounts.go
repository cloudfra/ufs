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
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/cloudfra/ufs/internal/pathutil"
)

// mountPolicy is a policy that does not hold the name of a mount point against
// what is mounted there.
type mountPolicy struct {
	Policy
	// points are the mount points the policy would restrict, longest first.
	points []string
}

// exemptMounts returns policy without a claim on the names of points.
func exemptMounts(policy Policy, points []string) (Policy, error) {
	var marked []string
	for _, point := range points {
		if !fs.ValidPath(point) {
			return nil, fmt.Errorf("restrictfs: the mount point %q is not a valid path", point)
		}
		if policy.Restricted(point) {
			marked = append(marked, point)
		}
	}
	if len(marked) == 0 {
		return policy, nil
	}
	slices.SortFunc(marked, func(a, b string) int { return len(b) - len(a) })

	return &mountPolicy{Policy: policy, points: marked}, nil
}

// Restricted judges a name in a mount from the mount point on.
func (policy *mountPolicy) Restricted(name string) bool {
	for _, point := range policy.points {
		if name == point {
			return false
		}
		if below, ok := strings.CutPrefix(name, point+pathutil.UnixSeparator); ok {
			return policy.Policy.Restricted(below)
		}
	}

	return policy.Policy.Restricted(name)
}
