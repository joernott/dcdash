// SPDX-License-Identifier: GPL-3.0-or-later

package dhcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/auth"
	"github.com/joernott/dcdash/internal/config"
	"github.com/joernott/dcdash/internal/dhcp"
	"github.com/joernott/dcdash/internal/dhcp/kea/keafake"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/session"
	"github.com/joernott/dcdash/internal/status"
	"github.com/joernott/dcdash/internal/store"
)

// Test users and their permissions.
var testUsers = map[string][]string{
	"admin":  {"dhcp:*:*:admin"},
	"viewer": {"dhcp:kea4-a:*:read"},
	"netops": {"dhcp:kea4-a:192.0.2.0/24:write"},
	"other":  {"proxmox:*:*:admin"},
}

type apiEnv struct {
	a, b, v6 *keafake.Server
	srv      *httptest.Server
	audit    *audit.Log
	svc      *dhcp.Service
}

func subnets4() []keafake.Subnet {
	return []keafake.Subnet{
		{ID: 1, Prefix: "192.0.2.0/24", Pools: []string{"192.0.2.100-192.0.2.199"}, Total: 100, Options: []map[string]any{
			{"name": "routers", "code": 3, "space": "dhcp4", "data": "192.0.2.1", "always-send": false},
			{"name": "domain-name-servers", "code": 6, "space": "dhcp4", "data": "192.0.2.2, 192.0.2.3"},
		}},
		{ID: 2, Prefix: "198.51.100.0/24", Pools: []string{"198.51.100.10-198.51.100.19"}, Total: 10},
	}
}

// newAPIEnv creates kea4-a and kea4-b (an HA pair) and kea6. setup changes
// the fakes before the service probes them.
func newAPIEnv(t *testing.T, setup func(e *apiEnv)) *apiEnv {
	t.Helper()
	e := &apiEnv{
		a:  keafake.New("v4", "dcdash", "pw", subnets4()...),
		b:  keafake.New("v4", "dcdash", "pw", subnets4()...),
		v6: keafake.New("v6", "dcdash", "pw", keafake.Subnet{ID: 1, Prefix: "2001:db8:1::/64", Pools: []string{"2001:db8:1::1000-2001:db8:1::1fff"}, Total: 4096}),
	}
	for _, f := range []*keafake.Server{e.a, e.b} {
		f.AddLease(keafake.Lease{IP: "192.0.2.100", HWAddress: "11:22:33:44:55:01", Hostname: "laptop", SubnetID: 1})
		f.AddLease(keafake.Lease{IP: "198.51.100.10", HWAddress: "11:22:33:44:55:01", Hostname: "laptop", SubnetID: 2})
		f.AddConfigReservation(keafake.Host{"subnet-id": 1, "hw-address": "aa:bb:cc:00:00:01", "ip-address": "192.0.2.10", "hostname": "printer"})
	}
	e.b.Set(func(s *keafake.Settings) { s.Hooks = append(s.Hooks, "ha") })
	if setup != nil {
		setup(e)
	}
	var cfgs []config.DHCPServer
	for _, s := range []struct {
		name, family, group string
		fake                *keafake.Server
	}{{"kea4-a", "v4", "site1", e.a}, {"kea4-b", "v4", "site1", e.b}, {"kea6", "v6", "", e.v6}} {
		hs := httptest.NewServer(s.fake)
		t.Cleanup(hs.Close)
		cfgs = append(cfgs, config.DHCPServer{Name: s.name, Family: s.family, URL: hs.URL, Insecure: true,
			Username: "dcdash", Password: config.NewSecret("pw"), HAGroup: s.group})
	}

	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e.audit = audit.New(st.DB(), zerolog.Nop())
	svc, err := dhcp.NewService(cfgs, e.audit, zerolog.Nop())
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	svc.Register(mux)
	e.svc = svc
	authz := auth.NewAuthorizer(rbac.NewResolver("", nil), e.audit)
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
	return e
}

// do sends a request and decodes a successful response into out. It returns
// the status and the error code of a failed request.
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
			t.Fatalf("%s %s: %v: %s", method, path, err, data)
		}
	}
	return res.StatusCode, ""
}

