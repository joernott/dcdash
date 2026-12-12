// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/joernott/dcdash/internal/apitoken"
	"github.com/joernott/dcdash/internal/ldapauth"
	"github.com/joernott/dcdash/internal/rbac"
)

type fakeDirectory struct {
	users   map[string][]string
	err     error
	lookups int
}

func (f *fakeDirectory) LookupUser(_ context.Context, username string) (*ldapauth.User, error) {
	f.lookups++
	if f.err != nil {
		return nil, f.err
	}
	groups, ok := f.users[username]
	if !ok {
		return nil, ldapauth.ErrInvalidCredentials
	}
	u := &ldapauth.User{Username: username}
	for _, g := range groups {
		u.Groups = append(u.Groups, ldapauth.Group{DN: g})
	}
	return u, nil
}

func TestDirectoryIdentity(t *testing.T) {
	ctx := context.Background()
	dir := &fakeDirectory{users: map[string][]string{"alice": {"cn=dns-admins,ou=groups,dc=example,dc=org"}}}
	set, _ := rbac.ParseSet([]string{"dns:*:*:write"})
	id := NewDirectoryIdentity(dir, rbac.NewResolver("", []rbac.Role{{Name: "dns", Groups: []string{"dns-admins"}, Permissions: set}}))
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	id.now = func() time.Time { return now }

	s, err := id.Subject(ctx, Starter{Username: "alice", Source: "ldap"})
	if err != nil || !s.Can(rbac.P("dns", "cf", "zone/x", rbac.ActionWrite)) {
		t.Fatalf("%+v %v", s, err)
	}
	// Cached for 5 minutes, then asked again.
	_, _ = id.Subject(ctx, Starter{Username: "alice", Source: "ldap"})
	if dir.lookups != 1 {
		t.Errorf("%d lookups", dir.lookups)
	}
	now = now.Add(identityTTL)
	dir.users["alice"] = nil // the user lost the group
	if s, _ := id.Subject(ctx, Starter{Username: "alice", Source: "ldap"}); dir.lookups != 2 || s.Can(rbac.P("dns", "cf", "zone/x", rbac.ActionWrite)) {
		t.Errorf("after the TTL: %d %+v", dir.lookups, s)
	}

	if _, err := id.Subject(ctx, Starter{Username: "gone", Source: "ldap"}); err == nil || errors.Is(err, ErrIdentityUnavailable) {
		t.Errorf("unknown user: %v", err)
	}
	dir.err = ldapauth.ErrUnavailable
	if _, err := id.Subject(ctx, Starter{Username: "bob", Source: "ldap"}); !errors.Is(err, ErrIdentityUnavailable) {
		t.Errorf("unavailable: %v", err)
	}
	if s, err := id.Subject(ctx, Starter{Username: "admin", Source: "local"}); err != nil || !s.IsRoot() {
		t.Errorf("break-glass: %+v %v", s, err)
	}
	if _, err := id.Subject(ctx, Starter{Username: "x", Source: "system"}); err == nil {
		t.Error("system starter")
	}
	// A trigger's instance runs as the role of run_as (task 27.1), as configured now.
	s, err = id.Subject(ctx, Starter{Username: "workflow:w", Source: "system", Role: "dns"})
	if err != nil || s.Username != "workflow:w" || !s.Can(rbac.P("dns", "cf", "zone/x", rbac.ActionWrite)) || s.IsRoot() {
		t.Errorf("run_as: %+v %v", s, err)
	}
	for _, role := range []string{"root", "gone"} {
		if _, err := id.Subject(ctx, Starter{Username: "workflow:w", Source: "system", Role: role}); err == nil {
			t.Errorf("run_as %s", role)
		}
	}
	// A token's instance runs as the token's role while the token is valid (task 27.3).
	tok := Starter{Username: "token:ci", Source: "token", Role: "dns", Trigger: TriggerAPI}
	if _, err := id.Subject(ctx, tok); err == nil {
		t.Error("token without a token store")
	}
	revoked := fmt.Errorf("%w: the API token old was revoked", apitoken.ErrInvalid)
	var asked string
	id.WithTokens(func(_ context.Context, name string) error {
		switch asked = name; name {
		case "old":
			return revoked
		case "gone":
			return apitoken.ErrNotFound
		case "db":
			return errors.New("database is locked")
		}
		return nil
	})
	if s, err := id.Subject(ctx, tok); err != nil || asked != "ci" || !s.Can(rbac.P("dns", "cf", "zone/x", rbac.ActionWrite)) {
		t.Errorf("token: %+v %v %q", s, err, asked)
	}
	if _, err := id.Subject(ctx, Starter{Username: "token:old", Source: "token", Role: "dns"}); !errors.Is(err, revoked) {
		t.Errorf("revoked token: %v", err)
	}
	if _, err := id.Subject(ctx, Starter{Username: "token:gone", Source: "token", Role: "dns"}); err == nil || errors.Is(err, ErrIdentityUnavailable) {
		t.Errorf("deleted token: %v", err)
	}
	if _, err := id.Subject(ctx, Starter{Username: "token:db", Source: "token", Role: "dns"}); !errors.Is(err, ErrIdentityUnavailable) {
		t.Errorf("database error: %v", err)
	}
	var none *ldapauth.Client
	if _, err := NewDirectoryIdentity(none, rbac.NewResolver("", nil)).Subject(ctx, Starter{Username: "a", Source: "ldap"}); err == nil {
		t.Error("no LDAP")
	}
}
