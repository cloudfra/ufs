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

func TestSensitiveFilePolicyNames(t *testing.T) {
	policy, err := NewSensitiveFilePolicy(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"server.key", "a/b/api.key", "ca.pem", "bundle.p12", "bundle.pfx", "store.jks",
		"passwords.kdbx", "id_rsa", "home/id_ed25519", "id_sk_ecdsa", ".env", ".env.local",
		".ssh", ".ssh/known_hosts", "a/secrets/plain.txt", "credentials.json",
		"service-account-prod.json", "putty.ppk", ".gnupg/x", ".aws/config", ".kube/config",
		".netrc", "_netrc", ".pgpass", ".git-credentials", ".htpasswd",
		// SSH keys on a security key, and those of a server.
		"id_ecdsa_sk", "id_ed25519_sk", "etc/ssh/ssh_host_ed25519_key",
		// Key stores and password managers.
		"release.jceks", "android.bks", "http.keytab", "authkey.p8", "code.pvk", "sops.agekey",
		"login.keychain-db", "vault.psafe3", "my.opvault/default/profile.js", "my.agilekeychain/a", "export.1pif",
		".password-store/mail.gpg", "profile/logins.json", "profile/key4.db",
		// Credentials of tools.
		".pypirc", ".dockercfg", ".dockerconfigjson", ".azure/accesstokens.json", ".vault-token", ".terraform.d/credentials.tfrc.json",
		"terraform.tfstate", "terraform.tfstate.backup", "gcloud/credentials.db", "gcloud/access_tokens.db",
		"gcloud/application_default_credentials.json", "client_secret_123.json", "kubeconfig", "prod.kubeconfig",
		".my.cnf", ".mylogin.cnf", "postgresql/pgpass.conf", ".s3cfg", ".boto", ".passwd-s3fs", ".smbcredentials",
		".rclone.conf", "rclone/rclone.conf", ".msmtprc", ".fetchmailrc", "filezilla/sitemanager.xml",
		"secrets.yaml", "secrets.yml", "secrets.json", "secrets.toml", "wp-config.php",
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
		// Ordinary files that sometimes hold a credential too.
		".npmrc", ".envrc", "go.env", "credentials/readme.txt", ".docker/dockerfile", "gcloud/main.go", "auth.json",
		// Public keys and what is signed or encrypted with one.
		"ssh_host_ed25519_key.pub", "id_ed25519_sk.pub", "release.asc", "archive-keyring.gpg", "server.crt", "ca.cer",
		"secrets.go", "main.tf", "monkey", "ssh/config", "...", "secretsanta/list.txt",
	} {
		if policy.Restricted(name) {
			t.Errorf("Restricted(%q) = true, want false", name)
		}
	}
}

func TestSensitiveFilePolicyPatterns(t *testing.T) {
	policy, err := NewSensitiveFilePolicy([]string{"Private/*.TXT", "Drafts"}, nil)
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
	if _, err := NewSensitiveFilePolicy([]string{"ok", "[a-"}, nil); err == nil {
		t.Error("NewSensitiveFilePolicy accepted a malformed pattern")
	}
}
