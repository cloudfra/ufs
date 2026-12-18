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
	"encoding"
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"gopkg.in/yaml.v3"
)

// inlineMapOptions is a decorator's options type that carries settings the
// package does not know, the way a decorator with an extension map does.
type inlineMapOptions struct {
	Label string            `yaml:"label"`
	Extra map[string]string `yaml:",inline"`
}

// innerOptions holds the settings one options struct takes over from another.
type innerOptions struct {
	Depth int `yaml:"depth"`
}

// innerNoteOptions holds one free-form setting, the kind a decorator takes a
// comment or a pattern in.
type innerNoteOptions struct {
	Note string `yaml:"note"`
	// Deep is left out of the mapping when it holds nothing.
	Deep int `yaml:"deep,omitempty"`
}

// inlinePtrOptions is a decorator's options type that takes the settings of
// another options type through a pointer, which is left out entirely while that
// pointer holds nothing, and an extension map beside them.
type inlinePtrOptions struct {
	Label string            `yaml:"label"`
	Inner *innerNoteOptions `yaml:",inline"`
	Extra map[string]string `yaml:",inline"`
}

// inlineStructOptions is a decorator's options type that takes the fields of
// another options struct as its own, and the settings it does not know beside
// them.
type inlineStructOptions struct {
	Label string            `yaml:"label"`
	Inner innerOptions      `yaml:",inline"`
	Only  map[string]string `yaml:",inline"`
}

// lowerOptions is a decorator's options type with no YAML tags at all, whose
// fields are named by the whole field name in lower case.
type lowerOptions struct {
	ErrorRate float64
}

// durationOptions is a decorator's options type holding a duration, which is
// written as the String of that duration.
type durationOptions struct {
	Timeout time.Duration `yaml:"timeout"`
	// Retry is left out of the mapping when it holds no duration.
	Retry time.Duration `yaml:"retry,omitempty"`
}

// bytesOptions is a decorator's options type holding raw bytes.
type bytesOptions struct {
	Blob []byte `yaml:"blob"`
}

// tagText is a configuration written as its text, the way a type with a
// MarshalText method is.
type tagText string

// MarshalText writes the value as its own text.
func (t tagText) MarshalText() ([]byte, error) { return []byte(t), nil }

// freeForm is a configuration that writes itself, so its shape is not the one
// its Go type has.
type freeForm struct{ Value string }

// MarshalYAML writes the value under one key of its own choosing.
func (f freeForm) MarshalYAML() (any, error) { return map[string]any{"any": f.Value}, nil }

// jsonOf is the text a value takes once it has been reduced to the plain maps,
// slices and scalars a URI's options hold, which is how two configurations of
// slightly different Go types are compared as the one configuration they stand
// for.
func jsonOf(t *testing.T, v any) string {
	t.Helper()
	text, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("%#v cannot be written as JSON: %v", v, err)
	}
	return string(text)
}

// yamlPlain is the plain value the text yaml.v3 writes for a configuration
// reads back as, which is the shape [ufs.DecodeOptions] hands a decorator.
func yamlPlain(t *testing.T, config any) (plain any) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("yaml.Marshal(%#v) panicked: %v", config, r)
		}
	}()
	text, err := yaml.Marshal(config)
	if err != nil {
		t.Fatalf("yaml.Marshal(%#v) = %v", config, err)
	}
	if err := yaml.Unmarshal(text, &plain); err != nil {
		t.Fatalf("yaml.Unmarshal(%q) = %v", text, err)
	}
	return plain
}

// optionPlain is the plain value optionValue takes a configuration apart into.
func optionPlain(t *testing.T, config any) any {
	t.Helper()
	plain, err := optionValue(reflect.ValueOf(config))
	if err != nil {
		t.Fatalf("optionValue(%#v) = %v, want no error", config, err)
	}
	return plain
}