func (e *apiEnv) entries(t *testing.T, action string) []audit.Entry {
	t.Helper()
	l, err := e.audit.Query(context.Background(), audit.Filter{Action: action})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

const base = "/api/v1/dhcp/servers"

func TestServersAndSubnets(t *testing.T) {
	e := newAPIEnv(t, nil)
	var sl dhcp.ServerList
	if code, _ := e.do(t, "admin", "GET", base, nil, &sl); code != 200 || len(sl.Servers) != 3 {
		t.Fatalf("servers: %d %+v", code, sl)
	}
	a, b := sl.Servers[0], sl.Servers[1]
	if a.Status != "ok" || a.Version != "3.0.4" || a.HAGroup != "site1" || len(a.Partners) != 1 || a.Partners[0] != "kea4-b" ||
		!a.Capabilities.ReservationWrite || len(a.SearchKeys) != 4 || len(a.HA) != 0 {
		t.Errorf("kea4-a: %+v", a)
	}
	if len(b.HA) != 1 || b.HA[0].State != "hot-standby" || !b.HA[0].InTouch || sl.Servers[2].Family != "v6" {
		t.Errorf("kea4-b / kea6: %+v %+v", b, sl.Servers[2])
	}
	if code, _ := e.do(t, "viewer", "GET", base, nil, &sl); code != 200 || len(sl.Servers) != 1 || sl.Servers[0].Name != "kea4-a" {
		t.Errorf("viewer servers: %d %+v", code, sl)
	}
	if code, _ := e.do(t, "other", "GET", base, nil, &sl); code != 200 || len(sl.Servers) != 0 {
		t.Errorf("other servers: %d %+v", code, sl)
	}
	// The configured links of a server are listed.
	e.svc.SetLinks(map[string]*status.Links{"kea4-a": {SSH: "ssh://root@kea4-a"}})
	if code, _ := e.do(t, "viewer", "GET", base, nil, &sl); code != 200 || sl.Servers[0].Links == nil ||
		sl.Servers[0].Links.SSH != "ssh://root@kea4-a" {
		t.Errorf("links: %d %+v", code, sl)
	}

	var subs dhcp.SubnetList
	if code, _ := e.do(t, "viewer", "GET", base+"/kea4-a/subnets", nil, &subs); code != 200 || len(subs.Subnets) != 2 ||
		subs.Subnets[0].Stats == nil || subs.Subnets[0].Stats.Assigned != 1 || subs.Subnets[0].Pools[0] != "192.0.2.100-192.0.2.199" {
		t.Errorf("viewer subnets: %d %+v", code, subs)
	}
	if code, _ := e.do(t, "netops", "GET", base+"/kea4-a/subnets", nil, &subs); code != 200 || len(subs.Subnets) != 1 {
		t.Errorf("netops subnets: %d %+v", code, subs)
	}
	if code, _ := e.do(t, "viewer", "GET", base+"/kea4-b/subnets", nil, nil); code != 403 {
		t.Errorf("viewer kea4-b: %d", code)
	}
	if code, _ := e.do(t, "admin", "GET", base+"/nope/subnets", nil, nil); code != 404 {
		t.Errorf("unknown server: %d", code)
	}
}

func TestUnavailableServer(t *testing.T) {
	e := newAPIEnv(t, func(e *apiEnv) { e.v6.Set(func(s *keafake.Settings) { s.Unavailable = true }) })
	var sl dhcp.ServerList
	if code, _ := e.do(t, "admin", "GET", base, nil, &sl); code != 200 || sl.Servers[2].Status != "unavailable" ||
		sl.Servers[2].Error != "server not reachable" || sl.Servers[0].Status != "ok" {
		t.Errorf("servers: %d %+v", code, sl)
	}
	if code, c := e.do(t, "admin", "GET", base+"/kea6/subnets", nil, nil); code != 502 || c != "upstream_unavailable" {
		t.Errorf("subnets: %d %s", code, c)
	}

	// Without hooks, the features are unsupported.
	e = newAPIEnv(t, func(e *apiEnv) { e.v6.Set(func(s *keafake.Settings) { s.Hooks = nil }) })
	if code, c := e.do(t, "admin", "GET", base+"/kea6/leases?by=ip&q=2001:db8:1::5", nil, nil); code != 409 || c != "unsupported" {
		t.Errorf("leases without lease_cmds: %d %s", code, c)
	}
	if code, c := e.do(t, "admin", "GET", base+"/kea6/reservations", nil, nil); code != 409 || c != "unsupported" {
		t.Errorf("reservations without host_cmds: %d %s", code, c)
	}
	// Subnets then come from config-get, without pools or statistics.
	var subs dhcp.SubnetList
	if code, _ := e.do(t, "admin", "GET", base+"/kea6/subnets", nil, &subs); code != 200 || len(subs.Subnets) != 1 ||
		subs.Subnets[0].Prefix != "2001:db8:1::/64" || subs.Subnets[0].Stats != nil || len(subs.Subnets[0].Pools) != 0 {
		t.Errorf("subnets without hooks: %d %+v", code, subs)
	}
}

func TestLeases(t *testing.T) {
	e := newAPIEnv(t, nil)
	var ll dhcp.LeaseList
	if code, _ := e.do(t, "viewer", "GET", base+"/kea4-a/leases?subnet=1", nil, &ll); code != 200 || len(ll.Leases) != 1 ||
		ll.Leases[0].Subnet != "192.0.2.0/24" || ll.Leases[0].State != "assigned" || ll.Leases[0].CanDelete {
		t.Errorf("subnet leases: %d %+v", code, ll)
	}
	if code, _ := e.do(t, "viewer", "GET", base+"/kea4-a/leases?by=hw-address&q=11:22:33:44:55:01", nil, &ll); code != 200 || len(ll.Leases) != 2 {
		t.Errorf("viewer search: %d %+v", code, ll)
	}
	// Search results are filtered by subnet permission.
	if code, _ := e.do(t, "netops", "GET", base+"/kea4-a/leases?by=hostname&q=laptop", nil, &ll); code != 200 || len(ll.Leases) != 1 || !ll.Leases[0].CanDelete {
		t.Errorf("netops search: %d %+v", code, ll)
	}
	if code, _ := e.do(t, "netops", "GET", base+"/kea4-a/leases?subnet=2", nil, nil); code != 403 {
		t.Errorf("netops subnet 2: %d", code)
	}
	if code, c := e.do(t, "viewer", "GET", base+"/kea4-a/leases?by=duid&q=00:01", nil, nil); code != 400 || c != "invalid_request" {
		t.Errorf("v4 by DUID: %d %s", code, c)
	}
	if code, _ := e.do(t, "viewer", "GET", base+"/kea4-a/leases", nil, nil); code != 400 {
		t.Errorf("no query: %d", code)
	}

	// Delete: operate on the lease's subnet; the HA partner loses the lease too.
	if code, _ := e.do(t, "viewer", "DELETE", base+"/kea4-a/leases/192.0.2.100", nil, nil); code != 403 {
		t.Errorf("viewer delete: %d", code)
	}
	if code, _ := e.do(t, "netops", "DELETE", base+"/kea4-a/leases/198.51.100.10", nil, nil); code != 403 {
		t.Errorf("netops delete in subnet 2: %d", code)
	}
	var dr dhcp.LeaseDeleteResult
	if code, _ := e.do(t, "netops", "DELETE", base+"/kea4-a/leases/192.0.2.100", nil, &dr); code != 200 ||
		len(dr.Partners) != 1 || dr.Partners[0].Server != "kea4-b" || !dr.Partners[0].Done {
		t.Errorf("delete: %d %+v", code, dr)
	}
	if code, c := e.do(t, "netops", "DELETE", base+"/kea4-a/leases/192.0.2.100", nil, nil); code != 404 || c != "not_found" {
		t.Errorf("delete twice: %d %s", code, c)
	}
	var lb dhcp.LeaseList
	if e.do(t, "admin", "GET", base+"/kea4-b/leases?subnet=1", nil, &lb); len(lb.Leases) != 0 {
		t.Errorf("partner still has the lease: %+v", lb)
	}
	l := e.entries(t, "dhcp.lease.delete")
	if len(l) != 1 || l[0].Target != "kea4-a/192.0.2.0/24" || l[0].Details["ip"] != "192.0.2.100" || l[0].Details["partners"] == nil {
		t.Errorf("audit: %+v", l)
	}
}

func TestReservations(t *testing.T) {
	e := newAPIEnv(t, nil)
	path := base + "/kea4-a/reservations"
	var rl dhcp.ReservationList
	if code, _ := e.do(t, "viewer", "GET", path, nil, &rl); code != 200 || len(rl.Reservations) != 1 ||
		!rl.Reservations[0].ReadOnly || rl.Reservations[0].Source != "config" || rl.Reservations[0].IPAddresses[0] != "192.0.2.10" {
		t.Fatalf("list: %d %+v", code, rl)
	}
	req := dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "hw-address", Identifier: "AA-BB-CC-00-00-02", IPAddresses: []string{"192.0.2.11"}, Hostname: "Scanner"}
	if code, _ := e.do(t, "viewer", "POST", path, req, nil); code != 403 {
		t.Errorf("viewer create: %d", code)
	}
	var created dhcp.ReservationView
	if code, c := e.do(t, "netops", "POST", path, req, &created); code != 201 || created.Identifier != "aa:bb:cc:00:00:02" ||
		created.Hostname != "scanner" || created.ReadOnly || created.Source != "database" {
		t.Fatalf("create: %d %s %+v", code, c, created)
	}
	if code, c := e.do(t, "netops", "POST", path, req, nil); code != 422 || c != "rejected" {
		t.Errorf("duplicate: %d %s", code, c)
	}
	for _, bad := range []dhcp.ReservationRequest{
		{SubnetID: 1, IdentifierType: "hw-address", Identifier: "zz", IPAddresses: []string{"192.0.2.12"}},
		{SubnetID: 1, IdentifierType: "duid", Identifier: "00:01", IPAddresses: []string{"192.0.2.12"}},
		{SubnetID: 1, IdentifierType: "hw-address", Identifier: "aa:bb:cc:00:00:03", IPAddresses: []string{"198.51.100.5"}},
		{SubnetID: 1, IdentifierType: "hw-address", Identifier: "aa:bb:cc:00:00:03", IPAddresses: []string{"192.0.2.12", "192.0.2.13"}},
		{SubnetID: 1, IdentifierType: "hw-address", Identifier: "aa:bb:cc:00:00:03", Hostname: "bad_name"},
		{SubnetID: 1, IdentifierType: "hw-address", Identifier: "aa:bb:cc:00:00:03"},
	} {
		if code, c := e.do(t, "netops", "POST", path, bad, nil); code != 400 || c != "invalid_reservation" {
			t.Errorf("invalid %+v: %d %s", bad, code, c)
		}
	}
	if code, _ := e.do(t, "netops", "POST", path, dhcp.ReservationRequest{SubnetID: 2, IdentifierType: "hw-address", Identifier: "aa:bb:cc:00:00:03", IPAddresses: []string{"198.51.100.5"}}, nil); code != 403 {
		t.Errorf("netops subnet 2: %d", code)
	}

	upd := req
	upd.Hostname, upd.Version = "scanner-2", created.Version
	var updated dhcp.ReservationView
	if code, c := e.do(t, "netops", "PUT", path+"/"+created.ID, upd, &updated); code != 200 || updated.Hostname != "scanner-2" || updated.Version == created.Version {
		t.Fatalf("update: %d %s %+v", code, c, updated)
	}
	if code, c := e.do(t, "netops", "PUT", path+"/"+created.ID, upd, nil); code != 409 || c != "conflict" {
		t.Errorf("stale update: %d %s", code, c)
	}
	moved := upd
	moved.Version, moved.Identifier = updated.Version, "aa:bb:cc:00:00:09"
	if code, c := e.do(t, "netops", "PUT", path+"/"+created.ID, moved, nil); code != 400 || c != "invalid_reservation" {
		t.Errorf("identifier change: %d %s", code, c)
	}
	cfgID := rl.Reservations[0].ID
	if code, c := e.do(t, "admin", "PUT", path+"/"+cfgID, dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "hw-address", Identifier: "aa:bb:cc:00:00:01", Hostname: "x", Version: rl.Reservations[0].Version}, nil); code != 409 || c != "read_only" {
		t.Errorf("update config reservation: %d %s", code, c)
	}
	if code, c := e.do(t, "netops", "DELETE", path+"/"+created.ID+"?version="+created.Version, nil, nil); code != 409 || c != "conflict" {
		t.Errorf("stale delete: %d %s", code, c)
	}
	if code, _ := e.do(t, "netops", "DELETE", path+"/"+created.ID+"?version="+updated.Version, nil, nil); code != 204 {
		t.Errorf("delete: %d", code)
	}
	if code, c := e.do(t, "netops", "DELETE", path+"/"+created.ID+"?version="+updated.Version, nil, nil); code != 404 || c != "not_found" {
		t.Errorf("delete twice: %d %s", code, c)
	}
	if code, c := e.do(t, "netops", "DELETE", path+"/not-an-id?version=x", nil, nil); code != 400 || c != "invalid_request" {
		t.Errorf("bad ID: %d %s", code, c)
	}

	if l := e.entries(t, "dhcp.reservation.create"); len(l) != 2 || l[0].Target != "kea4-a/192.0.2.0/24" {
		t.Errorf("create audit: %+v", l)
	}
	if l := e.entries(t, "dhcp.reservation.update"); len(l) != 1 || l[0].Details["previous"] == nil {
		t.Errorf("update audit: %+v", l)
	}
	if l := e.entries(t, "dhcp.reservation.delete"); len(l) != 1 || l[0].Details["hostname"] != "scanner-2" {
		t.Errorf("delete audit: %+v", l)
	}

	// v6 reservations with prefixes.
	p6 := base + "/kea6/reservations"
	r6 := dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "duid", Identifier: "0003000100112233", IPAddresses: []string{"2001:db8:1::11"}, Prefixes: []string{"2001:db8:8000:200::/56"}}
	var c6 dhcp.ReservationView
	if code, c := e.do(t, "admin", "POST", p6, r6, &c6); code != 201 || c6.Identifier != "00:03:00:01:00:11:22:33" || len(c6.Prefixes) != 1 {
		t.Errorf("v6 create: %d %s %+v", code, c, c6)
	}
}

