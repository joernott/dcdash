// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"slices"
	"strings"
	"testing"
)

func TestWebhookConfig(t *testing.T) {
	const ok = "{name: netbox, secret: 'a-long-enough-secret'}"
	for _, tc := range []struct {
		yaml, err string
	}{
		{"[" + ok + "]", ""},
		{"[{name: gh, secret: 'a-long-enough-secret', header: X-Hub-Signature-256, algorithm: sha256, prefix: 'sha256='}]", ""},
		{"[{name: Bad Name, secret: 'a-long-enough-secret'}]", "webhooks[0].name: lower case"},
		{"[" + ok + ", " + ok + "]", `webhooks[1].name: "netbox" is used twice`},
		{"[{name: netbox, secret: short}]", "webhooks[0].secret: required, at least 16"},
		{"[{name: netbox}]", "webhooks[0].secret: required"},
		{"[{name: netbox, secret: 'a-long-enough-secret', algorithm: md5}]", "webhooks[0].algorithm: sha256 or sha512"},
		{"[{name: netbox, secret: 'a-long-enough-secret', header: 'X Sig'}]", "webhooks[0].header: not a header name"},
	} {
		cfg, err := Parse(strings.NewReader(testKeyYAML + "server: {tls: {mode: none}}\nworkflows:\n  webhooks: " + tc.yaml + "\n"))
		switch {
		case tc.err == "" && err != nil:
			t.Errorf("%s: %v", tc.yaml, err)
		case tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)):
			t.Errorf("%s: error %v, want %q", tc.yaml, err, tc.err)
		case tc.err == "" && len(cfg.Workflows.Webhooks) > 0 && cfg.Workflows.Webhooks[0].Name == "netbox":
			h := cfg.Workflows.Webhooks[0]
			if h.SignatureHeader() != DefaultWebhookHeader || h.Hash() != "sha512" || !slices.Equal(cfg.Workflows.WebhookNames(), []string{"netbox"}) {
				t.Errorf("defaults: %+v", h)
			}
		}
	}
}
