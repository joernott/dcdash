// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tsigKeygen is the output of "tsig-keygen -a hmac-sha256 dcdash".
const tsigKeygen = `key "dcdash" {
	algorithm hmac-sha256;
	secret "c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2U=";
};
`

// rndcConfgen is a key file of "rndc-confgen -a" with comments and a second key.
const rndcConfgen = `# rndc key, created by rndc-confgen -a
/* used for updates
   and rndc */
key rndc-key {
	algorithm "HMAC-SHA512";
	// the secret
	secret "a2V5MmtleTJrZXkya2V5Mg==";
};
key "other." { algorithm hmac-sha1; secret "b3RoZXI="; };
`

func TestParseBindKeys(t *testing.T) {
	keys := ParseBindKeys(tsigKeygen)
	if len(keys) != 1 || keys[0] != (BindKey{"dcdash", "hmac-sha256", "c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2U="}) {
		t.Errorf("tsig-keygen: %+v", keys)
	}
	keys = ParseBindKeys(rndcConfgen)
	if len(keys) != 2 || keys[0] != (BindKey{"rndc-key", "hmac-sha512", "a2V5MmtleTJrZXkya2V5Mg=="}) ||
		keys[1] != (BindKey{"other", "hmac-sha1", "b3RoZXI="}) {
		t.Errorf("rndc-confgen: %+v", keys)
	}
	for _, s := range []string{"", "c2VjcmV0", "secret \"x\";", "a//b=="} {
		if keys := ParseBindKeys(s); keys != nil {
			t.Errorf("%q: %+v", s, keys)
		}
	}
	if k, err := FindBindKey(ParseBindKeys(rndcConfgen), "other."); err != nil || k.Secret != "b3RoZXI=" {
		t.Errorf("find other: %+v %v", k, err)
	}
	if _, err := FindBindKey(ParseBindKeys(rndcConfgen), ""); err == nil || !strings.Contains(err.Error(), "2 keys") {
		t.Errorf("find without name: %v", err)
	}
}

// writeKey writes a key file with mode 0600 and returns its path.
func writeKey(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBindKeyFile(t *testing.T) {
	tsig := writeKey(t, "dcdash.key", tsigKeygen)
	rndc := writeKey(t, "rndc.key", rndcConfgen)
	cfg, err := Parse(strings.NewReader(testKeyYAML + `
server:
  tls:
    mode: acme
    acme:
      accept_tos: true
      domains: [dcdash.example.com]
      dns:
        provider: rfc2136
        rfc2136: {nameserver: ns1.example.com, tsig_secret: "file:` + tsig + `"}
dns:
  providers:
    - name: bind-internal
      type: bind
      bind:
        nameserver: ns1.example.com
        tsig_key: rndc-key
        tsig_secret: "file:` + rndc + `"
        zones: [example.com]
        rndc: {binary: /usr/sbin/rndc, server: ns1.example.com, key: "file:` + rndc + `"}
        sftp:
          address: ns1.example.com
          user: dcdash
          private_key: "-----BEGIN OPENSSH PRIVATE KEY-----"
          host_key: "ssh-ed25519 AAAA"
          zone_dir: /zones
`))
	if err != nil {
		t.Fatal(err)
	}
	a := cfg.Server.TLS.ACME.DNS.RFC2136
	if a.TSIGKey != "dcdash" || a.TSIGAlgorithm != "hmac-sha256" || a.TSIGSecret.Value() != "c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2VjcmV0c2U=" {
		t.Errorf("acme: %+v", a)
	}
	b := cfg.DNS.Providers[0].Bind
	if b.TSIGKey != "rndc-key" || b.TSIGAlgorithm != "hmac-sha512" || b.TSIGSecret.Value() != "a2V5MmtleTJrZXkya2V5Mg==" {
		t.Errorf("bind: %+v", b.RFC2136)
	}
	if b.RNDC.KeyPath() != rndc || b.SFTP.PrivateKey.Value() != "-----BEGIN OPENSSH PRIVATE KEY-----" {
		t.Errorf("rndc key %q, sftp key %v", b.RNDC.KeyPath(), b.SFTP.PrivateKey)
	}
}

func TestBindKeyFileErrors(t *testing.T) {
	tsig := writeKey(t, "dcdash.key", tsigKeygen)
	rndc := writeKey(t, "rndc.key", rndcConfgen)
	_, err := Parse(strings.NewReader(testKeyYAML + `
server:
  tls: {mode: none}
dns:
  providers:
    - name: wrong-name
      type: bind
      bind: {nameserver: ns1, tsig_key: rndc, tsig_secret: "file:` + tsig + `", zones: [example.com]}
    - name: wrong-algorithm
      type: bind
      bind: {nameserver: ns1, tsig_algorithm: hmac-sha512, tsig_secret: "file:` + tsig + `", zones: [example.com],
             rndc: {binary: /usr/sbin/rndc, server: ns1, key: "inline"}}
    - name: two-keys
      type: bind
      bind: {nameserver: ns1, tsig_secret: "file:` + rndc + `", zones: [example.com],
             rndc: {binary: /usr/sbin/rndc, server: ns1, key: "file:` + rndc + `", key_file: /k}}
    - name: not-base64
      type: bind
      bind: {nameserver: ns1, tsig_key: k, tsig_secret: "file:` + writeKey(t, "plain", "c2VjcmV0 ;") + `", zones: [example.com],
             rndc: {binary: /usr/sbin/rndc, server: ns1, key: "file:` + writeKey(t, "x", "c2VjcmV0") + `"},
             sftp: {address: ns1, user: u, zone_dir: /z, host_key: x}}
`))
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{
		`providers[0].bind.tsig_secret: the key file has no key "rndc", only "dcdash"`,
		`providers[1].bind.tsig_algorithm "hmac-sha512": the key file has "hmac-sha256" for key "dcdash"`,
		`providers[1].bind.rndc.key: must be "file:/path"`,
		"providers[2].bind.tsig_secret: the key file has 2 keys; set the key name",
		"providers[2].bind.rndc.key: required",
		"providers[3].bind.tsig_secret: not a base64 secret or a BIND key file",
		"is not a BIND key file",
		"providers[3].bind.sftp.private_key: required",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in:\n%v", want, err)
		}
	}
}

func TestDeprecatedKeyFiles(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(p, []byte(testKeyYAML+`
server:
  tls: {mode: none}
dns:
  providers:
    - name: bind
      type: bind
      bind:
        nameserver: ns1
        tsig_key: k
        tsig_secret: "c2VjcmV0"
        zones: [example.com]
        rndc: {binary: /usr/sbin/rndc, server: ns1, key_file: /etc/dcdash/rndc.key}
        sftp: {address: ns1, user: u, private_key_file: /etc/dcdash/sftp.key, host_key: x, zone_dir: /z}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, warnings, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DNS.Providers[0].Bind.RNDC.KeyPath() != "/etc/dcdash/rndc.key" {
		t.Errorf("key path %q", cfg.DNS.Providers[0].Bind.RNDC.KeyPath())
	}
	w := strings.Join(warnings, "\n")
	for _, want := range []string{
		`dns.providers[0].bind.rndc.key_file is deprecated; use key: "file:/etc/dcdash/rndc.key"`,
		`dns.providers[0].bind.sftp.private_key_file is deprecated; use private_key: "file:/etc/dcdash/sftp.key"`,
	} {
		if !strings.Contains(w, want) {
			t.Errorf("missing warning %q in %q", want, w)
		}
	}
}
