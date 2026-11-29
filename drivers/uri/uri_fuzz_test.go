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
	"strings"
	"testing"
)

// FuzzParameterRoundTrip adds a parameter to a URI and removes it again: the
// value must come back as it went in, and removing it must give back the URI
// it was added to, byte for byte, which is the promise both functions make so
// that a URI signed over its query string survives.
func FuzzParameterRoundTrip(f *testing.F) {
	f.Add("memory://", "ufs.ro", "true")
	f.Add("file:///tmp/a?x=1&y=%20#frag", "ufs.checksum", "sha256:abc")
	f.Add("gs://bucket/p?sig=a%2Bb&z", "ufs.k", "a b&c=d")
	f.Add("http://h/p?a=1&a=2", "a", "3")
	f.Fuzz(func(t *testing.T, raw string, param string, value string) {
		u, err := url.Parse(raw)
		if err != nil || param == "" || strings.ContainsAny(param, "=&") {
			return
		}
		// A URI that already carries the parameter loses its old values, so
		// only one without it can be compared after the round trip.
		if _, had, err := RemoveParameter(u.String(), []string{param}); err != nil || had != nil {
			return
		}
		added, err := AddParameter(u, param, value)
		if err != nil {
			t.Fatalf("AddParameter(%q, %q, %q) = %v", u, param, value, err)
		}
		reduced, values, err := RemoveParameter(added.String(), []string{param})
		if err != nil {
			t.Fatalf("RemoveParameter(%q) = %v", added, err)
		}
		if got := values[param]; got != value {
			t.Errorf("value of %q after the round trip through %q = %q, want %q", param, added, got, value)
		}
		if !sameURI(reduced, u.String()) {
			t.Errorf("removing %q from %q gave %q, want the original %q", param, added, reduced, u.String())
		}
	})
}

// FuzzOptionsRoundTrip records a decorator with a string configuration in a
// URI and reads it back. Names are limited to the lower camelCase the base
// package requires of a registered decorator, which is every name a decorator
// records itself under.
func FuzzOptionsRoundTrip(f *testing.F) {
	f.Add("memory://", "readOnly", "true")
	f.Add("file:///x?y=1", "fault", "{errorRate: 0.25}")
	f.Add("memory://", "telemetry", "a: [b, {c: d}]")
	f.Fuzz(func(t *testing.T, raw string, name string, config string) {
		u, err := url.Parse(raw)
		if err != nil || !isDecoratorName(name) {
			return
		}
		if _, had, err := RemoveOptions(u.String()); err != nil || had != nil {
			return
		}
		added, err := AppendOption(u, name, config)
		if err != nil {
			return
		}
		reduced, opts, err := RemoveOptions(added.String())
		if err != nil {
			t.Fatalf("RemoveOptions(%q) = %v after AppendOption wrote it", added, err)
		}
		if len(opts) != 1 || opts[0].Name != name {
			t.Fatalf("RemoveOptions(%q) = %v, want one option named %q", added, opts, name)
		}
		if got, ok := opts[0].Config.(string); !ok || got != config {
			t.Errorf("config of %q after the round trip = %#v, want %q", name, opts[0].Config, config)
		}
		if !sameURI(reduced, u.String()) {
			t.Errorf("removing the options from %q gave %q, want %q", added, reduced, u.String())
		}
	})
}

// sameURI compares two URI strings, counting an empty query ("x?" and "x") as
// no query: removing the only parameter of a URI that had none before may drop
// the "?" it was added after, which loses nothing.
func sameURI(a string, b string) bool {
	trim := func(s string) string {
		head, frag, hasFrag := strings.Cut(s, "#")
		head = strings.TrimSuffix(head, "?")
		if hasFrag {
			return head + "#" + frag
		}
		return head
	}
	return trim(a) == trim(b)
}

// isDecoratorName reports whether name is lower camelCase ASCII letters and
// digits starting with a lowercase letter, as a registered decorator's is.
func isDecoratorName(name string) bool {
	if name == "" || name[0] < 'a' || name[0] > 'z' {
		return false
	}
	isAlnum := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
	}
	for _, r := range name {
		if !isAlnum(r) {
			return false
		}
	}
	return true
}

// TestOptionStringsWithLineBreaks pins the two cases the options fuzzer found:
// a string holding a line break round-trips escaped onto one line, and one
// that begins with a line break, which yaml.v3 cannot write back faithfully,
// is refused instead of being recorded as a different value.
func TestOptionStringsWithLineBreaks(t *testing.T) {
	t.Parallel()
	u := &url.URL{Scheme: "memory"}
	for _, config := range []string{"a\nb", "a\n", "tab\there", "a\r\nb"} {
		added, err := AppendOption(u, "deco", map[string]string{"text": config})
		if err != nil {
			t.Fatalf("AppendOption with %q = %v", config, err)
		}
		if strings.ContainsAny(added.String(), "\r\n") {
			t.Errorf("AppendOption with %q put a line break into the URI %q", config, added)
		}
		_, opts, err := RemoveOptions(added.String())
		if err != nil || len(opts) != 1 {
			t.Fatalf("RemoveOptions(%q) = %v, %v", added, opts, err)
		}
		if got := opts[0].Config.(map[string]any)["text"]; got != config {
			t.Errorf("config %q came back as %q", config, got)
		}
	}
	for _, config := range []any{"\n", "\na", struct{ Text string }{"\nx"}, []string{"ok", "\r"}} {
		if _, err := AppendOption(u, "deco", config); err == nil {
			t.Errorf("AppendOption with %#v = nil, want an error rather than a value that reads back different", config)
		}
	}
}
