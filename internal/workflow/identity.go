// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/joernott/dcdash/internal/apitoken"
	"github.com/joernott/dcdash/internal/audit"
	"github.com/joernott/dcdash/internal/ldapauth"
	"github.com/joernott/dcdash/internal/rbac"
	"github.com/joernott/dcdash/internal/session"
)

// identityTTL is how long the roles of a starter are used before the directory is asked
// again (ADR 0011, "Identity").
const identityTTL = 5 * time.Minute

// Directory looks up a user with its groups with the service account (ldapauth.Client).
type Directory interface {
	LookupUser(ctx context.Context, username string) (*ldapauth.User, error)
}

// DirectoryIdentity resolves the subject of a starter with the current groups from the
// directory and the configured roles. The break-glass account keeps root.
type DirectoryIdentity struct {
	dir   Directory
	roles *rbac.Resolver
	now   func() time.Time

	// tokenValid checks that the API token of a token's instance is still valid (task 27.3);
	// nil refuses such instances.
	tokenValid func(ctx context.Context, name string) error

	mu    sync.Mutex
	cache map[string]cachedSubject
}

// WithTokens lets instances started by API tokens run while their token is valid.
func (d *DirectoryIdentity) WithTokens(valid func(ctx context.Context, name string) error) *DirectoryIdentity {
	d.tokenValid = valid
	return d
}

type cachedSubject struct {
	subject *rbac.Subject
	at      time.Time
}

// NewDirectoryIdentity returns the identity; dir is nil without LDAP.
func NewDirectoryIdentity(dir Directory, roles *rbac.Resolver) *DirectoryIdentity {
	if d, ok := dir.(*ldapauth.Client); ok && d == nil {
		dir = nil
	}
	return &DirectoryIdentity{dir: dir, roles: roles, now: time.Now, cache: map[string]cachedSubject{}}
}

// Subject implements Identity.
func (d *DirectoryIdentity) Subject(ctx context.Context, s Starter) (*rbac.Subject, error) {
	if s.Source == session.SourceLocal {
		return d.roles.Resolve(s.Username, nil, true), nil
	}
	if s.Source == audit.SourceToken {
		name, _ := strings.CutPrefix(s.Username, "token:")
		if d.tokenValid == nil {
			return nil, errors.New("API tokens aren't available")
		}
		switch err := d.tokenValid(ctx, name); {
		case errors.Is(err, apitoken.ErrNotFound):
			return nil, fmt.Errorf("the API token %s doesn't exist any more", name)
		case errors.Is(err, apitoken.ErrInvalid):
			return nil, err
		case err != nil:
			// The database failed: wait and try again.
			return nil, fmt.Errorf("%w: %w", ErrIdentityUnavailable, err)
		}
	}
	if s.Unattended() {
		// A trigger's or a token's instance has the permissions of its role as configured
		// now.
		role, ok := d.roles.Role(s.Role)
		if !ok || s.Role == rbac.RootRole {
			return nil, fmt.Errorf("the role %q isn't configured", s.Role)
		}
		return &rbac.Subject{Username: s.Username, Roles: []string{role.Name}, Permissions: role.Permissions}, nil
	}
	if s.Source != session.SourceLDAP {
		return nil, fmt.Errorf("instances of %s users can't run actions", s.Source)
	}
	d.mu.Lock()
	c, ok := d.cache[s.Username]
	d.mu.Unlock()
	if ok && d.now().Sub(c.at) < identityTTL {
		return c.subject, nil
	}
	if d.dir == nil {
		return nil, errors.New("LDAP isn't configured")
	}
	u, err := d.dir.LookupUser(ctx, s.Username)
	switch {
	case errors.Is(err, ldapauth.ErrInvalidCredentials):
		return nil, fmt.Errorf("the user %s doesn't exist any more or is disabled", s.Username)
	case err != nil:
		return nil, fmt.Errorf("%w: %w", ErrIdentityUnavailable, err)
	}
	groups := make([]string, 0, len(u.Groups))
	for _, g := range u.Groups {
		groups = append(groups, g.DN)
	}
	subj := d.roles.Resolve(s.Username, groups, false)
	d.mu.Lock()
	d.cache[s.Username] = cachedSubject{subject: subj, at: d.now()}
	d.mu.Unlock()
	return subj, nil
}