// Without a host database on the requested server, reservation changes go
// to its HA partner, which shares the host database.
func TestReservationWriteTarget(t *testing.T) {
	e := newAPIEnv(t, func(e *apiEnv) { e.a.Set(func(s *keafake.Settings) { s.HostDatabase = false }) })
	req := dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "hw-address", Identifier: "aa:bb:cc:00:00:05", IPAddresses: []string{"192.0.2.15"}}
	if code, c := e.do(t, "netops", "POST", base+"/kea4-a/reservations", req, nil); code != 201 {
		t.Fatalf("create via partner: %d %s", code, c)
	}
	var rl dhcp.ReservationList
	if e.do(t, "admin", "GET", base+"/kea4-b/reservations", nil, &rl); len(rl.Reservations) != 2 {
		t.Errorf("partner reservations: %+v", rl)
	}
	if l := e.entries(t, "dhcp.reservation.create"); len(l) != 1 || l[0].Details["server"] != "kea4-b" {
		t.Errorf("audit: %+v", l)
	}
	// kea6 has no partner.
	e2 := newAPIEnv(t, func(e *apiEnv) { e.v6.Set(func(s *keafake.Settings) { s.HostDatabase = false }) })
	r6 := dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "duid", Identifier: "00:01:02", IPAddresses: []string{"2001:db8:1::11"}}
	if code, c := e2.do(t, "admin", "POST", base+"/kea6/reservations", r6, nil); code != 409 || c != "unsupported" {
		t.Errorf("no host database: %d %s", code, c)
	}
}

