// SPDX-License-Identifier: GPL-3.0-or-later

// Package apitoken keeps the API tokens that start workflows without a session (task 27.3,
// ADR 0011 W9) and, with api, use the REST API (task 29.1). A token is "dcd_<id>_<secret>";
// dcdash stores the SHA-256 of the secret. A token is bound to a role, whose permissions its
// requests and the instances it starts have, to the workflows it may start with
// POST /api/v1/workflows/{name}/start, and may be allowed the whole REST API.
package apitoken

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Limits of tokens.
const (
	DefaultLifetime = 90 * 24 * time.Hour
	MaxLifetime     = 366 * 24 * time.Hour
	prefix          = "dcd_"
	// lastUsedPrecision is how often the last use of a token is written.
	lastUsedPrecision = time.Minute
)

// Errors of the store.
var (
	ErrInvalid  = errors.New("invalid API token")
	ErrNotFound = errors.New("API token not found")
	ErrExists   = errors.New("an API token with this name exists")
)

// namePattern is the pattern of token names (as role names).
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// Token is an API token without its secret.
type Token struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Role      string   `json:"role"`
	Workflows []string `json:"workflows"`
	// API allows the token every request under /api/v1 with the permissions of its role.
	API       bool      `json:"api"`
	Created   time.Time `json:"created"`
	CreatedBy string    `json:"createdBy"`
	Expires   time.Time `json:"expires"`
	Revoked   time.Time `json:"revoked,omitzero"`
	LastUsed  time.Time `json:"lastUsed,omitzero"`
}

// Valid reports whether the token may be used at now.
func (t Token) Valid(now time.Time) bool { return t.Revoked.IsZero() && now.Before(t.Expires) }

// Actor is the starter name of the instances the token starts.
func (t Token) Actor() string { return "token:" + t.Name }

// Allows reports whether the token may start the workflow.
func (t Token) Allows(workflow string) bool {
	for _, w := range t.Workflows {
		if w == workflow {
			return true
		}
	}
	return false
}

// Store keeps the tokens in the database.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// NewStore returns the store of the tokens.
func NewStore(db *sql.DB) *Store { return &Store{db: db, now: time.Now} }

// New describes a token to create.
type New struct {
	Name      string
	Role      string
	Workflows []string
	API       bool
	Lifetime  time.Duration
	CreatedBy string
}

