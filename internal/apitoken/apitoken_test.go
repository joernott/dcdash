// SPDX-License-Identifier: GPL-3.0-or-later

package apitoken

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/joernott/dcdash/internal/store"
)

func newStore(t *testing.T) (*Store, *time.Time) {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	s := NewStore(st.DB())
	s.now = func() time.Time { return now }
	return s, &now
}

func TestValidate(t *testing.T) {
	ok := New{Name: "ci", Role: "ops", Workflows: []string{"w"}, Lifetime: DefaultLifetime}
	if err := ok.Validate([]string{"ops"}); err != nil {
		t.Errorf("valid: %v", err)
	}
	bad := New{Name: "Bad Name", Role: "root", Lifetime: 400 * 24 * time.Hour}
	err := bad.Validate([]string{"ops"})
	for _, want := range []string{"name:", `role: "root" isn't a configured role`, "workflows: at least one", "lifetime:"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}

func TestStore(t *testing.T) {
	s, now := newStore(t)
	ctx := context.Background()
	tok, secret, err := s.Create(ctx, New{Name: "ci", Role: "ops", Workflows: []string{"dns", "dhcp"}, Lifetime: 24 * time.Hour, CreatedBy: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(secret, "dcd_"+tok.ID+"_") || len(secret) < 50 || tok.Actor() != "token:ci" || !tok.Allows("dhcp") || tok.Allows("x") {
		t.Fatalf("token %+v %s", tok, secret)
	}
	if _, _, err := s.Create(ctx, New{Name: "ci", Role: "ops", Workflows: []string{"dns"}, Lifetime: time.Hour}); !errors.Is(err, ErrExists) {
		t.Errorf("duplicate: %v", err)
	}

	got, err := s.Verify(ctx, secret)
	if err != nil || got.Name != "ci" || !got.LastUsed.Equal(*now) {
		t.Fatalf("verify: %+v %v", got, err)
	}
	for _, bad := range []string{"", "dcd_", "dcd_" + tok.ID, "dcd_" + tok.ID + "_wrong", "xyz_" + tok.ID + "_x", "dcd_0000_" + strings.Repeat("a", 43),
		strings.Replace(secret, "dcd_", "", 1)} {
		if _, err := s.Verify(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	l, err := s.List(ctx)
	if err != nil || len(l) != 1 || l[0].CreatedBy != "admin" || !l[0].LastUsed.Equal(*now) || len(l[0].Workflows) != 2 {
		t.Errorf("list %+v %v", l, err)
	}
	if err := s.Check(ctx, "ci"); err != nil {
		t.Errorf("check: %v", err)
	}

	// Expired after its lifetime.
	*now = now.Add(24 * time.Hour)
	if got, err := s.Verify(ctx, secret); !errors.Is(err, ErrInvalid) || got.Name != "ci" {
		t.Errorf("expired: %+v %v", got, err)
	}
	if err := s.Check(ctx, "ci"); err == nil {
		t.Error("check of an expired token")
	}

	// Revoked by name or ID; revoking again is no error.
	tok2, secret2, _ := s.Create(ctx, New{Name: "ci2", Role: "ops", Workflows: []string{"dns"}, Lifetime: time.Hour})
	if r, err := s.Revoke(ctx, "ci2"); err != nil || r.Revoked.IsZero() {
		t.Errorf("revoke: %+v %v", r, err)
	}
	if _, err := s.Revoke(ctx, tok2.ID); err != nil {
		t.Errorf("revoke again: %v", err)
	}
	if _, err := s.Verify(ctx, secret2); !errors.Is(err, ErrInvalid) {
		t.Errorf("revoked: %v", err)
	}
	if _, err := s.Revoke(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
	if err := s.Check(ctx, "nope"); err == nil {
		t.Error("check of an unknown token")
	}
}