func TestStatusChecks(t *testing.T) {
	e := newAPIEnv(t, nil)
	r := status.New(e.svc.StatusChecks()...).Run(t.Context())
	byName := map[string]status.Component{}
	for _, c := range r.Components {
		byName[c.Name] = c
	}
	if c := byName["kea4-a"]; c.Status != "ok" || c.DetailCode != "dhcp.kea" || c.DetailParams["version"] == "" {
		t.Errorf("kea4-a: %+v", c)
	}
	if c := byName["kea4-b"]; c.Status != "ok" || c.DetailCode != "dhcp.keaHA" || c.DetailParams["ha"] != "hot-standby: hot-standby" {
		t.Errorf("kea4-b (HA): %+v", c)
	}
}

func TestReservationBootFields(t *testing.T) {
	e := newAPIEnv(t, nil)
	path := base + "/kea4-a/reservations"
	str := func(s string) *string { return &s }
	req := dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "hw-address", Identifier: "aa:bb:cc:00:00:07", IPAddresses: []string{"192.0.2.17"},
		NextServer: str(" 192.0.2.5 "), BootFileName: str("grub2/grubx64.efi")}
	var created dhcp.ReservationView
	if code, c := e.do(t, "netops", "POST", path, req, &created); code != 201 || created.NextServer != "192.0.2.5" || created.BootFileName != "grub2/grubx64.efi" {
		t.Fatalf("create: %d %s %+v", code, c, created)
	}
	if l := e.entries(t, "dhcp.reservation.create"); len(l) != 1 || l[0].Details["nextServer"] != "192.0.2.5" || l[0].Details["bootFileName"] != "grub2/grubx64.efi" {
		t.Errorf("audit: %+v", l)
	}
	// Missing fields keep the boot fields.
	upd := dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "hw-address", Identifier: "aa:bb:cc:00:00:07", IPAddresses: []string{"192.0.2.17"},
		Hostname: "pxe", Version: created.Version}
	var updated dhcp.ReservationView
	if code, c := e.do(t, "netops", "PUT", path+"/"+created.ID, upd, &updated); code != 200 || updated.NextServer != "192.0.2.5" || updated.BootFileName != "grub2/grubx64.efi" {
		t.Fatalf("update keeping: %d %s %+v", code, c, updated)
	}
	// Empty fields remove them; an HTTP boot URL is a valid file name.
	upd.Version, upd.NextServer, upd.BootFileName = updated.Version, str(""), str("http://192.0.2.5:8000/httpboot/grub2/grubx64.efi")
	var changed dhcp.ReservationView
	if code, c := e.do(t, "netops", "PUT", path+"/"+created.ID, upd, &changed); code != 200 || changed.NextServer != "" ||
		changed.BootFileName != "http://192.0.2.5:8000/httpboot/grub2/grubx64.efi" {
		t.Fatalf("update changing: %d %s %+v", code, c, changed)
	}
	for _, bad := range []dhcp.ReservationRequest{
		{NextServer: str("pxe.example.com")},
		{NextServer: str("2001:db8::1")},
		{NextServer: str("0.0.0.0")},
		{BootFileName: str("has space.efi")},
		{BootFileName: str(strings.Repeat("a", 129))},
	} {
		bad.SubnetID, bad.IdentifierType, bad.Identifier, bad.IPAddresses = 1, "hw-address", "aa:bb:cc:00:00:08", []string{"192.0.2.18"}
		if code, c := e.do(t, "netops", "POST", path, bad, nil); code != 400 || c != "invalid_reservation" {
			t.Errorf("invalid %+v: %d %s", bad, code, c)
		}
	}
	// DHCPv6 has no boot fields.
	r6 := dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "duid", Identifier: "00:01:02", IPAddresses: []string{"2001:db8:1::11"}, BootFileName: str("x.efi")}
	if code, c := e.do(t, "admin", "POST", base+"/kea6/reservations", r6, nil); code != 400 || c != "invalid_reservation" {
		t.Errorf("v6 boot file: %d %s", code, c)
	}
}

