// SPDX-License-Identifier: GPL-3.0-or-later

package switches_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/backup"
	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/netbox"
	"github.com/joernott/dcdash/internal/netbox/nbfake"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/session"
	"github.com/joernott/dcdash/internal/status"
	"github.com/joernott/dcdash/internal/store"
	"github.com/joernott/dcdash/internal/switches"
	"github.com/joernott/dcdash/internal/switches/aoscx/cxfake"
)

// Test users and their permissions.
var testUsers = map[string][]string{
	"admin":    {"switch:*:*:admin"},
	"viewer":   {"switch:sw1:*:read"},
	"operator": {"switch:sw1:port/*:operate"},
	"netops":   {"switch:sw1:*:read", "switch:sw1:port/1/1/5:write", "switch:sw1:vlan/4*:write"},
	"other":    {"dhcp:*:*:admin"},
	"backup":   {"switch:*:*:read", "switch:sw1:backup:write"},
	"reader":   {"switch:*:*:read", "netbox:netbox:ipam:read"},
	"ports":    {"switch:sw1:port/1/1/1:read", "switch:sw1:port/1/1/3:read", "switch:sw2:*:read"},
}

type apiEnv struct {
	sw1, sw2 *cxfake.Server
	srv      *httptest.Server
	svc      *switches.Service
	audit    *audit.Log
	nb       *nbfake.Server
	// backupDir is the backup repository of the switches.
	backupDir string
}

// newAPIEnv creates sw1 (NetBox device "sw1-nb" if withNetBox) and sw2 (wrong password in
// dcdash's configuration).
func newAPIEnv(t *testing.T, withNetBox ...bool) *apiEnv {
	t.Helper()
	e := &apiEnv{sw1: cxfake.New("dcdash", "pw"), sw2: cxfake.New("dcdash", "pw")}
	e.sw2.Hostname = "sw-two"
	cfgs := config.Switches{fakeSwitch(t, "sw1", "pw", e.sw1), fakeSwitch(t, "sw2", "wrong", e.sw2)}
	cfgs[0].NetBoxDevice = "sw1-nb"
	e.start(t, cfgs, len(withNetBox) > 0 && withNetBox[0])
	return e
}

// fakeSwitch serves a fake switch and returns its configuration with the given password.
func fakeSwitch(t *testing.T, name, password string, fake *cxfake.Server) config.Switch {
	t.Helper()
	hs := httptest.NewServer(fake)
	t.Cleanup(hs.Close)
	return config.Switch{Name: name, Type: config.SwitchTypeAOSCX, URL: hs.URL, Insecure: true,
		Username: "dcdash", Password: config.NewSecret(password)}
}

// start creates the service for the switches and serves its API.
func (e *apiEnv) start(t *testing.T, cfgs config.Switches, withNetBox bool) {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	auditLog := audit.New(st.DB(), zerolog.Nop())
	e.audit = auditLog
	if e.svc, err = switches.NewService(cfgs, auditLog, zerolog.Nop()); err != nil {
		t.Fatal(err)
	}
	e.backupDir = filepath.Join(t.TempDir(), "switches")
	repo, err := backup.Open(e.backupDir, config.BackupRepo{}, zerolog.Nop())
	if err != nil {
		t.Fatal(err)
	}
	e.svc.SetBackups(repo)
	if withNetBox {
		var nb *netbox.Service
		e.nb, nb = nbfake.NewService(t, auditLog)
		e.svc.SetNetBox(nb)
	}
	mux := http.NewServeMux()
	e.svc.Register(mux)
	authz := auth.NewAuthorizer(rbac.NewResolver("", nil), auditLog)
	inject := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if perms, ok := testUsers[r.Header.Get("X-Test-User")]; ok {
			user := r.Header.Get("X-Test-User")
			set, _ := rbac.ParseSet(perms)
			ctx := session.WithSession(r.Context(), &session.Session{ID: "sess-" + user, Username: user, Source: "ldap", Stage: session.StageAuthenticated})
			ctx = auth.WithSubject(ctx, &rbac.Subject{Username: user, Permissions: set})
			r = r.WithContext(ctx)
		}
		mux.ServeHTTP(w, r)
	})
	e.srv = httptest.NewServer(authz.Middleware(inject))
	t.Cleanup(e.srv.Close)
}

func (e *apiEnv) get(t *testing.T, user, path string, out any) int {
	t.Helper()
	st, _ := e.do(t, user, http.MethodGet, path, nil, out)
	return st
}

// do sends a request and decodes a successful response into out. It returns the status and
// the error code of a failed request.
func (e *apiEnv) do(t *testing.T, user, method, path string, body, out any) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	req.Header.Set("X-Test-User", user)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		var eb struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &eb)
		return res.StatusCode, eb.Error.Code
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("%s: %v: %s", path, err, data)
		}
	}
	return res.StatusCode, ""
}