// TestOptionValueWritesWhatYAMLWrites goes over the decorator options types a
// URI has to carry and checks that taking a configuration apart writes the same
// plain value the yaml.v3 text of that configuration reads back as. Key names,
// omitempty, an ,inline struct or map, a duration and a date all have to follow
// the yaml.v3 rules, because a decorator's options type is read by yaml.v3 and
// not by this package.
func TestOptionValueWritesWhatYAMLWrites(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		config any
		// want is the plain value both yaml.v3's text and optionValue must
		// come to, written as JSON so that the Go types underneath do not
		// matter.
		want string
	}{
		{
			name:   "the settings of the fault decorator",
			config: map[string]any{"errorRate": 0.25, "latency": "100ms"},
			want:   `{"errorRate":0.25,"latency":"100ms"}`,
		},
		{
			name:   "a decorator's options struct",
			config: decoratorOptions{Label: "uploads", Timeout: 1500 * time.Millisecond, Fail: true},
			want:   `{"fail":true,"label":"uploads","timeout":"1.5s"}`,
		},
		{
			name:   "an options struct with no tags",
			config: lowerOptions{ErrorRate: 0.25},
			want:   `{"errorrate":0.25}`,
		},
		{
			name:   "an omitempty field that holds nothing",
			config: durationOptions{Timeout: 1500 * time.Millisecond},
			want:   `{"timeout":"1.5s"}`,
		},
		{
			name:   "an omitempty field that holds something",
			config: durationOptions{Timeout: time.Second, Retry: 2 * time.Second},
			want:   `{"retry":"2s","timeout":"1s"}`,
		},
		{
			name:   "an inline struct",
			config: inlineStructOptions{Label: "x", Inner: innerOptions{Depth: 2}},
			want:   `{"depth":2,"label":"x"}`,
		},
		{
			name:   "an inline map",
			config: inlineMapOptions{Label: "x", Extra: map[string]string{"k": "v"}},
			want:   `{"k":"v","label":"x"}`,
		},
		{
			name:   "an inline pointer that holds nothing",
			config: inlinePtrOptions{Label: "uploads"},
			want:   `{"label":"uploads"}`,
		},
		{
			name:   "an inline pointer that holds something",
			config: inlinePtrOptions{Label: "uploads", Inner: &innerNoteOptions{Note: "y", Deep: 3}},
			want:   `{"deep":3,"label":"uploads","note":"y"}`,
		},
		{
			name:   "a list of names",
			config: []string{"read", "write", "remove"},
			want:   `["read","write","remove"]`,
		},
		{
			name:   "a list with no names in it",
			config: []string{},
			want:   `[]`,
		},
		{
			name:   "a list with nothing behind it",
			config: []string(nil),
			want:   `[]`,
		},
		{
			name:   "a map with no settings in it",
			config: map[string]string{},
			want:   `{}`,
		},
		{
			name:   "a map behind a pointer",
			config: &bytesOptions{Blob: []byte("hi")},
			want:   `{"blob":[104,105]}`,
		},
		{
			name:   "a setting of one of its own",
			config: map[string]tagText{"note": "hello"},
			want:   `{"note":"hello"}`,
		},
		{
			name:   "a setting that writes itself",
			config: freeForm{Value: "v"},
			want:   `{"any":"v"}`,
		},
		{
			name:   "a date",
			config: map[string]any{"when": time.Date(2020, time.March, 4, 5, 6, 7, 0, time.UTC)},
			want:   `{"when":"2020-03-04T05:06:07Z"}`,
		},
		{
			name:   "a number of a few digits",
			config: map[string]any{"f": float32(0.1)},
			want:   `{"f":0.1}`,
		},
		{
			name:   "nothing at all",
			config: nil,
			want:   `null`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			text := jsonOf(t, optionPlain(t, tc.config))
			if text != tc.want {
				t.Errorf("optionValue(%#v) = %s, want %s", tc.config, text, tc.want)
			}
			if got := jsonOf(t, yamlPlain(t, tc.config)); got != tc.want {
				t.Errorf("the configuration yaml.v3 writes for %#v reads back as %s, want %s", tc.config, got, tc.want)
			}

			// A decorator is read back through its own options type, so the
			// text written for it has to reach that type as the configuration
			// it was written from. A type that renders itself with a marshaller
			// of its own is left out: only it knows how to be read again.
			typ := reflect.TypeOf(tc.config)
			for typ != nil && typ.Kind() == reflect.Pointer {
				typ = typ.Elem()
			}
			if typ == nil || typ.Kind() != reflect.Struct || writesItself(reflect.New(typ).Interface()) {
				return
			}
			back := reflect.New(reflect.TypeOf(tc.config))
			if err := yaml.Unmarshal([]byte(text), back.Interface()); err != nil {
				t.Fatalf("the text %q written for %#v does not read back into %s: %v", text, tc.config, reflect.TypeOf(tc.config), err)
			}
			if !reflect.DeepEqual(back.Elem().Interface(), tc.config) {
				t.Errorf("the text %q written for %#v reads back into %s as %#v", text, tc.config, reflect.TypeOf(tc.config), back.Elem().Interface())
			}
		})
	}
}

// writesItself reports a type optionValue copies rather than takes apart
// because it renders itself: the ones yaml.v3 asks for text of its own.
func writesItself(v any) bool {
	switch v.(type) {
	case yaml.Marshaler, encoding.TextMarshaler:
		return true
	}
	return false
}

