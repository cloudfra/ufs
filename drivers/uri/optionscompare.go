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

package uri

import (
	"encoding/json"
	"fmt"
	"reflect"
)

// sameOptions reports the first decorator of want whose configuration would not
// survive being written to a URI and read back as got, so that a caller is told
// which decorator to fix rather than handed a URI that advertises a different
// configuration.
func sameOptions(want, got []Option) error {
	if len(got) != len(want) {
		return fmt.Errorf("%d decorators were written as %d, which cannot be recorded in a URI", len(want), len(got))
	}
	for at, opt := range want {
		if got[at].Name != opt.Name {
			return fmt.Errorf("the decorator %q would read back as %q, which cannot be recorded in a URI", opt.Name, got[at].Name)
		}
		if !sameConfig(opt.Config, got[at].Config) {
			return fmt.Errorf("the configuration of %q is written as %#v, which reads back as %#v and cannot be recorded in a URI", opt.Name, opt.Config, got[at].Config)
		}
	}
	return nil
}

// sameConfig reports whether want, a decorator configuration as optionValue
// took it apart, and got, what the text written for it reads back as, hold the
// same configuration.
//
// encoding/json is what compares them, and it can because both sides are plain
// values by then: optionValue has reduced a configuration to maps, slices,
// strings, numbers and nil, and a URI read back yields the same shape with
// every number a float and every field name a key. JSON keeps a string exactly
// as it is given, so two sides that agree say the same thing, and a
// configuration that lost part of a string does not agree.
//
// A configuration that is not a plain value, or text that cannot be read,
// agrees with nothing, and the caller is refused.
func sameConfig(want, got any) bool {
	return sameJSON(want, got)
}

// sameJSON compares two values as the plain value each one's JSON text reads
// back as.
func sameJSON(a, b any) bool {
	aText, err := json.Marshal(a)
	if err != nil {
		return false
	}
	bText, err := json.Marshal(b)
	if err != nil {
		return false
	}
	var aValue any
	if err := json.Unmarshal(aText, &aValue); err != nil {
		return false
	}
	var bValue any
	if err := json.Unmarshal(bText, &bValue); err != nil {
		return false
	}
	return reflect.DeepEqual(aValue, bValue)
}
