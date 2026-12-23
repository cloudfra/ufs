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
	"errors"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/cloudfra/ufs/internal/pathutil"
	"github.com/cloudfra/ufs/internal/patternutil"
)

var _ Policy = (*SensitiveFilePolicy)(nil)

// Policy decides which entries a wrapper restricts. Implementations must be safe
// for concurrent use.
type Policy interface {
	// Restricted reports whether the entry at name, a valid path of the wrapped
	// file system, is restricted. A wrapper asks it about the path a caller used
	// and about every path that one leads to.
	Restricted(name string) bool
	// Sensitive reports whether content, all of a small file, restricts the file
	// that holds it. It must not keep content.
	Sensitive(content []byte) bool
}

// FilesOnly is the policy that marks nothing, for a wrapper that restricts the
// Files of its [Options] and leaves every other name alone.
var FilesOnly Policy = filesOnly{}

type filesOnly struct{}

func (filesOnly) Restricted(string) bool { return false }

func (filesOnly) Sensitive([]byte) bool { return false }

// DefaultPatterns is the shipped catalog of names that hold key material or
// credentials, in lower case. A name that ordinary files have as well, such as
// ".npmrc", "credentials" or "*.gpg", is not in it.
var DefaultPatterns = []string{
	".env", ".env.*", "secrets", "secrets.json", "secrets.toml", "secrets.yaml", "secrets.yml",
	// Keys and the stores they are kept in.
	"*.key", "*.pem", "*.p8", "*.p12", "*.pfx", "*.pkcs12", "*.ppk", "*.pvk", "*.agekey",
	"*.jks", "*.jceks", "*.bks", "*.keystore", "*.keytab", "*.keychain", "*.keychain-db", ".gnupg",
	".ssh", "id_rsa", "id_dsa", "id_ecdsa", "id_ecdsa_sk", "id_ed25519", "id_ed25519_sk", "id_xmss", "id_sk_*",
	"ssh_host_*_key",
	// Passwords.
	"*.kdb", "*.kdbx", "*.psafe3", "*.opvault", "*.agilekeychain", "*.1pif", ".password-store",
	"key3.db", "key4.db", "logins.json",
	".netrc", "_netrc", ".pgpass", "pgpass.conf", ".my.cnf", ".mylogin.cnf", ".htpasswd", ".smbcredentials",
	".msmtprc", ".fetchmailrc", "sitemanager.xml", "wp-config.php",
	// Credentials of tools and clouds.
	"credentials.json", "credentials.db", "access_tokens.db", "application_default_credentials.json",
	"service-account*.json", "client_secret*.json",
	".aws", ".azure", ".kube", "kubeconfig", "*.kubeconfig", ".vault-token",
	"credentials.tfrc.json", "*.tfstate", "*.tfstate.backup",
	".git-credentials", ".pypirc", ".dockercfg", ".dockerconfigjson",
	".s3cfg", ".boto", ".passwd-s3fs", "rclone.conf", ".rclone.conf",
}

// DefaultMarkers is the shipped catalog of texts that say a file holds a key,
// beside the header of a private key in PEM.
var DefaultMarkers = []string{"AGE-SECRET-KEY-", "\"private_key\"", "PuTTY-User-Key-File-"}

// SensitiveFilePolicy restricts the files and folders that go by a name key
// material goes by, in any case and in the other spellings that Windows and
// macOS open the same file by, and the files that hold a private key or are a store of keys or passwords.
type SensitiveFilePolicy struct {
	patterns []string
	names    nameIndex
	markers  [][]byte
}

