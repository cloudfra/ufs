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
	"testing"
)

// nothingRestricted is a policy that restricts nothing.
type nothingRestricted struct{}

func (nothingRestricted) Restricted(string) bool { return false }

func TestSensitiveFilePolicyNames(t *testing.T) {
	policy, err := NewSensitiveFilePolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"server.key", "a/b/api.key", "ca.pem", "bundle.p12", "bundle.pfx", "store.jks",
		"passwords.kdbx", "id_rsa", "home/id_ed25519", "id_sk_ecdsa", ".env", ".env.local",
		".ssh", ".ssh/known_hosts", "a/secrets/plain.txt", "credentials.json",
		"service-account-prod.json", "putty.ppk", ".gnupg/x", ".aws/config", ".kube/config",
		".netrc", "_netrc", ".pgpass", ".git-credentials", ".htpasswd",
		// Case, in letters that fold to ASCII too.
		"SERVER.KEY", "Id_Rsa", ".SSH/config", "server.\u212aey", ".\u017fsh/config",
		// Other spellings that Windows and macOS open the same file by.
		"server.key.", "server.key ", "server.key. .", "server.key::$DATA", ".ssh./config",
		".ssh::$INDEX_ALLOCATION/config", "server.key:stream", `sub\server.key`, ".s\u200csh/config",
		// A colon is part of a name elsewhere.
		"a:b.key",
	} {
		if !policy.Restricted(name) {
			t.Errorf("Restricted(%q) = false, want true", name)
		}
	}
	for _, name := range []string{
		".", "notes.txt", "keys", "keys/readme.txt", "server.key.pub/x.txt", "id_rsa.pub", "environment",
		"monkey", "ssh/config", "...", "secretsanta/list.txt",
	} {
		if policy.Restricted(name) {
			t.Errorf("Restricted(%q) = true, want false", name)
		}
	}
}

func TestSensitiveFilePolicyPatterns(t *testing.T) {
	policy, err := NewSensitiveFilePolicy([]string{"Private/*.TXT", "Drafts"})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{
		"private/a.txt": true, "PRIVATE/A.TXT": true, "a/drafts/b": true,
		"other/private/a.txt": false, "server.key": false,
	} {
		if got := policy.Restricted(name); got != want {
			t.Errorf("Restricted(%q) = %v, want %v", name, got, want)
		}
	}
	if _, err := NewSensitiveFilePolicy([]string{"ok", "[a-"}); err == nil {
		t.Error("NewSensitiveFilePolicy accepted a malformed pattern")
	}
}
