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
	"net/url"
	"testing"
	"time"
)

// benchOptionConfigs are the configuration shapes a decorator hands
// AppendOption: the bare value a switch-like decorator takes, the mapping a
// decorator with several settings takes, the list one that takes a set of
// names takes, and the Go struct its options type is.
var benchOptionConfigs = []struct {
	name   string
	config any
}{
	{"string", "true"},
	{"map", map[string]any{"errorRate": 0.25, "latency": "100ms"}},
	{"list", []string{"read", "write", "remove"}},
	{"struct", decoratorOptions{Label: "uploads", Timeout: 1500 * time.Millisecond, Fail: true}},
}

// BenchmarkAppendOption records one decorator over each configuration shape,
// which is what a decorator's URI method pays for every URI it reports.
func BenchmarkAppendOption(b *testing.B) {
	u := &url.URL{Scheme: "memory"}
	for _, config := range benchOptionConfigs {
		b.Run(config.name, func(b *testing.B) {
			for b.Loop() {
				if _, err := AppendOption(u, "deco", config.config); err != nil {
					b.Fatalf("AppendOption(%s) = %v, want nil", config.name, err)
				}
			}
		})
	}
}

// BenchmarkAppendOptionLayers records the fourth layer of a stack of four
// decorators, the depth a wrapped file system usually reports, over the
// mapping shape, to show the cost of re-reading and re-checking the
// decorators already in the URI.
func BenchmarkAppendOptionLayers(b *testing.B) {
	base, err := AppendOption(&url.URL{Scheme: "memory"}, "readOnly", true)
	if err != nil {
		b.Fatalf("AppendOption(readOnly) = %v, want nil", err)
	}
	for _, layer := range []struct {
		name   string
		config any
	}{{"sync", true}, {"telemetry", map[string]any{"metrics": true}}} {
		base, err = AppendOption(base, layer.name, layer.config)
		if err != nil {
			b.Fatalf("AppendOption(%s) = %v, want nil", layer.name, err)
		}
	}
	for b.Loop() {
		if _, err := AppendOption(base, "fault", map[string]any{"errorRate": 0.25, "latency": "100ms"}); err != nil {
			b.Fatalf("AppendOption(fault) = %v, want nil", err)
		}
	}
}
