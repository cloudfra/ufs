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
	"regexp"
	"slices"
)

// keyTexts match a private key in text with the beginning of the key itself. The
// words that announce one are in documentation and source code too, which are to
// stay readable. Each begins with a fixed text, which is what makes them fast.
var keyTexts = []*regexp.Regexp{
	// PEM, as OpenSSH, PKCS #1, PKCS #8 and PGP write it. Between its header and
	// the key are line ends, also as a string in JSON or source code has them, and
	// maybe fields such as "Proc-Type: 4,ENCRYPTED".
	regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----` +
		"(?:\\\\+[nrt]|[\\s\"'`+,;\\\\#*>|])*" + `(?:[A-Za-z0-9+/]{16}|[A-Z][A-Za-z-]+: )`),
	regexp.MustCompile(`AGE-SECRET-KEY-(?:PQ-)?1[0-9A-Z]{50}`),
	regexp.MustCompile(`"private_key"\s*:\s*"[A-Za-z0-9+/=_-]{32}`),
	// WireGuard, whose keys are 32 bytes.
	regexp.MustCompile(`PrivateKey[ \t]*=[ \t]*[A-Za-z0-9+/]{43}=`),
}

// holdsKeyText reports whether content has a private key in text.
func holdsKeyText(content []byte) bool {
	return slices.ContainsFunc(keyTexts, func(key *regexp.Regexp) bool { return key.Match(content) })
}