// storedOptions returns the option-data of the reservation for mac in the fake's host
// database.
func storedOptions(t *testing.T, f *keafake.Server, mac string) []any {
	t.Helper()
	for _, h := range f.DatabaseReservations() {
		if h["hw-address"] == mac {
			opts, _ := h["option-data"].([]any)
			return opts
		}
	}
	t.Fatalf("no reservation for %s", mac)
	return nil
}

func TestReservationBootFileOption(t *testing.T) {
	e := newAPIEnv(t, nil)
	path := base + "/kea4-a/reservations"
	str := func(s string) *string { return &s }
	const mac, url = "aa:bb:cc:00:00:09", "http://192.0.2.5:8000/httpboot/host-config/aa-bb-cc-00-00-09/grub2/boot.efi"
	req := dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "hw-address", Identifier: mac, IPAddresses: []string{"192.0.2.19"},
		NextServer: str("192.0.2.5"), BootFileOption: str(" " + url + " ")}
	var created dhcp.ReservationView
	if code, c := e.do(t, "netops", "POST", path, req, &created); code != 201 || created.BootFileOption != url || created.BootFileName != "" {
		t.Fatalf("create: %d %s %+v", code, c, created)
	}
	want := map[string]any{"name": "boot-file-name", "code": float64(67), "space": "dhcp4", "data": url, "always-send": true}
	if opts := storedOptions(t, e.a, mac); len(opts) != 1 || !reflect.DeepEqual(opts[0], want) {
		t.Errorf("stored option-data: %#v", opts)
	}
	if l := e.entries(t, "dhcp.reservation.create"); len(l) != 1 || l[0].Details["bootFileOption"] != url {
		t.Errorf("audit: %+v", l)
	}

	// A missing field keeps option 67.
	upd := dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "hw-address", Identifier: mac, IPAddresses: []string{"192.0.2.19"},
		Hostname: "nb", Version: created.Version}
	var updated dhcp.ReservationView
	if code, c := e.do(t, "netops", "PUT", path+"/"+created.ID, upd, &updated); code != 200 || updated.BootFileOption != url {
		t.Fatalf("update keeping: %d %s %+v", code, c, updated)
	}

	// A new value replaces option 67, other options stay as they are.
	const other = "aa:bb:cc:00:00:0a"
	ntp := map[string]any{"name": "ntp-servers", "code": float64(42), "space": "dhcp4", "data": "192.0.2.123", "always-send": true, "csv-format": true}
	e.a.AddDatabaseReservation(keafake.Host{"subnet-id": 1, "hw-address": other, "ip-address": "192.0.2.20",
		"option-data": []any{ntp, map[string]any{"name": "boot-file-name", "code": 67, "space": "dhcp4", "data": "old.efi"}}})
	var list dhcp.ReservationList
	if code, c := e.do(t, "netops", "GET", path+"?subnet=1", nil, &list); code != 200 {
		t.Fatalf("list: %d %s", code, c)
	}
	var cur dhcp.ReservationView
	for _, r := range list.Reservations {
		if r.Identifier == other {
			cur = r
		}
	}
	if cur.BootFileOption != "old.efi" || cur.Options != 2 {
		t.Fatalf("listed: %+v", cur)
	}
	upd = dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "hw-address", Identifier: other, IPAddresses: []string{"192.0.2.20"},
		Version: cur.Version, BootFileOption: str(url)}
	if code, c := e.do(t, "netops", "PUT", path+"/"+cur.ID, upd, &updated); code != 200 || updated.BootFileOption != url {
		t.Fatalf("update replacing: %d %s %+v", code, c, updated)
	}
	if opts := storedOptions(t, e.a, other); len(opts) != 2 || !reflect.DeepEqual(opts[0], ntp) || !reflect.DeepEqual(opts[1], want) {
		t.Errorf("stored after replacing: %#v", opts)
	}
	// Without the boot file option field, the other option keeps its flags too.
	upd.Version, upd.BootFileOption, upd.Hostname = updated.Version, nil, "other"
	if code, c := e.do(t, "netops", "PUT", path+"/"+cur.ID, upd, &updated); code != 200 {
		t.Fatalf("update keeping options: %d %s", code, c)
	}
	if opts := storedOptions(t, e.a, other); len(opts) != 2 || !reflect.DeepEqual(opts[0], ntp) {
		t.Errorf("stored after keeping: %#v", opts)
	}
	// Empty removes option 67 only.
	upd.Version, upd.BootFileOption = updated.Version, str("")
	var removed dhcp.ReservationView
	if code, c := e.do(t, "netops", "PUT", path+"/"+cur.ID, upd, &removed); code != 200 || removed.BootFileOption != "" || removed.Options != 1 {
		t.Fatalf("update removing: %d %s %+v", code, c, removed)
	}
	if opts := storedOptions(t, e.a, other); len(opts) != 1 || !reflect.DeepEqual(opts[0], ntp) {
		t.Errorf("stored after removing: %#v", opts)
	}

	for _, bad := range []string{"has space.efi", strings.Repeat("a", 256), "ünicode"} {
		r := dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "hw-address", Identifier: "aa:bb:cc:00:00:0b", IPAddresses: []string{"192.0.2.21"},
			BootFileOption: str(bad)}
		if code, c := e.do(t, "netops", "POST", path, r, nil); code != 400 || c != "invalid_reservation" {
			t.Errorf("invalid %q: %d %s", bad, code, c)
		}
	}
	// 255 characters fit an option, though not the file field.
	long := "http://x/" + strings.Repeat("a", 246)
	r := dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "hw-address", Identifier: "aa:bb:cc:00:00:0c", IPAddresses: []string{"192.0.2.22"},
		BootFileOption: str(long)}
	if code, c := e.do(t, "netops", "POST", path, r, nil); code != 201 {
		t.Errorf("255 characters: %d %s", code, c)
	}
	r6 := dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "duid", Identifier: "00:01:03", IPAddresses: []string{"2001:db8:1::12"}, BootFileOption: str("x.efi")}
	if code, c := e.do(t, "admin", "POST", base+"/kea6/reservations", r6, nil); code != 400 || c != "invalid_reservation" {
		t.Errorf("v6 boot file option: %d %s", code, c)
	}
}