func TestSwitchList(t *testing.T) {
	e := newAPIEnv(t)
	var l switches.SwitchList
	if st := e.get(t, "admin", "/api/v1/switches", &l); st != 200 || len(l.Switches) != 2 {
		t.Fatalf("%d %+v", st, l)
	}
	a, b := l.Switches[0], l.Switches[1]
	if a.Name != "sw1" || a.Status != "ok" || a.Hostname != "sw-test" || a.Model != "6000 24G 4SFP Swch" ||
		a.Firmware != "PL.10.08.1010" || a.APIVersion != "v10.08" || a.Host != "127.0.0.1" || !strings.HasPrefix(a.URL, "http://127.0.0.1:") || a.Booted == nil || len(a.Members) != 1 || a.Type != "aoscx" {
		t.Errorf("sw1: %+v", a)
	}
	if b.Name != "sw2" || b.Status != "unavailable" || b.Error != "the switch rejected dcdash's credentials" || b.Members == nil {
		t.Errorf("sw2: %+v", b)
	}
	// The inventory is cached: a second list does not log in or read again.
	requests := len(e.sw1.Requests())
	if st := e.get(t, "viewer", "/api/v1/switches", &l); st != 200 || len(l.Switches) != 1 || l.Switches[0].Name != "sw1" {
		t.Errorf("viewer: %d %+v", st, l)
	}
	if len(e.sw1.Requests()) != requests || e.sw1.Logins() != 1 {
		t.Errorf("not cached: %v", e.sw1.Requests())
	}
	if st := e.get(t, "other", "/api/v1/switches", &l); st != 200 || len(l.Switches) != 0 {
		t.Errorf("other: %d %+v", st, l)
	}
	if st := e.get(t, "nobody", "/api/v1/switches", nil); st != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", st)
	}
}

func TestStatusChecksAndClose(t *testing.T) {
	ctx := context.Background()
	e := newAPIEnv(t)
	checks := e.svc.StatusChecks()
	if len(checks) != 2 || checks[0].Kind != switches.Module || checks[0].Name != "sw1" {
		t.Fatalf("%+v", checks)
	}
	d, err := checks[0].Detail(ctx)
	if err != nil || d.Code != "switch.aoscx" || d.Text != "6000 24G 4SFP Swch sw-test, AOS-CX PL.10.08.1010" ||
		d.Params["hostname"] != "sw-test" {
		t.Errorf("sw1: %+v %v", d, err)
	}
	var se *status.Error
	if _, err := checks[1].Detail(ctx); !errors.As(err, &se) || se.Code != "switch.unauthorized" {
		t.Errorf("sw2: %v", err)
	}
	if err := e.svc.Close(); err != nil || e.sw1.Sessions() != 0 {
		t.Errorf("close: %v, %d sessions", err, e.sw1.Sessions())
	}
}

func TestNetBoxSwitches(t *testing.T) {
	e := newAPIEnv(t)
	got := e.svc.NetBoxSwitches(t.Context())
	want := []netbox.Switch{
		{Name: "sw1", Device: "sw1-nb", Model: "6000 24G 4SFP Swch", PartNumber: "R8N88A", Serial: "CN00000001"},
		// Without netbox_device, the switch name; the wrong password is reported.
		{Name: "sw2", Device: "sw2", Error: "the switch rejected dcdash's credentials"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

// TestConfigState: the state of the configuration has its own endpoint,
// because the switch takes seconds to compare (task 21.2).
func TestConfigState(t *testing.T) {
	e := newAPIEnv(t)
	state := func(user, query string) (int, string, switches.ConfigState) {
		t.Helper()
		var st switches.ConfigState
		code, errCode := e.do(t, user, "GET", "/api/v1/switches/sw1/config/state"+query, nil, &st)
		return code, errCode, st
	}
	if code, _, st := state("viewer", ""); code != 200 || st.Unsaved || st.CheckedAt.IsZero() {
		t.Fatalf("%d %+v", code, st)
	}
	// A change on the switch itself, not by dcdash: the cache hides it until
	// the refresh button asks for fresh data.
	e.sw1.Lock()
	e.sw1.Ports["1/1/5"].Description = "changed on the CLI"
	e.sw1.Unlock()
	if _, _, st := state("viewer", ""); st.Unsaved {
		t.Error("cache not used")
	}
	if _, _, st := state("viewer", "?fresh=true"); !st.Unsaved {
		t.Error("change not noticed")
	}
	// A change by dcdash saves the configuration.
	var res switches.PortResult
	if st, code := e.do(t, "netops", "PUT", "/api/v1/switches/sw1/ports/1/1/5", switches.PortUpdate{Description: ptr("esx1")}, &res); st != 200 || !res.Saved {
		t.Fatal(st, code, res)
	}
	if _, _, st := state("viewer", ""); st.Unsaved {
		t.Error("unsaved after saving")
	}
	// A failed save leaves it unsaved.
	e.sw1.FailNext("PUT", "/fullconfigs/startup-config", 500)
	if st, code := e.do(t, "netops", "PUT", "/api/v1/switches/sw1/ports/1/1/5", switches.PortUpdate{Description: ptr("esx2")}, &res); st != 200 || res.Saved {
		t.Fatal(st, code, res)
	}
	if _, _, st := state("viewer", ""); !st.Unsaved {
		t.Error("saved after a failed save")
	}
	// Errors of the switch; unknown and invisible switches.
	if code, _ := e.do(t, "admin", "GET", "/api/v1/switches/sw2/config/state", nil, nil); code < 400 {
		t.Errorf("unavailable switch: %d", code)
	}
	if code, _ := e.do(t, "other", "GET", "/api/v1/switches/sw1/config/state", nil, nil); code != 404 {
		t.Errorf("invisible: %d", code)
	}
	if code, _ := e.do(t, "admin", "GET", "/api/v1/switches/nope/config/state", nil, nil); code != 404 {
		t.Errorf("unknown: %d", code)
	}
}