// Validate checks a new token; roles are the roles it may be bound to.
func (n New) Validate(roles []string) error {
	var problems []string
	if !namePattern.MatchString(n.Name) {
		problems = append(problems, "name: lower-case letters, digits, '-' and '_' (at most 64)")
	}
	if !contains(roles, n.Role) {
		problems = append(problems, fmt.Sprintf("role: %q isn't a configured role (root can't be used)", n.Role))
	}
	if len(n.Workflows) == 0 && !n.API {
		problems = append(problems, "workflows: at least one, unless the token may use the API")
	}
	if n.Lifetime <= 0 || n.Lifetime > MaxLifetime {
		problems = append(problems, fmt.Sprintf("lifetime: between one second and %d days", int(MaxLifetime.Hours()/24)))
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// Create stores a new token and returns it with its secret, which isn't kept.
func (s *Store) Create(ctx context.Context, n New) (Token, string, error) {
	idBytes := make([]byte, 8)
	secret := make([]byte, 32)
	if _, err := rand.Read(idBytes); err != nil {
		return Token{}, "", err
	}
	if _, err := rand.Read(secret); err != nil {
		return Token{}, "", err
	}
	now := s.now().UTC().Truncate(time.Second)
	t := Token{ID: hex.EncodeToString(idBytes), Name: n.Name, Role: n.Role, Workflows: append([]string{}, n.Workflows...),
		API: n.API, Created: now, CreatedBy: n.CreatedBy, Expires: now.Add(n.Lifetime)}
	plain := base64.RawURLEncoding.EncodeToString(secret)
	wf, _ := json.Marshal(t.Workflows)
	_, err := s.db.ExecContext(ctx, `INSERT INTO api_tokens (id, name, role, workflows, api, hash, created, created_by, expires)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, t.ID, t.Name, t.Role, string(wf), t.API, hash(plain), now.Unix(), t.CreatedBy,
		t.Expires.Unix())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Token{}, "", ErrExists
		}
		return Token{}, "", err
	}
	return t, prefix + t.ID + "_" + plain, nil
}

func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

const columns = `id, name, role, workflows, api, created, created_by, expires, revoked, last_used`

func scan(row interface{ Scan(...any) error }) (Token, error) {
	var (
		t                                   Token
		wf                                  string
		created, expires, revoked, lastUsed int64
	)
	if err := row.Scan(&t.ID, &t.Name, &t.Role, &wf, &t.API, &created, &t.CreatedBy, &expires, &revoked, &lastUsed); err != nil {
		return Token{}, err
	}
	if err := json.Unmarshal([]byte(wf), &t.Workflows); err != nil {
		return Token{}, err
	}
	t.Created, t.Expires = time.Unix(created, 0).UTC(), time.Unix(expires, 0).UTC()
	if revoked != 0 {
		t.Revoked = time.Unix(revoked, 0).UTC()
	}
	if lastUsed != 0 {
		t.LastUsed = time.Unix(lastUsed, 0).UTC()
	}
	return t, nil
}

// List returns all tokens, the newest first.
func (s *Store) List(ctx context.Context) ([]Token, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM api_tokens ORDER BY created DESC, name`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Token{}
	for rows.Next() {
		t, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Get returns a token by its ID or its name.
func (s *Store) Get(ctx context.Context, idOrName string) (Token, error) {
	t, err := scan(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM api_tokens WHERE id = ? OR name = ?`, idOrName, idOrName))
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, ErrNotFound
	}
	return t, err
}

// Revoke revokes a token by its ID or name; revoking it again is no error.
func (s *Store) Revoke(ctx context.Context, idOrName string) (Token, error) {
	t, err := s.Get(ctx, idOrName)
	if err != nil {
		return Token{}, err
	}
	if t.Revoked.IsZero() {
		t.Revoked = s.now().UTC().Truncate(time.Second)
		if _, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET revoked = ? WHERE id = ?`, t.Revoked.Unix(), t.ID); err != nil {
			return Token{}, err
		}
	}
	return t, nil
}

// Verify returns the token of a bearer value if it is valid (not revoked or expired), and
// records its use. Any problem is ErrInvalid, with the token if it was found.
func (s *Store) Verify(ctx context.Context, bearer string) (Token, error) {
	rest, ok := strings.CutPrefix(bearer, prefix)
	if !ok {
		return Token{}, ErrInvalid
	}
	id, secret, ok := strings.Cut(rest, "_")
	if !ok || id == "" || secret == "" {
		return Token{}, ErrInvalid
	}
	var stored string
	row := s.db.QueryRowContext(ctx, `SELECT `+columns+`, hash FROM api_tokens WHERE id = ?`, id)
	var (
		t                                   Token
		wf                                  string
		created, expires, revoked, lastUsed int64
	)
	if err := row.Scan(&t.ID, &t.Name, &t.Role, &wf, &t.API, &created, &t.CreatedBy, &expires, &revoked, &lastUsed, &stored); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Token{}, ErrInvalid
		}
		return Token{}, err
	}
	_ = json.Unmarshal([]byte(wf), &t.Workflows)
	t.Created, t.Expires = time.Unix(created, 0).UTC(), time.Unix(expires, 0).UTC()
	if revoked != 0 {
		t.Revoked = time.Unix(revoked, 0).UTC()
	}
	if subtle.ConstantTimeCompare([]byte(hash(secret)), []byte(stored)) != 1 {
		return Token{}, ErrInvalid
	}
	now := s.now()
	if !t.Valid(now) {
		return t, ErrInvalid
	}
	t.LastUsed = now.UTC().Truncate(time.Second)
	// Scripts using the API send many requests: the last use is written at most once a
	// minute.
	if t.LastUsed.Unix()-lastUsed < int64(lastUsedPrecision.Seconds()) {
		t.LastUsed = time.Unix(lastUsed, 0).UTC()
		return t, nil
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE api_tokens SET last_used = ? WHERE id = ?`, t.LastUsed.Unix(), t.ID); err != nil {
		return Token{}, err
	}
	return t, nil
}

// Check returns an error unless the token with the name is valid now: instances that a
// revoked or expired token started stop at their next action.
func (s *Store) Check(ctx context.Context, name string) error {
	t, err := s.Get(ctx, name)
	if err != nil {
		return err
	}
	if !t.Valid(s.now()) {
		return fmt.Errorf("%w: the API token %s was revoked or has expired", ErrInvalid, name)
	}
	return nil
}
