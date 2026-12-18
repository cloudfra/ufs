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
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// The types yaml.v3 writes in a form of its own, reached by name rather than by
// Go kind.
var (
	timeType     = reflect.TypeOf(time.Time{})
	durationType = reflect.TypeOf(time.Duration(0))
	nodeType     = reflect.TypeOf(yaml.Node{})
)

// optionValue converts a decorator configuration into the plain map, slice and
// scalar value that encoding/json can write on one line. yaml.v3 is not used to
// write it, because the text it writes for a string that holds a line break
// reads back as a shorter string: " #\n" as "", "\nx" as "x". Here a string is
// handed to encoding/json unchanged, and it escapes what it is given.
//
// The names of the keys come from the same yaml struct tags that
// [ufs.DecodeOptions] reads a configuration back by, so the text says what the
// decorator's own options type expects to find.
func optionValue(v reflect.Value) (any, error) {
	if !v.IsValid() {
		return nil, nil
	}

	// The types yaml.v3 has its own way of writing. Their text is taken from
	// yaml.v3 and read back as a plain value, so a time stays a length of time
	// or a date the way it always has in a URI.
	if value, ok, err := yamlLeaf(v); ok {
		return value, err
	}

	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return nil, nil
		}
		return optionValue(v.Elem())

	case reflect.Struct:
		fields, err := structFields(v)
		if err != nil {
			return nil, err
		}
		out := make(map[string]any, len(fields))
		for name, field := range fields {
			value, err := optionValue(field)
			if err != nil {
				return nil, err
			}
			out[name] = value
		}
		return out, nil

	case reflect.Map:
		out := make(map[string]any, v.Len())
		for _, key := range v.MapKeys() {
			name, err := mapKey(key)
			if err != nil {
				return nil, err
			}
			value, err := optionValue(v.MapIndex(key))
			if err != nil {
				return nil, err
			}
			out[name] = value
		}
		return out, nil

	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.IsNil() {
			// What yaml.v3 writes for a slice holding nothing, so that a
			// decorator reads an empty list rather than no setting at all.
			return []any{}, nil
		}
		out := make([]any, v.Len())
		for i := range v.Len() {
			value, err := optionValue(v.Index(i))
			if err != nil {
				return nil, err
			}
			out[i] = value
		}
		return out, nil

	case reflect.String:
		return writableText(v.String())

	case reflect.Bool:
		return v.Bool(), nil

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int(), nil

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v.Uint(), nil

	case reflect.Float32, reflect.Float64:
		return v.Float(), nil

	default:
		return nil, fmt.Errorf("a value of type %s cannot be written", v.Kind())
	}
}

// yamlLeaf reports how yaml.v3 writes v, for the few types it does not reach by
// Go kind: the ones with a marshaller of their own, and the date and duration
// types it recognises by name. The answer is that text read back as a plain
// value, so a duration of one and a half seconds is the text "1.5s" a decorator
// has always been handed.
func yamlLeaf(v reflect.Value) (value any, ok bool, err error) {
	if !v.CanInterface() {
		return nil, false, nil
	}
	iface := v.Interface()

	takesYAML := v.Type() == timeType ||
		v.Type() == durationType ||
		v.Type() == nodeType ||
		v.Kind() == reflect.Slice && v.Type().Elem().Kind() == reflect.Uint8 ||
		// reflect sees the digits of a float64 where yaml.v3 printed the ones
		// of a float32, so 0.1 would otherwise be written as 0.10000000149011612.
		v.Kind() == reflect.Float32
	if !takesYAML {
		switch iface.(type) {
		case yaml.Marshaler, encoding.TextMarshaler:
			takesYAML = true
		}
	}
	if !takesYAML {
		return nil, false, nil
	}

	data, err := yaml.Marshal(iface)
	if err != nil {
		return nil, true, fmt.Errorf("%s, %w", v.Type(), err)
	}
	if err := yaml.Unmarshal(data, &value); err != nil {
		return nil, true, fmt.Errorf("%s written as %q, %w", v.Type(), string(data), err)
	}
	if text, ok := value.(string); ok {
		if _, err := writableText(text); err != nil {
			return nil, true, fmt.Errorf("%s, %w", v.Type(), err)
		}
	}
	return value, true, nil
}

// structFields names the fields of a struct the way yaml.v3 names the keys it
// writes for them: by their yaml tag, or by their lowercased name without one,
// with a field tagged "-" left out, an ,inline struct's fields mixed in, and an
// omitempty field that holds nothing left out. Two fields that would take the
// same key are refused, because the text can only hold one of them.
func structFields(v reflect.Value) (map[string]reflect.Value, error) {
	out := map[string]reflect.Value{}
	typ := v.Type()
	for i := range typ.NumField() {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}
		value := v.Field(i)
		tag := field.Tag.Get("yaml")
		name, params, _ := strings.Cut(tag, ",")
		if name == "-" && params == "" {
			continue
		}
		inline := false
		empty := false
		for _, param := range strings.Split(params, ",") {
			switch param {
			case "inline":
				inline = true
			case "omitempty":
				empty = true
			}
		}
		if name == "" {
			name = strings.ToLower(field.Name)
		}
		if inline {
			inner, err := inlineFields(value)
			if err != nil {
				return nil, err
			}
			for key, field := range inner {
				if _, taken := out[key]; taken {
					return nil, fmt.Errorf("the setting %q is held twice, which cannot be held in a URI", key)
				}
				out[key] = field
			}
			continue
		}
		if empty && value.IsZero() {
			continue
		}
		if _, taken := out[name]; taken {
			return nil, fmt.Errorf("the setting %q is held twice, which cannot be held in a URI", name)
		}
		out[name] = value
	}
	return out, nil
}

// inlineFields holds the keys an ,inline field adds beside its owner's: the
// fields of a struct or the entries of a map, reached through a pointer when
// the field is one. yaml.v3 writes nothing for one that holds nothing and
// refuses any other kind, so this does too.
func inlineFields(v reflect.Value) (map[string]reflect.Value, error) {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil, nil
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.Struct:
		return structFields(v)
	case reflect.Map:
		out := map[string]reflect.Value{}
		for _, key := range v.MapKeys() {
			name, err := mapKey(key)
			if err != nil {
				return nil, err
			}
			out[name] = v.MapIndex(key)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("a field tagged ,inline holds %s", v.Kind())
	}
}

// writableText is text encoding/json can escape onto one line and that reads
// back as itself. Text that is not UTF-8 is refused: JSON replaces the bytes it
// cannot write with a marker character, and yaml.v3 falls back to base64 for
// it, which is not what a decorator's setting is read back as.
func writableText(text string) (string, error) {
	if !utf8.ValidString(text) {
		return "", fmt.Errorf("text that is not UTF-8 cannot be held in a URI")
	}
	return text, nil
}

// mapKey names a map key the way yaml.v3 writes it, which for anything but a
// string is the plain text of it.
func mapKey(key reflect.Value) (string, error) {
	if key.Kind() == reflect.Pointer || key.Kind() == reflect.Interface {
		if key.IsNil() {
			return "", fmt.Errorf("a setting with no name cannot be held in a URI")
		}
		key = key.Elem()
	}
	if key.Kind() == reflect.String {
		return writableText(key.String())
	}

	value, ok, err := yamlLeaf(key)
	if err != nil {
		return "", err
	}
	if ok {
		return fmt.Sprint(value), nil
	}
	switch key.Kind() {
	case reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return fmt.Sprint(key.Interface()), nil
	default:
		return "", fmt.Errorf("a %s cannot name a setting", key.Kind())
	}
}
