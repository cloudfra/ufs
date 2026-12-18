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
	"math"
	"strings"
	"testing"
)

// TestSameOptions goes over the answer sameOptions gives the caller of
// encodeOptions: the written options have to read back as the configuration
// that was handed over, and the first decorator that would not is named in the
// error so that the caller knows which one to fix.
func TestSameOptions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		want    []Option
		got     []Option
		wantErr string
	}{
		{
			name: "the same list of decorators",
			want: []Option{{Name: "readOnly", Config: true}, {Name: "fault", Config: map[string]any{"latency": "1ms"}}},
			got:  []Option{{Name: "readOnly", Config: true}, {Name: "fault", Config: map[string]any{"latency": "1ms"}}},
		},
		{
			name:    "one decorator too many",
			want:    []Option{{Name: "readOnly", Config: true}},
			got:     []Option{{Name: "readOnly", Config: true}, {Name: "fault", Config: true}},
			wantErr: "1 decorators were written as 2",
		},
		{
			name:    "a decorator named differently",
			want:    []Option{{Name: "readOnly", Config: true}},
			got:     []Option{{Name: "readonly", Config: true}},
			wantErr: `the decorator "readOnly" would read back as "readonly"`,
		},
		{
			name:    "a string that lost its line break",
			want:    []Option{{Name: "deco", Config: " #\n"}},
			got:     []Option{{Name: "deco", Config: ""}},
			wantErr: `the configuration of "deco" is written as " #\n", which reads back as ""`,
		},
		{
			name:    "a string that came back as a list",
			want:    []Option{{Name: "deco", Config: ""}},
			got:     []Option{{Name: "deco", Config: []any{}}},
			wantErr: `the configuration of "deco"`,
		},
		{
			name:    "nothing that came back as an empty map",
			want:    []Option{{Name: "deco", Config: nil}},
			got:     []Option{{Name: "deco", Config: map[string]any{}}},
			wantErr: `the configuration of "deco"`,
		},
		{
			name: "a number written by reflect and read as a float",
			want: []Option{{Name: "deco", Config: map[string]any{"count": int64(3), "rate": 0.25}}},
			got:  []Option{{Name: "deco", Config: map[string]any{"count": 3.0, "rate": 0.25}}},
		},
		{
			name: "a list read back with the same settings in a different order",
			want: []Option{{Name: "deco", Config: map[string]any{"a": 1, "b": 2}}},
			got:  []Option{{Name: "deco", Config: map[string]any{"b": 2.0, "a": 1.0}}},
		},
		{
			name:    "a number that has no JSON text",
			want:    []Option{{Name: "deco", Config: map[string]any{"f": math.Inf(1)}}},
			got:     []Option{{Name: "deco", Config: map[string]any{"f": math.Inf(1)}}},
			wantErr: `the configuration of "deco"`,
		},
		{
			name:    "a configuration that lost one entry of a list",
			want:    []Option{{Name: "deco", Config: []any{"a", "b"}}},
			got:     []Option{{Name: "deco", Config: []any{"a"}}},
			wantErr: `the configuration of "deco"`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := sameOptions(tc.want, tc.got)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("sameOptions(%v, %v) = %v, want nil", tc.want, tc.got, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("sameOptions(%v, %v) = nil, want an error mentioning %q", tc.want, tc.got, tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("sameOptions(%v, %v) = %v, want it to mention %q", tc.want, tc.got, err, tc.wantErr)
			}
		})
	}
}