func TestSubnetOptions(t *testing.T) {
	e := newAPIEnv(t, nil)
	var subs dhcp.SubnetList
	if code, _ := e.do(t, "viewer", "GET", base+"/kea4-a/subnets", nil, &subs); code != 200 || len(subs.Subnets) != 2 {
		t.Fatalf("subnets: %d %+v", code, subs)
	}
	want := []dhcp.SubnetOption{{Name: "routers", Code: 3, Data: "192.0.2.1"}, {Name: "domain-name-servers", Code: 6, Data: "192.0.2.2, 192.0.2.3"}}
	if !reflect.DeepEqual(subs.Subnets[0].Options, want) || subs.Subnets[1].Options != nil {
		t.Errorf("options: %+v / %+v", subs.Subnets[0].Options, subs.Subnets[1].Options)
	}
}

// TestReservationDuplicateReported covers the Kea bug that reports a new reservation as a
// duplicate although it stores it.
func TestReservationDuplicateReported(t *testing.T) {
	e := newAPIEnv(t, func(e *apiEnv) {
		for _, f := range []*keafake.Server{e.a, e.b} {
			f.Set(func(s *keafake.Settings) { s.ReportDuplicate = true })
		}
	})
	e.svc.SetDuplicateWait(time.Millisecond)
	path := base + "/kea4-a/reservations"
	req := dhcp.ReservationRequest{SubnetID: 1, IdentifierType: "hw-address", Identifier: "aa:bb:cc:00:00:21", IPAddresses: []string{"192.0.2.21"}, Hostname: "dup"}
	var created dhcp.ReservationView
	if code, c := e.do(t, "netops", "POST", path, req, &created); code != 201 || created.Hostname != "dup" {
		t.Fatalf("stored despite the duplicate report: %d %s %+v", code, c, created)
	}
	if l := e.entries(t, "dhcp.reservation.create"); len(l) != 1 || l[0].Result != audit.ResultSuccess || l[0].Details["duplicateReported"] != true {
		t.Errorf("audit: %+v", l)
	}
	// A real duplicate (another address for the identifier) stays an error.
	req.IPAddresses = []string{"192.0.2.22"}
	if code, c := e.do(t, "netops", "POST", path, req, nil); code != 422 || c != "rejected" {
		t.Errorf("real duplicate: %d %s", code, c)
	}
	// The same reservation again is stored as requested.
	req.IPAddresses = []string{"192.0.2.21"}
	if code, c := e.do(t, "netops", "POST", path, req, nil); code != 201 {
		t.Errorf("same reservation again: %d %s", code, c)
	}
}
