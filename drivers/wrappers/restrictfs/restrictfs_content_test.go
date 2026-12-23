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
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/cloudfra/ufs/drivers/types"
)

// privateKeyPEM is a new private key as text, under the given label.
func privateKeyPEM(t *testing.T, label string) string {
	t.Helper()
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	return string(pem.EncodeToMemory(&pem.Block{Type: label, Bytes: der}))
}

// TestSensitiveContentInUTF16 finds a key in the encoding that PowerShell on
// Windows gives a file it redirects text to.
func TestSensitiveContentInUTF16(t *testing.T) {
	policy, err := NewSensitiveFilePolicy(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for order, encoding := range map[string]binary.AppendByteOrder{"little": binary.LittleEndian, "big": binary.BigEndian} {
		for _, mark := range []string{"\ufeff", ""} {
			encode := func(text string) []byte {
				var encoded []byte
				for _, unit := range utf16.Encode([]rune(mark + text)) {
					encoded = encoding.AppendUint16(encoded, unit)
				}

				return encoded
			}
			for _, text := range []string{privateKeyPEM(t, "PRIVATE KEY"), "my key, für später\n" + "PuTTY-User-Key-" + "File-3"} {
				if !policy.Sensitive(encode(text)) {
					t.Errorf("Sensitive(%.20q in UTF-16, %s endian, mark %q) = false, want true", text, order, mark)
				}
			}
			if policy.Sensitive(encode(privateKeyPEM(t, "PUBLIC KEY"))) {
				t.Errorf("Sensitive(a public key in UTF-16, %s endian, mark %q) = true, want false", order, mark)
			}
		}
	}
}

func TestSensitiveContent(t *testing.T) {
	policy, err := NewSensitiveFilePolicy(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{
		privateKeyPEM(t, "PRIVATE KEY"),
		"a note\n" + privateKeyPEM(t, "RSA PRIVATE KEY"),
		privateKeyPEM(t, "ENCRYPTED PRIVATE KEY"),
		privateKeyPEM(t, "OPENSSH PRIVATE KEY"),
		privateKeyPEM(t, "PGP PRIVATE KEY BLOCK"),
		"a PRIVATE KEY is below\n" + privateKeyPEM(t, "PRIVATE KEY"),
		// In JSON, in source code, quoted in a mail, and behind the fields of an old format.
		`{"private` + `_key": ` + strconv.Quote(privateKeyPEM(t, "PRIVATE KEY")) + `}`,
		`{"private` + `_key":"` + strings.Repeat("0a1b", 16) + `"}`,
		strings.ReplaceAll(strconv.Quote(privateKeyPEM(t, "PRIVATE KEY")), `\n`, "\\n\" +\n\t\""),
		strings.ReplaceAll(privateKeyPEM(t, "PRIVATE KEY"), "\n", "\r\n> "),
		strings.Replace(privateKeyPEM(t, "RSA PRIVATE KEY"), "\n", "\nProc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC,00\n\n", 1),
		"PuTTY-User-Key-" + "File-3: ssh-ed25519",
		"[Interface]\nPrivateKey = " + base64.StdEncoding.EncodeToString(make([]byte, 32)) + "\nAddress = 10.0.0.2/32\n",
		"[Interface]\r\nPrivateKey=" + base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"# created: today\nAGE-SECRET-" + "KEY-1" + strings.Repeat("Q", 58),
		"AGE-SECRET-" + "KEY-PQ-1" + strings.Repeat("Q", 58),
	} {
		if !policy.Sensitive([]byte(content)) {
			t.Errorf("Sensitive(%.40q...) = false, want true", content)
		}
	}
	for _, content := range []string{
		"", "a note", "PRIVATE KEY", "BEGIN PRIVATE KEY", "----BEGIN PRIVATE KEY", "-----END PRIVATE KEY-----",
		privateKeyPEM(t, "PUBLIC KEY"), privateKeyPEM(t, "CERTIFICATE"),
		"-----BEGIN CERTIFICATE-----\nnot a PRIVATE KEY",
		strings.Repeat("PRIVATE KEY ", 5000),
		// What documentation and source code say about keys.
		`if strings.Contains(text, "-----BEGIN PRIVATE KEY-----") {`,
		"The file starts with `-----BEGIN OPENSSH PRIVATE KEY-----` and ends with `-----END OPENSSH PRIVATE KEY-----`.",
		"-----BEGIN RSA PRIVATE KEY-----\n...\n-----END RSA PRIVATE KEY-----\n",
		"-----BEGIN PRIVATE KEY-----\n<your key>\n-----END PRIVATE KEY-----\n",
		`key, ok := fields["private_key"]`, `{"private_key": "YOUR_KEY"}`, `{"private_key": ""}`,
		"[Interface]\nPrivateKey = <the key of this machine>\n",
		"[Peer]\nPublicKey = " + base64.StdEncoding.EncodeToString(make([]byte, 32)) + "\n",
		"PrivateKey = " + strings.Repeat("a", 60), "server.PrivateKey = parsedPrivateKeyOfTheServerThatWasConfigured()",
		"age writes AGE-SECRET-KEY-1... to the file",
	} {
		if policy.Sensitive([]byte(content)) {
			t.Errorf("Sensitive(%.40q...) = true, want false", content)
		}
	}

	custom, err := NewSensitiveFilePolicy(nil, []string{"TOP SECRET"})
	if err != nil {
		t.Fatal(err)
	}
	if !custom.Sensitive([]byte("this is TOP SECRET")) || !custom.Sensitive([]byte(privateKeyPEM(t, "PRIVATE KEY"))) {
		t.Error("a policy with its own marker misses the marker or a private key")
	}
	if _, err := NewSensitiveFilePolicy(nil, []string{""}); err == nil {
		t.Error("NewSensitiveFilePolicy accepted an empty marker, which is in every file")
	}
}

// contentTree holds a private key in a file with a clean name, among others.
func contentTree(t *testing.T) (string, types.FS) {
	t.Helper()
	key := "my key:\n" + privateKeyPEM(t, "PRIVATE KEY")
	dir, inner := newTree(t, map[string]string{
		"notes.txt": key, "plain.txt": "a note", "empty.txt": "",
		"limit.txt": key + strings.Repeat("x", defaultScanBytes-len(key)),
		"large.bin": key + strings.Repeat("x", defaultScanBytes-len(key)+1),
	})
	writeZip(t, filepath.Join(dir, "backup.zip"), map[string]string{"notes.txt": key, "plain.txt": "a note"})

	return dir, inner
}

func TestSensitiveContentIsNotOpened(t *testing.T) {
	dir, inner := contentTree(t)
	symlink(t, dir, "notes.txt", "link.txt")
	fsys := restrict(t, inner, Options{})
	for _, name := range []string{"notes.txt", "limit.txt", "link.txt", "backup.zip.d/notes.txt"} {
		assertRefused(t, "Open "+name, closing(fsys.Open(name)))
		_, err := fsys.ReadFile(name)
		assertRefused(t, "ReadFile "+name, err)
		assertRefused(t, "OpenFile "+name, closing(fsys.OpenFile(name, os.O_RDONLY, 0)))
	}
	for _, flag := range []int{os.O_RDWR, os.O_WRONLY, os.O_WRONLY | os.O_APPEND, os.O_RDWR | os.O_CREATE} {
		// Growing the file past the limit would make it readable.
		assertRefused(t, "OpenFile to write", closing(fsys.OpenFile("notes.txt", flag, 0o600)))
	}
	_, err := fsys.(types.ExternalPathGetFS).ExternalPath("notes.txt")
	assertRefused(t, "ExternalPath", err)

	// Only reading says what is in a file, so a listing describes it in full.
	if info, err := fsys.Stat("notes.txt"); err != nil || info.Size() == 0 {
		t.Errorf("Stat(notes.txt) = %v, %v, want it described", info, err)
	}
	// Replacing it with something else is no way to read it.
	if err := closing(fsys.OpenFile("notes.txt", os.O_RDWR|os.O_TRUNC, 0)); err != nil {
		t.Errorf("OpenFile to replace = %v, want nil", err)
	}
}

func TestOtherContentIsOpened(t *testing.T) {
	dir, inner := contentTree(t)
	fsys := restrict(t, inner, Options{})
	for _, name := range []string{"plain.txt", "empty.txt", "large.bin", "backup.zip.d/plain.txt"} {
		want, err := inner.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		file, err := fsys.Open(name)
		if err != nil {
			t.Fatalf("Open(%q) = %v", name, err)
		}
		if got, err := io.ReadAll(file); err != nil || !bytes.Equal(got, want) {
			t.Errorf("reading %q gives %d bytes, %v, want its %d from the start", name, len(got), err, len(want))
		}
		if err := file.Close(); err != nil {
			t.Error(err)
		}
		if got, err := fsys.ReadFile(name); err != nil || !bytes.Equal(got, want) {
			t.Errorf("ReadFile(%q) = %d bytes, %v, want %d", name, len(got), err, len(want))
		}
	}
	hostPath, err := fsys.(types.ExternalPathGetFS).ExternalPath("plain.txt")
	if err != nil || filepath.Base(hostPath) != "plain.txt" {
		t.Errorf("ExternalPath(plain.txt) = %q, %v, want its host path", hostPath, err)
	}

	appending, err := fsys.OpenFile("plain.txt", os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := appending.WriteString(", longer"); err != nil {
		t.Error(err)
	}
	if err := appending.Close(); err != nil {
		t.Error(err)
	}
	if got, err := fs.ReadFile(os.DirFS(dir), "plain.txt"); err != nil || string(got) != "a note, longer" {
		t.Errorf("plain.txt holds %q, %v after appending", got, err)
	}
}

// TestHandlesAreTheInnerOnes checks that a file that may be read comes with every
// capability of its handle: http.FileServer seeks, and ffmpeg wants a name.
func TestHandlesAreTheInnerOnes(t *testing.T) {
	_, inner := contentTree(t)
	fsys := restrict(t, inner, Options{})
	for _, name := range []string{"plain.txt", "backup.zip.d/plain.txt"} {
		want, err := inner.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := fsys.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		if reflect.TypeOf(got) != reflect.TypeOf(want) {
			t.Errorf("Open(%q) = %T, want a %T", name, got, want)
		}
		if err := errors.Join(got.Close(), want.Close()); err != nil {
			t.Error(err)
		}
	}
	file, err := fsys.Open("plain.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // Read only.
	if _, ok := file.(interface {
		Name() string
		Fd() uintptr
	}); !ok {
		t.Errorf("Open(plain.txt) = %T, want Name and Fd", file)
	}
}

func TestScanBytes(t *testing.T) {
	_, inner := contentTree(t)
	if err := closing(restrict(t, inner, Options{ScanBytes: -1}).Open("notes.txt")); err != nil {
		t.Errorf("Open(notes.txt) without a scan = %v, want nil", err)
	}
	_, inner = contentTree(t)
	assertRefused(t, "Open(large.bin) with a larger scan",
		closing(restrict(t, inner, Options{ScanBytes: 2 * defaultScanBytes}).Open("large.bin")))
	_, inner = contentTree(t)
	if err := closing(restrict(t, inner, Options{Policy: FilesOnly}).Open("notes.txt")); err != nil {
		t.Errorf("Open(notes.txt) with FilesOnly = %v, want nil", err)
	}
}

// forwardFS hands out handles that can only be read forward.
type forwardFS struct{ types.FS }

func (f forwardFS) Open(name string) (fs.File, error) {
	file, err := f.FS.Open(name)
	if err != nil {
		return nil, err
	}

	return struct{ fs.File }{file}, nil
}

func TestHandlesThatCannotSeek(t *testing.T) {
	_, inner := contentTree(t)
	fsys := restrict(t, forwardFS{inner}, Options{})
	assertRefused(t, "Open", closing(fsys.Open("notes.txt")))
	file, err := fsys.Open("plain.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // Read only.
	if got, err := io.ReadAll(file); err != nil || string(got) != "a note" {
		t.Errorf("reading plain.txt = %q, %v, want it from the start", got, err)
	}
}

// uploadFS keeps a file out of sight until it is written, as an object store does.
type uploadFS struct {
	types.FS
	opened error
}

func (f uploadFS) Open(string) (fs.File, error) { return nil, f.opened }

func TestWritingWhatCannotBeReadYet(t *testing.T) {
	_, inner := contentTree(t)
	fsys := restrict(t, uploadFS{inner, fs.ErrNotExist}, Options{})
	if err := closing(fsys.OpenFile("new.txt", os.O_WRONLY|os.O_CREATE, 0o600)); err != nil {
		t.Errorf("OpenFile(new.txt) = %v, want nil: there is no content to judge", err)
	}
	fsys = restrict(t, uploadFS{inner, fs.ErrPermission}, Options{})
	if err := closing(fsys.OpenFile("plain.txt", os.O_WRONLY|os.O_TRUNC, 0)); err != nil {
		t.Errorf("OpenFile to replace = %v, want nil: the old content is gone", err)
	}
	if err := closing(fsys.OpenFile("plain.txt", os.O_WRONLY, 0)); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("OpenFile to change = %v, want the error of looking into it", err)
	}
}

// failingReadFS hands out handles whose reads fail.
type failingReadFS struct {
	types.FS
	err error
}

type failingReadFile struct {
	types.File
	err error
}

func (f failingReadFile) ReadAt([]byte, int64) (int, error) { return 0, f.err }

func (f failingReadFS) Open(name string) (fs.File, error) {
	file, err := f.OpenFile(name, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}

	return failingReadFile{file, f.err}, nil
}

// TestUnreadableContentIsRefused checks that a file nobody could look into is
// not handed out as a harmless one.
func TestUnreadableContentIsRefused(t *testing.T) {
	broken := errors.New("broken")
	_, inner := contentTree(t)
	if err := closing(restrict(t, failingReadFS{inner, broken}, Options{}).Open("plain.txt")); !errors.Is(err, broken) {
		t.Errorf("Open() = %v, want the error of the read", err)
	}
}