// TestAppendOptionRoundTripShapes goes over the configuration shapes measured
// by hand, including every one the options fuzzer found a decorator was
// recorded with the wrong settings for. Each one is written and read back: the
// options text is pinned, so that a URI a caller signs over its query stays
// predictable, and the configuration has to come back as it was given.
func TestAppendOptionRoundTripShapes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// config is what the decorator hands AppendOption.
		config any
		// wantOptions is the options text that must be written.
		wantOptions string
		// wantConfig is the configuration RemoveOptions must read back.
		wantConfig any
	}{
		{
			name:        "a comment line that carries text on",
			config:      " #  \nrest",
			wantOptions: `[{"deco":" #  \nrest"}]`,
			wantConfig:  " #  \nrest",
		},
		{
			name:        "a string that starts a comment line",
			config:      " #\n",
			wantOptions: `[{"deco":" #\n"}]`,
			wantConfig:  " #\n",
		},
		{
			name:        "a string with leading spaces and a break",
			config:      "  a\n",
			wantOptions: `[{"deco":"  a\n"}]`,
			wantConfig:  "  a\n",
		},
		{
			name:        "a comment line inside a list",
			config:      []string{" #\n", "ok"},
			wantOptions: `[{"deco":[" #\n","ok"]}]`,
			wantConfig:  []any{" #\n", "ok"},
		},
		{
			name:        "a comment line inside a nested list",
			config:      []any{"x", []any{" #\n"}},
			wantOptions: `[{"deco":["x",[" #\n"]]}]`,
			wantConfig:  []any{"x", []any{" #\n"}},
		},
		{
			name:        "a comment line inside a map inside a list",
			config:      []any{map[string]any{"k": " #\n"}},
			wantOptions: `[{"deco":[{"k":" #\n"}]}]`,
			wantConfig:  []any{map[string]any{"k": " #\n"}},
		},
		{
			name:        "a comment line inside a struct inside a list",
			config:      []any{struct{ S string }{S: " #\n"}},
			wantOptions: `[{"deco":[{"s":" #\n"}]}]`,
			wantConfig:  []any{map[string]any{"s": " #\n"}},
		},
		{
			name:        "a comment line inside an array",
			config:      [2]string{"a", " #\n"},
			wantOptions: `[{"deco":["a"," #\n"]}]`,
			wantConfig:  []any{"a", " #\n"},
		},
		{
			name:        "a comment line as a map key",
			config:      map[string]string{" #\n": "k"},
			wantOptions: `[{"deco":{" #\n":"k"}}]`,
			wantConfig:  map[string]any{" #\n": "k"},
		},
		{
			name:        "a comment line below text",
			config:      "x\n #\n",
			wantOptions: `[{"deco":"x\n #\n"}]`,
			wantConfig:  "x\n #\n",
		},
		{
			name:        "only a line break",
			config:      "\n",
			wantOptions: `[{"deco":"\n"}]`,
			wantConfig:  "\n",
		},
		{
			name:        "two line breaks",
			config:      "\n \n",
			wantOptions: `[{"deco":"\n \n"}]`,
			wantConfig:  "\n \n",
		},
		{
			name:        "a carriage return below a list of names",
			config:      []string{"ok", "\r"},
			wantOptions: `[{"deco":["ok","\r"]}]`,
			wantConfig:  []any{"ok", "\r"},
		},
		{
			name:        "a line break below a leading one, in a struct",
			config:      struct{ Text string }{Text: "\nx"},
			wantOptions: `[{"deco":{"text":"\nx"}}]`,
			wantConfig:  map[string]any{"text": "\nx"},
		},
		{
			name:        "text that starts with a space",
			config:      " a\nb",
			wantOptions: `[{"deco":" a\nb"}]`,
			wantConfig:  " a\nb",
		},
		{
			name:        "a tab and a carriage return",
			config:      []string{"tab\there", "a\r\nb"},
			wantOptions: `[{"deco":["tab\there","a\r\nb"]}]`,
			wantConfig:  []any{"tab\there", "a\r\nb"},
		},
		{
			name:        "a nested struct",
			config:      struct{ Nested struct{ S string } }{Nested: struct{ S string }{S: " #\n"}},
			wantOptions: `[{"deco":{"nested":{"s":" #\n"}}}]`,
			wantConfig:  map[string]any{"nested": map[string]any{"s": " #\n"}},
		},
		{
			name:        "the settings of an inline pointer",
			config:      inlinePtrOptions{Label: "uploads", Inner: &innerNoteOptions{Note: "y", Deep: 3}},
			wantOptions: `[{"deco":{"deep":3,"label":"uploads","note":"y"}}]`,
			wantConfig:  map[string]any{"deep": 3, "label": "uploads", "note": "y"},
		},
		{
			name:        "a setting named by a number",
			config:      map[int]string{7: "seven"},
			wantOptions: `[{"deco":{"7":"seven"}}]`,
			wantConfig:  map[string]any{"7": "seven"},
		},
		{
			name:        "a string that reads as a bool",
			config:      "true",
			wantOptions: `[{"deco":"true"}]`,
			wantConfig:  "true",
		},
		{
			name:        "a bare bool",
			config:      true,
			wantOptions: `[{"deco":true}]`,
			wantConfig:  true,
		},
		{
			name:        "a list with no names in it",
			config:      []string{},
			wantOptions: `[{"deco":[]}]`,
			wantConfig:  []any{},
		},
		{
			name:        "a map with no settings in it",
			config:      map[string]any{},
			wantOptions: `[{"deco":{}}]`,
			wantConfig:  map[string]any{},
		},
		{
			name:        "no configuration at all",
			config:      nil,
			wantOptions: `[{"deco":null}]`,
			wantConfig:  nil,
		},
		{
			name:        "the settings of the fault decorator",
			config:      map[string]any{"errorRate": 0.25, "latency": "100ms"},
			wantOptions: `[{"deco":{"errorRate":0.25,"latency":"100ms"}}]`,
			wantConfig:  map[string]any{"errorRate": 0.25, "latency": "100ms"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			added, err := AppendOption(&url.URL{Scheme: "memory"}, "deco", tc.config)
			if err != nil {
				t.Fatalf("AppendOption(%#v) = %v, want nil", tc.config, err)
			}
			if got := added.Query().Get(OptionsParam); got != tc.wantOptions {
				t.Errorf("options written for %#v = %q, want %q", tc.config, got, tc.wantOptions)
			}
			for _, char := range added.String() {
				if char == '\n' || char == '\r' {
					t.Fatalf("the URI %q holds a line break", added)
				}
			}
			_, opts, err := RemoveOptions(added.String())
			if err != nil {
				t.Fatalf("RemoveOptions(%q) = %v", added, err)
			}
			if len(opts) != 1 || opts[0].Name != "deco" {
				t.Fatalf("RemoveOptions(%q) = %v, want one option named deco", added, opts)
			}
			if diff := cmp.Diff(tc.wantConfig, opts[0].Config); diff != "" {
				t.Errorf("the configuration of %q after the round trip is wrong (-want +got):\n%s", "deco", diff)
			}
		})
	}
}

