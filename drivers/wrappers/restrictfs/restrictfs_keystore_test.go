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
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/asn1"
	"encoding/binary"
	"math/big"
	"testing"
)

// javaStore is a Java key store of the given version with an entry of each of
// tags: 1 is a private key, 2 a certificate and 3 a secret key.
func javaStore(magic, version uint32, tags ...uint32) []byte {
	text := func(b []byte, s string) []byte { return append(binary.BigEndian.AppendUint16(b, uint16(len(s))), s...) } // #nosec G115 -- a short text
	store := binary.BigEndian.AppendUint32(nil, magic)
	store = binary.BigEndian.AppendUint32(store, version)
	store = binary.BigEndian.AppendUint32(store, uint32(len(tags))) // #nosec G115 -- a few entries
	for _, tag := range tags {
		store = text(binary.BigEndian.AppendUint32(store, tag), "an alias")
		store = binary.BigEndian.AppendUint64(store, 1700000000000)
		if tag == 2 {
			if version == 2 {
				store = text(store, "X.509")
			}
			store = append(binary.BigEndian.AppendUint32(store, 300), make([]byte, 300)...)
		}
	}

	return append(store, make([]byte, 20)...)
}

// pkcs12 is the frame of a PKCS #12 file: a version and typed content.
func pkcs12(t *testing.T, version int, contentType asn1.ObjectIdentifier) []byte {
	t.Helper()
	type contentInfo struct {
		Type    asn1.ObjectIdentifier
		Content []byte `asn1:"explicit,tag:0"`
	}
	file, err := asn1.Marshal(struct {
		Version int
		Safe    contentInfo
	}{version, contentInfo{contentType, make([]byte, 2000)}})
	if err != nil {
		t.Fatal(err)
	}

	return file
}

// encryptedKey is a key in PKCS #8 under the given cipher.
func encryptedKey(t *testing.T, cipher asn1.ObjectIdentifier) []byte {
	t.Helper()
	file, err := asn1.Marshal(struct {
		Cipher struct{ ID asn1.ObjectIdentifier }
		Data   []byte
	}{struct{ ID asn1.ObjectIdentifier }{cipher}, make([]byte, 200)})
	if err != nil {
		t.Fatal(err)
	}

	return file
}

func TestSensitiveKeyStores(t *testing.T) {
	policy, err := NewSensitiveFilePolicy(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der := func(encoded []byte, err error) []byte {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}

		return encoded
	}
	data := asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 1}
	signedData := asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 2}
	const jks, jceks = 0xfeedfeed, 0xcececece

	for name, content := range map[string][]byte{
		"PKCS #8":                      der(x509.MarshalPKCS8PrivateKey(private)),
		"PKCS #8 with RSA":             der(x509.MarshalPKCS8PrivateKey(rsaKey)),
		"PKCS #1":                      x509.MarshalPKCS1PrivateKey(rsaKey),
		"SEC 1":                        der(x509.MarshalECPrivateKey(ecKey)),
		"PKCS #8, encrypted":           encryptedKey(t, asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 13}),
		"PKCS #8, encrypted as in #12": encryptedKey(t, asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 1, 3}),
		"DSA":                          der(asn1.Marshal([]*big.Int{{}, rsaKey.N, rsaKey.D, rsaKey.D, rsaKey.D, rsaKey.D})),
		"PKCS #12":                     pkcs12(t, 3, data),
		"PKCS #12 signed":              pkcs12(t, 3, signedData),
		"JKS":                          javaStore(jks, 2, 1),
		"JKS, key behind certificates": javaStore(jks, 2, 2, 2, 1),
		"JKS of version 1":             javaStore(jks, 1, 2, 1),
		"JCEKS with a secret key":      javaStore(jceks, 2, 2, 3),
		"KeePass 2":                    append([]byte{0x03, 0xd9, 0xa2, 0x9a, 0x67, 0xfb, 0x4b, 0xb5}, make([]byte, 100)...),
		"KeePass 1":                    append([]byte{0x03, 0xd9, 0xa2, 0x9a, 0x65, 0xfb, 0x4b, 0xb5}, make([]byte, 100)...),
	} {
		if !policy.Sensitive(content) {
			t.Errorf("Sensitive(%s) = false, want true", name)
		}
	}

	cut := javaStore(jks, 2, 2, 1)
	for name, content := range map[string][]byte{
		"a public key":              der(x509.MarshalPKIXPublicKey(public)),
		"a PKCS #1 public key":      x509.MarshalPKCS1PublicKey(&rsaKey.PublicKey),
		"JKS with certificates":     javaStore(jks, 2, 2, 2),
		"JKS without an entry":      javaStore(jks, 2),
		"JKS that ends early":       cut[:200],
		"JKS that ends in a length": cut[:13],
		"JKS of a later version":    javaStore(jks, 9, 1),
		"signed data":               der(asn1.Marshal(struct{ Type asn1.ObjectIdentifier }{signedData})),
		"PKCS #12 of version 1":     pkcs12(t, 1, data),
		"encrypted data":            pkcs12(t, 3, asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 6}),
		"other typed content":       pkcs12(t, 3, asn1.ObjectIdentifier{1, 2, 3}),
		"ASN.1 of something else":   der(asn1.Marshal([]int{1, 2, 3})),
		"small numbers":             der(asn1.Marshal([]int{0, 2, 3, 4, 5, 6})),
		"numbers without end":       der(asn1.Marshal(make([]int, 20000))),
		"data with a hash":          encryptedKey(t, asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 1}),
		"half a KeePass header":     {0x03, 0xd9, 0xa2, 0x9a, 0, 0, 0, 0},
	} {
		if policy.Sensitive(content) {
			t.Errorf("Sensitive(%s) = true, want false", name)
		}
	}
}

func FuzzHoldsKeyStore(f *testing.F) {
	f.Add(javaStore(0xfeedfeed, 2, 2, 1))
	f.Add(javaStore(0xcececece, 1, 2, 3))
	f.Add([]byte{0x30, 0x06, 0x02, 0x01, 0x03, 0x30, 0x01, 0x06})
	f.Fuzz(func(_ *testing.T, content []byte) {
		holdsKeyStore(content)
	})
}
