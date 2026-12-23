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
	"bytes"
	"encoding/asn1"
	"encoding/binary"
)

// keePassSignatures start a password database of KeePass 1 and 2.
var keePassSignatures = [][]byte{
	{0x03, 0xd9, 0xa2, 0x9a, 0x65, 0xfb, 0x4b, 0xb5},
	{0x03, 0xd9, 0xa2, 0x9a, 0x67, 0xfb, 0x4b, 0xb5},
}

// holdsKeyStore reports whether content is a private key in DER or a file that
// keys or passwords are kept in. Each is told by its structure from the start, so
// that other binary files are not taken for one.
func holdsKeyStore(content []byte) bool {
	if len(content) < 8 {
		return false
	}
	switch binary.BigEndian.Uint32(content) {
	case 0xfeedfeed, 0xcececece:
		return holdsJavaKey(content[4:])
	}

	return bytes.HasPrefix(content, keePassSignatures[0]) || bytes.HasPrefix(content, keePassSignatures[1]) ||
		content[0] == asn1.TagSequence|0x20 && (isPKCS12(content) || isPrivateKeyDER(content))
}

// The PKCS standards whose object identifiers tell what a file is.
var (
	pkcs5     = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5}
	pkcs7     = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7}
	pkcs12PBE = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 1}
)

// isPrivateKeyDER reports whether content has the structure of a private key in
// PKCS #8, encrypted or not, in PKCS #1 or its form for DSA, or in SEC 1. The
// numbers are not checked, because that takes long for ones made to take long.
func isPrivateKeyDER(content []byte) bool {
	fields := derFields(content)
	if len(fields) < 2 {
		return false
	}
	if isEncryption(fields[0]) {
		return len(fields) == 2 && fields[1].Tag == asn1.TagOctetString
	}
	var version int
	if _, err := asn1.Unmarshal(fields[0].FullBytes, &version); err != nil || version < 0 || version > 1 || len(fields) < 3 {
		return false
	}
	switch second, third := fields[1], fields[2]; {
	case second.Tag == asn1.TagSequence:
		_, ok := algorithm(second)

		return ok && third.Tag == asn1.TagOctetString
	case second.Tag == asn1.TagOctetString:
		return version == 1 && len(second.Bytes) >= 20 && third.Class == asn1.ClassContextSpecific
	case second.Tag == asn1.TagInteger && len(second.Bytes) >= 64:
		integers := 0
		for _, field := range fields {
			if field.Class == asn1.ClassUniversal && field.Tag == asn1.TagInteger {
				integers++
			}
		}

		return len(fields) == integers && integers == 6 || integers >= 9
	}

	return false
}

// isEncryption reports whether field names a cipher that a password unlocks.
func isEncryption(field asn1.RawValue) bool {
	id, ok := algorithm(field)

	return ok && (hasPrefix(id, pkcs5) || hasPrefix(id, pkcs12PBE))
}

func hasPrefix(id, prefix asn1.ObjectIdentifier) bool {
	return len(id) > len(prefix) && id[:len(prefix)].Equal(prefix)
}

// algorithm returns the identifier that field, a sequence, begins with.
func algorithm(field asn1.RawValue) (id asn1.ObjectIdentifier, ok bool) {
	if field.Class != asn1.ClassUniversal || field.Tag != asn1.TagSequence {
		return nil, false
	}
	_, err := asn1.Unmarshal(field.Bytes, &id)

	return id, err == nil
}

// isPKCS12 reports whether content is a PKCS #12 file, which begins with the
// version 3 and with data that is plain or signed. What is in it is encrypted, so
// one that has certificates only counts too.
func isPKCS12(content []byte) bool {
	fields := derFields(content)
	if len(fields) < 2 {
		return false
	}
	var version int
	if _, err := asn1.Unmarshal(fields[0].FullBytes, &version); err != nil || version != 3 {
		return false
	}
	id, ok := algorithm(fields[1])

	return ok && hasPrefix(id, pkcs7) && (id[len(id)-1] == 1 || id[len(id)-1] == 2)
}

// derFields returns the fields of the sequence that content is, or nil when it is
// something else.
func derFields(content []byte) []asn1.RawValue {
	var sequence asn1.RawValue
	if _, err := asn1.Unmarshal(content, &sequence); err != nil || sequence.Class != asn1.ClassUniversal || sequence.Tag != asn1.TagSequence {
		return nil
	}
	var fields []asn1.RawValue
	for rest := sequence.Bytes; len(rest) > 0; {
		// No key has more fields, and a file may be made of nothing but.
		if len(fields) == 16 {
			return nil
		}
		var field asn1.RawValue
		var err error
		if rest, err = asn1.Unmarshal(rest, &field); err != nil {
			return nil
		}
		fields = append(fields, field)
	}

	return fields
}

// holdsJavaKey reports whether a Java key store, given from its version on, has a
// key in it. One with certificates only is a trust store, which is public.
func holdsJavaKey(store []byte) bool {
	const certificate = 2
	reader := fieldReader{rest: store}
	version, entries := reader.uint32(), reader.uint32()
	if version != 1 && version != 2 {
		return false
	}
	for range entries {
		tag := reader.uint32()
		reader.skip(int64(reader.uint16())) // The alias.
		reader.skip(8)                      // The date.
		if reader.short {
			return false
		}
		if tag != certificate {
			return true
		}
		if version == 2 {
			reader.skip(int64(reader.uint16())) // The type of the certificate.
		}
		reader.skip(int64(reader.uint32()))
	}

	return false
}

// fieldReader takes fields off the front of a file, and zeros once it is too
// short for one.
type fieldReader struct {
	rest  []byte
	short bool
}

func (r *fieldReader) skip(count int64) []byte {
	if r.short || count > int64(len(r.rest)) {
		r.short = true

		return make([]byte, 4)
	}
	field := r.rest[:count]
	r.rest = r.rest[count:]

	return field
}

func (r *fieldReader) uint16() uint16 { return binary.BigEndian.Uint16(r.skip(2)) }

func (r *fieldReader) uint32() uint32 { return binary.BigEndian.Uint32(r.skip(4)) }