// NewSensitiveFilePolicy returns the shipped policy over patterns and markers,
// where empty means [DefaultPatterns] and [DefaultMarkers]. A pattern is a [path.Match] pattern for a whole path
// or for one component of it, so ".ssh" restricts everything below a folder of
// that name. A marker is a text found anywhere in a file, in this very case. A
// private key or a key store is found whatever the markers are. It reports an error for a
// malformed pattern and for an empty marker.
func NewSensitiveFilePolicy(patterns, markers []string) (*SensitiveFilePolicy, error) {
	if len(patterns) == 0 {
		patterns = DefaultPatterns
	}
	if err := patternutil.Validate(patterns); err != nil {
		return nil, err
	}
	folded := slices.Clone(patterns)
	for i, pattern := range folded {
		folded[i] = foldCase(pattern)
	}

	if len(markers) == 0 {
		markers = DefaultMarkers
	}
	policy := &SensitiveFilePolicy{patterns: folded, names: newNameIndex(folded)}
	for _, marker := range markers {
		if marker == "" {
			return nil, errors.New("restrictfs: an empty marker is in every file")
		}
		policy.markers = append(policy.markers, []byte(marker))
	}

	return policy, nil
}

// Sensitive reports whether content is or holds a private key, a key store, a
// password database or a marker.
func (policy *SensitiveFilePolicy) Sensitive(content []byte) bool {
	if holdsKeyStore(content) {
		return true
	}
	if isUTF16(content) {
		content = bytes.ReplaceAll(content, []byte{0}, nil)
	}

	return holdsPrivateKey(content) || slices.ContainsFunc(policy.markers, func(marker []byte) bool {
		return bytes.Contains(content, marker)
	})
}

// isUTF16 reports whether content may be text in UTF-16. Either it starts with a
// byte order mark, or one byte of its first character is zero. What is looked for
// is ASCII, which has a zero in every character.
func isUTF16(content []byte) bool {
	return bytes.HasPrefix(content, []byte{0xff, 0xfe}) || bytes.HasPrefix(content, []byte{0xfe, 0xff}) ||
		len(content) > 1 && (content[0] == 0) != (content[1] == 0)
}

// holdsPrivateKey reports whether content has a PEM header whose label names a
// private key, as those of OpenSSH, PKCS #1, PKCS #8 and PGP do.
func holdsPrivateKey(content []byte) bool {
	const label = "PRIVATE KEY"
	for {
		before, after, found := bytes.Cut(content, []byte(label))
		if !found {
			return false
		}
		start := bytes.TrimRightFunc(before, func(r rune) bool {
			return r == ' ' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9'
		})
		if bytes.HasSuffix(start, []byte("-----")) && bytes.HasPrefix(before[len(start):], []byte("BEGIN ")) {
			return true
		}
		content = after
	}
}

// Restricted reports whether name or a folder it is in goes by a restricted
// name.
func (policy *SensitiveFilePolicy) Restricted(name string) bool {
	if isPlain(name) {
		return policy.names.match(name)
	}
	name = strings.ReplaceAll(name, pathutil.WindowsSeparator, pathutil.UnixSeparator)

	return policy.names.match(foldPath(name, false)) ||
		(strings.Contains(name, ":") && policy.names.match(foldPath(name, true)))
}

// isPlain reports whether folding leaves name as it is, which is the usual case
// and worth not allocating for.
func isPlain(name string) bool {
	if name == pathutil.CwdPath {
		return true
	}
	for i := range len(name) {
		switch c := name[i]; {
		case c >= unicode.MaxASCII, 'A' <= c && c <= 'Z', c == '\\', c == ':':
			return false
		case c == '.' || c == ' ':
			if i+1 == len(name) || name[i+1] == '/' {
				return false
			}
		}
	}

	return true
}

// foldPath spells every component of name the way the patterns are: without
// case, and without the dots and spaces that Windows drops from the end. With
// cutStream it also drops what follows a colon, which Windows takes for a stream
// of the file and other systems for a part of its name.
func foldPath(name string, cutStream bool) string {
	components := strings.Split(name, pathutil.UnixSeparator)
	for i, component := range components {
		if cutStream {
			component, _, _ = strings.Cut(component, ":")
		}
		components[i] = foldCase(strings.TrimRight(component, ". "))
	}

	return path.Join(components...)
}

// foldCase drops case, also from the letters that only meet in upper case such
// as the long s, and the invisible characters that HFS+ ignores in a name.
func foldCase(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}

		return unicode.ToLower(unicode.ToUpper(r))
	}, s)
}
