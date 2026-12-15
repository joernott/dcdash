// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/config"
)

const wfHooked = `
title: Hooked
run_as: ops
input:
  type: object
  required: [name]
  properties:
    name: {type: string}
    id: {type: integer}
    cluster: {type: string}
triggers:
  - webhook: netbox
    when: 'payload.event == "created" and payload.object_type == "virtualization.virtualmachine"'
    input: {name: "${payload.data.name}", id: "${payload.data.id}", cluster: "${payload.data.cluster?.name ?? ''}"}
elements:
  - {id: start, type: startEvent, next: work}
  - {id: work, type: serviceTask, action: test.item.wait, input: {value: "${input.name}"}, next: end}
  - {id: end, type: endEvent}
`

// wfHookedAll starts on every request of the webhook; its input reads a header.
const wfHookedAll = `
title: Hooked all
run_as: ops
triggers:
  - webhook: netbox
    input: {agent: "${headers['user-agent']}", auth: "${headers['authorization'] ?? 'hidden'}"}
elements:
  - {id: start, type: startEvent, next: end}
  - {id: end, type: endEvent}
`

const hookSecret = "0123456789abcdef-secret"

func hmacHex(sha256Hash bool, body []byte) string {
	mac := hmac.New(sha512.New, []byte(hookSecret))
	if sha256Hash {
		mac = hmac.New(sha256.New, []byte(hookSecret))
	}
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestWebhookTriggerValidation(t *testing.T) {
	d, err := Parse("hooked", []byte(wfHooked))
	if err != nil {
		t.Fatal(err)
	}
	if tr := &d.Triggers[0]; tr.Kind() != TriggerWebhook {
		t.Errorf("kind %s", tr.Kind())
	}
	for _, c := range []struct{ name, from, to, want string }{
		{"schedule too", "webhook: netbox", "webhook: netbox\n    schedule: \"@daily\"", "webhook triggers have no schedule"},
		{"bad condition", `payload.event == "created"`, `payload.event ==`, "when:"},
		{"instance variable", `payload.data.name`, `input.name`, "input:"},
		{"when on a schedule", "webhook: netbox", "schedule: \"@daily\"", "when: only for webhooks and events"},
	} {
		_, err := Parse("hooked", []byte(strings.Replace(wfHooked, c.from, c.to, 1)))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	kept, errs := CheckWebhooks([]*Definition{d}, []string{"other"})
	if len(kept) != 0 || len(errs) != 1 || !strings.Contains(errs[0].Error(), `webhook: "netbox" isn't configured`) {
		t.Errorf("unconfigured: %v %v", kept, errs)
	}
	if kept, errs := CheckWebhooks([]*Definition{d}, []string{"netbox"}); len(kept) != 1 || len(errs) != 0 {
		t.Errorf("configured: %v %v", kept, errs)
	}
}

func TestWebhook(t *testing.T) {
	ctx := context.Background()
	env := newTestEnv(t, "hooked", wfHooked, "all", wfHookedAll, "user", wfAPI)
	api := serveAPIOf(t, env, NewAPI(env.defs, env.e, nil).WithWebhooks([]config.Webhook{
		{Name: "netbox", Secret: config.NewSecret(hookSecret)},
		{Name: "github", Secret: config.NewSecret(hookSecret), Header: "X-Hub-Signature-256", Algorithm: "sha256", Prefix: "sha256="},
	}))
	post := func(hook string, body []byte, header, sig string) (int, string, WebhookResult) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, api.srv.URL+"/api/v1/webhooks/"+hook, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "NetBox")
		req.Header.Set("Authorization", "Token not-for-workflows")
		if sig != "" {
			req.Header.Set(header, sig)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		var out struct {
			WebhookResult
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &out)
		return res.StatusCode, out.Error.Code, out.WebhookResult
	}

	created := []byte(`{"event": "created", "object_type": "virtualization.virtualmachine", "data": {"id": 42, "name": "vm1"}}`)
	status, _, res := post("netbox", created, "X-Hook-Signature", hmacHex(false, created))
	if status != http.StatusAccepted || len(res.Started) != 2 || len(res.Failed) != 0 {
		t.Fatalf("created: %d %+v", status, res)
	}
	byWorkflow := map[string]string{}
	for _, s := range res.Started {
		byWorkflow[s.Workflow] = s.Instance
	}
	snap, err := env.store.Get(ctx, byWorkflow["hooked"])
	inst := snap.Instance
	if err != nil || inst.Starter.Username != "workflow:hooked" || inst.Starter.Trigger != TriggerWebhook || inst.Starter.Role != "ops" ||
		inst.Input["name"] != "vm1" || inst.Input["id"] != 42 || inst.Input["cluster"] != "" {
		t.Errorf("instance: %+v %v", inst, err)
	}
	all, _ := env.store.Get(ctx, byWorkflow["all"])
	if all := all.Instance; all.Input["agent"] != "NetBox" || all.Input["auth"] != "hidden" {
		t.Errorf("headers: %+v", all)
	}

	// The condition doesn't hold: only the workflow without a condition starts.
	updated := []byte(`{"event": "updated", "object_type": "virtualization.virtualmachine", "data": {"id": 42, "name": "vm1"}}`)
	if status, _, res := post("netbox", updated, "X-Hook-Signature", hmacHex(false, updated)); status != http.StatusAccepted ||
		len(res.Started) != 1 || res.Started[0].Workflow != "all" {
		t.Errorf("updated: %d %+v", status, res)
	}
	// Input that the input schema refuses.
	noName := []byte(`{"event": "created", "object_type": "virtualization.virtualmachine", "data": {"id": 43}}`)
	if status, _, res := post("netbox", noName, "X-Hook-Signature", hmacHex(false, noName)); status != http.StatusAccepted ||
		len(res.Failed) != 1 || res.Failed[0].Workflow != "hooked" {
		t.Errorf("bad input: %d %+v", status, res)
	}
	// GitHub style: SHA-256 with a prefix; no workflow listens.
	if status, _, res := post("github", created, "X-Hub-Signature-256", "sha256="+hmacHex(true, created)); status != http.StatusAccepted ||
		len(res.Started) != 0 {
		t.Errorf("github: %d %+v", status, res)
	}

	for _, c := range []struct {
		name, hook, header, sig string
		body                    []byte
		status                  int
		code                    string
	}{
		{"unknown webhook", "gone", "X-Hook-Signature", hmacHex(false, created), created, http.StatusNotFound, "not_found"},
		{"no signature", "netbox", "X-Hook-Signature", "", created, http.StatusUnauthorized, "invalid_signature"},
		{"wrong signature", "netbox", "X-Hook-Signature", hmacHex(false, updated), created, http.StatusUnauthorized, "invalid_signature"},
		{"wrong algorithm", "netbox", "X-Hook-Signature", hmacHex(true, created), created, http.StatusUnauthorized, "invalid_signature"},
		{"missing prefix", "github", "X-Hub-Signature-256", hmacHex(true, created), created, http.StatusUnauthorized, "invalid_signature"},
		{"not hex", "netbox", "X-Hook-Signature", "zz", created, http.StatusUnauthorized, "invalid_signature"},
		{"not JSON", "netbox", "X-Hook-Signature", hmacHex(false, []byte("{")), []byte("{"), http.StatusBadRequest, "invalid_request"},
	} {
		if status, code, _ := post(c.hook, c.body, c.header, c.sig); status != c.status || code != c.code {
			t.Errorf("%s: %d %s", c.name, status, code)
		}
	}
	big := append([]byte(`{"x": "`), append(bytes.Repeat([]byte("a"), maxWebhookBody), []byte(`"}`)...)...)
	if status, code, _ := post("netbox", big, "X-Hook-Signature", hmacHex(false, big)); status != http.StatusRequestEntityTooLarge {
		t.Errorf("too large: %d %s", status, code)
	}

	e, _ := env.audit.Query(ctx, audit.Filter{Action: AuditWebhook})
	results := map[string]int{}
	for _, x := range e {
		if x.Actor != "webhook:"+x.Target || x.ActorSource != audit.SourceSystem {
			t.Errorf("audit actor: %+v", x)
		}
		results[x.Result]++
	}
	if results[audit.ResultSuccess] != 4 || results[audit.ResultDenied] != 5 || results[audit.ResultFailure] != 2 {
		t.Errorf("audit results: %v", results)
	}
}
