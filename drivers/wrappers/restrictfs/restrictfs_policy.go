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
}

// FilesOnly is the policy that marks nothing, for a wrapper that restricts the
// Files of its [Options] and leaves every other name alone.
var FilesOnly Policy = filesOnly{}

type filesOnly struct{}

func (filesOnly) Restricted(string) bool { return false }

// DefaultPatterns is the shipped catalog of names that hold key material or
// credentials, in lower case.
var DefaultPatterns = []string{
	".env", ".env.*",
	"*.key", "*.pem", "*.p12", "*.pfx", "*.pkcs12", "*.ppk",
	"*.jks", "*.keystore", "*.kdb", "*.kdbx",
	"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "id_xmss", "id_sk_*",
	"credentials.json", "service-account*.json",
	".netrc", "_netrc", ".pgpass", ".git-credentials", ".htpasswd",
	".ssh", ".gnupg", ".aws", ".kube", "secrets",
}

// SensitiveFilePolicy restricts the files and folders that go by a name key
// material goes by, in any case and in the other spellings that Windows and
// macOS open the same file by.
type SensitiveFilePolicy struct {
	patterns []string
}

// NewSensitiveFilePolicy returns the shipped policy over patterns, where empty
// means [DefaultPatterns]. A pattern is a [path.Match] pattern for a whole path
// or for one component of it, so ".ssh" restricts everything below a folder of
// that name. It reports an error for a malformed pattern.
func NewSensitiveFilePolicy(patterns []string) (*SensitiveFilePolicy, error) {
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

	return &SensitiveFilePolicy{patterns: folded}, nil
}

// Restricted reports whether name or a folder it is in goes by a restricted
// name.
func (policy *SensitiveFilePolicy) Restricted(name string) bool {
	if isPlain(name) {
		return patternutil.Match(policy.patterns, name)
	}
	name = strings.ReplaceAll(name, pathutil.WindowsSeparator, pathutil.UnixSeparator)

	return patternutil.Match(policy.patterns, foldPath(name, false)) ||
		(strings.Contains(name, ":") && patternutil.Match(policy.patterns, foldPath(name, true)))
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
