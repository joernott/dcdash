// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"net/http"
	"strings"

	"github.com/rs/zerolog/hlog"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/httpx"
)

// AuditWebhook is the audit action of a received webhook request (task 27.4).
const AuditWebhook = "webhook.receive"

// maxWebhookBody limits the body of a webhook request.
const maxWebhookBody = 1 << 20

// hiddenHeaders are request headers the expressions of a webhook trigger don't see.
var hiddenHeaders = []string{"Authorization", "Cookie", "Proxy-Authorization"}

// WebhookResult is the response of POST /api/v1/webhooks/{name}: the instances started
// and the workflows that failed to start. Workflows whose condition doesn't hold aren't
// listed.
type WebhookResult struct {
	Started []WebhookStarted `json:"started"`
	Failed  []WebhookFailed  `json:"failed"`
}

// WebhookStarted is an instance a webhook request started.
type WebhookStarted struct {
	Workflow string `json:"workflow"`
	Instance string `json:"instance"`
}

// WebhookFailed is a workflow a webhook request didn't start.
type WebhookFailed struct {
	Workflow string `json:"workflow"`
	Error    string `json:"error"`
}

// WithWebhooks receives the webhooks of the configuration (task 27.4).
func (a *API) WithWebhooks(hooks []config.Webhook) *API {
	a.webhooks = make(map[string]config.Webhook, len(hooks))
	for _, h := range hooks {
		a.webhooks[h.Name] = h
	}
	return a
}

// verifySignature checks the HMAC of the body in the signature header of a webhook.
func verifySignature(h config.Webhook, header string, body []byte) bool {
	sig, ok := strings.CutPrefix(strings.TrimSpace(header), h.Prefix)
	if !ok || sig == "" {
		return false
	}
	got, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	newHash := sha512.New
	if h.Hash() == "sha256" {
		newHash = func() hash.Hash { return sha256.New() }
	}
	mac := hmac.New(newHash, []byte(h.Secret.Value()))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

func (a *API) handleWebhook(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	hook, ok := a.webhooks[name]
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "not_found", "no such webhook")
		return
	}
	base := audit.FromRequest(r, "", "", "")
	base.Actor, base.ActorSource = "webhook:"+name, audit.SourceSystem
	refuse := func(status int, code, msg, result string) {
		a.engine.audit.RecordFor(r.Context(), base, AuditWebhook, name, result, map[string]any{"error": msg})
		httpx.WriteError(w, status, code, msg)
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			refuse(http.StatusRequestEntityTooLarge, "too_large", "the body is larger than 1 MiB", audit.ResultFailure)
			return
		}
		refuse(http.StatusBadRequest, "invalid_request", "cannot read the body", audit.ResultFailure)
		return
	}
	if !verifySignature(hook, r.Header.Get(hook.SignatureHeader()), body) {
		hlog.FromRequest(r).Warn().Str("component", "workflows").Str("webhook", name).Msg("webhook request with a wrong signature")
		refuse(http.StatusUnauthorized, "invalid_signature", "missing or wrong signature in "+hook.SignatureHeader(), audit.ResultDenied)
		return
	}
	var payload any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&payload); err != nil {
		refuse(http.StatusBadRequest, "invalid_request", "the body is not JSON", audit.ResultFailure)
		return
	}
	payload = numbers(payload)
	headers := map[string]any{}
	for k, v := range r.Header {
		if len(v) > 0 && !containsFold(hiddenHeaders, k) {
			headers[strings.ToLower(k)] = v[0]
		}
	}

	res := WebhookResult{Started: []WebhookStarted{}, Failed: []WebhookFailed{}}
	for _, d := range a.defs.Definitions() {
		for i := range d.Triggers {
			t := &d.Triggers[i]
			if t.Webhook != name {
				continue
			}
			input, ok, err := t.WebhookInput(payload, headers)
			if err != nil {
				res.Failed = append(res.Failed, WebhookFailed{Workflow: d.Name, Error: err.Error()})
				a.engine.audit.RecordFor(r.Context(), SystemStarterEntry(d), AuditStart, d.Name, audit.ResultFailure,
					map[string]any{"trigger": TriggerWebhook, "webhook": name, "error": err.Error()})
				continue
			}
			if !ok {
				continue
			}
			inst, err := a.engine.StartTrigger(r.Context(), d.Name, TriggerWebhook, input, true, map[string]any{"webhook": name})
			if err != nil {
				res.Failed = append(res.Failed, WebhookFailed{Workflow: d.Name, Error: err.Error()})
				continue
			}
			res.Started = append(res.Started, WebhookStarted{Workflow: d.Name, Instance: inst.ID})
		}
	}
	a.engine.audit.RecordFor(r.Context(), base, AuditWebhook, name, audit.ResultSuccess,
		map[string]any{"started": res.Started, "failed": res.Failed})
	httpx.WriteJSON(w, http.StatusAccepted, res)
}

// SystemStarterEntry is the audit entry of a trigger's start of a workflow.
func SystemStarterEntry(d *Definition) audit.Entry {
	st := SystemStarter(d)
	return audit.Entry{Actor: st.Username, ActorSource: st.Source}
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}