// TestAppendOptionRefusesWhatCannotBeWritten checks the other answer
// AppendOption gives: a configuration that has no place in a URI at all is
// refused with the decorator named, rather than written as a shorter or an
// empty one.
func TestAppendOptionRefusesWhatCannotBeWritten(t *testing.T) {
	t.Parallel()
	dupTag := struct {
		A string `yaml:"same"`
		B string `yaml:"same"`
	}{A: "a", B: "b"}
	conflict := inlineMapOptions{Label: "x", Extra: map[string]string{"label": "y"}}
	tests := []struct {
		name    string
		config  any
		wantErr string
	}{
		{name: "a channel", config: make(chan int), wantErr: "a value of type chan cannot be written"},
		{name: "a function", config: func() {}, wantErr: "a value of type func cannot be written"},
		{
			name:    "a map holding a channel",
			config:  map[string]any{"ch": make(chan int)},
			wantErr: "a value of type chan cannot be written",
		},
		{
			name:    "text that is not UTF-8",
			config:  "\x91",
			wantErr: "text that is not UTF-8 cannot be held in a URI",
		},
		{
			name:    "a map holding text that is not UTF-8",
			config:  map[string]string{"note": "a\xffb"},
			wantErr: "text that is not UTF-8 cannot be held in a URI",
		},
		{
			name:    "a setting with no name",
			config:  map[any]any{nil: "x"},
			wantErr: "a setting with no name cannot be held in a URI",
		},
		{
			name:    "two settings with the same name",
			config:  dupTag,
			wantErr: `the configuration of "deco" cannot be held in a URI, the setting "same" is held twice`,
		},
		{
			name:    "an inline map that answers for a setting of the struct",
			config:  conflict,
			wantErr: `the setting "label" is held twice`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := AppendOption(&url.URL{Scheme: "memory"}, "deco", tc.config)
			if err == nil {
				t.Fatalf("AppendOption(%#v) = nil, want an error", tc.config)
			}
			if !strings.Contains(err.Error(), "deco") {
				t.Errorf("AppendOption(%#v) = %v, want it to name the decorator", tc.config, err)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("AppendOption(%#v) = %v, want it to mention %q", tc.config, err, tc.wantErr)
			}
		})
	}
}
