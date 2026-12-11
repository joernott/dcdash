// SPDX-License-Identifier: GPL-3.0-or-later

package workflow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// SQLStore keeps the instances in the dcdash database (migration 0007_workflows.sql).
type SQLStore struct {
	db  *sql.DB
	now func() time.Time
}

// NewSQLStore returns the store on the dcdash database.
func NewSQLStore(db *sql.DB) *SQLStore { return &SQLStore{db: db, now: time.Now} }

func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMillis(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms).UTC()
}

func toJSON(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

// PutDefinition implements Store.
func (s *SQLStore) PutDefinition(ctx context.Context, name, hash string, content []byte) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO workflow_definitions (hash, name, content, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (hash) DO NOTHING`, hash, name, content, s.now().UnixMilli())
	return err
}

// Definition implements Store.
func (s *SQLStore) Definition(ctx context.Context, hash string) (string, []byte, error) {
	var (
		name    string
		content []byte
	)
	err := s.db.QueryRowContext(ctx, `SELECT name, content FROM workflow_definitions WHERE hash = ?`, hash).Scan(&name, &content)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNotFound
	}
	return name, content, err
}

// Commit implements Store: the instance, its tokens and the new history in one transaction.
func (s *SQLStore) Commit(ctx context.Context, c Commit) error {
	i := c.Instance
	vals := []any{}
	for _, v := range []any{i.Starter, orEmpty(i.Input), orEmpty(i.Vars), orEmpty(i.Context), nonNilCompletions(c.Completions)} {
		j, err := toJSON(v)
		if err != nil {
			return err
		}
		vals = append(vals, j)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `INSERT INTO workflow_instances (id, workflow, version, parent, parent_token, state, starter,
		starter_info, input, vars, context, completions, steps, started, deadline, ended)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET state = excluded.state, vars = excluded.vars, completions = excluded.completions,
		steps = excluded.steps, deadline = excluded.deadline, ended = excluded.ended`,
		i.ID, i.Workflow, i.Version, i.Parent, i.ParentToken, i.State, i.Starter.Username, vals[0], vals[1], vals[2], vals[3],
		vals[4], i.Steps, millis(i.Started), millis(i.Deadline), millis(i.Ended))
	if err != nil {
		return fmt.Errorf("instance: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM workflow_tokens WHERE instance_id = ?`, i.ID); err != nil {
		return fmt.Errorf("tokens: %w", err)
	}
	for pos, t := range c.Tokens {
		data, err := toJSON(t)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO workflow_tokens (id, instance_id, position, state, data) VALUES (?, ?, ?, ?, ?)`,
			t.ID, i.ID, pos, t.State, data); err != nil {
			return fmt.Errorf("token: %w", err)
		}
	}
	for _, h := range c.History {
		if _, err := tx.ExecContext(ctx, `INSERT INTO workflow_history (instance_id, time, token, element, event, code, message)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, i.ID, millis(h.Time), h.Token, h.Element, h.Event, h.Code, h.Message); err != nil {
			return fmt.Errorf("history: %w", err)
		}
	}
	return tx.Commit()
}

func nonNilCompletions(c []Completion) []Completion {
	if c == nil {
		return []Completion{}
	}
	return c
}

const instanceColumns = `id, workflow, version, parent, parent_token, state, starter_info, input, vars, context, completions,
	steps, started, deadline, ended`

type scanner interface{ Scan(dest ...any) error }

func scanInstance(row scanner) (Instance, []Completion, error) {
	var (
		i                                    Instance
		starter, input, vars, ctxVars, compl string
		started, deadline, ended             int64
		completions                          []Completion
	)
	if err := row.Scan(&i.ID, &i.Workflow, &i.Version, &i.Parent, &i.ParentToken, &i.State, &starter, &input, &vars, &ctxVars,
		&compl, &i.Steps, &started, &deadline, &ended); err != nil {
		return i, nil, err
	}
	for _, f := range []struct {
		src string
		dst any
	}{{starter, &i.Starter}, {input, &i.Input}, {vars, &i.Vars}, {ctxVars, &i.Context}, {compl, &completions}} {
		if err := json.Unmarshal([]byte(f.src), f.dst); err != nil {
			return i, nil, fmt.Errorf("instance %s: %w", i.ID, err)
		}
	}
	// JSON numbers come back as float64; the engine uses int for whole numbers.
	for _, m := range []*map[string]any{&i.Input, &i.Vars, &i.Context} {
		if v, err := normalize(*m); err == nil {
			*m, _ = v.(map[string]any)
		}
	}
	for k := range completions {
		completions[k].Output, _ = normalize(completions[k].Output)
		if v, err := normalize(completions[k].Input); err == nil {
			completions[k].Input, _ = v.(map[string]any)
		}
	}
	i.Started, i.Deadline, i.Ended = fromMillis(started), fromMillis(deadline), fromMillis(ended)
	return i, completions, nil
}

func (s *SQLStore) tokens(ctx context.Context, id string) ([]Token, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM workflow_tokens WHERE instance_id = ? ORDER BY position`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var t Token
		if err := json.Unmarshal([]byte(data), &t); err != nil {
			return nil, fmt.Errorf("token of %s: %w", id, err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *SQLStore) snapshots(ctx context.Context, query string, args ...any) ([]Snapshot, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var out []Snapshot
	for rows.Next() {
		i, c, err := scanInstance(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, Snapshot{Instance: i, Completions: c})
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for k := range out {
		if out[k].Tokens, err = s.tokens(ctx, out[k].Instance.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Active implements Store.
func (s *SQLStore) Active(ctx context.Context) ([]Snapshot, error) {
	return s.snapshots(ctx, `SELECT `+instanceColumns+` FROM workflow_instances WHERE ended = 0 ORDER BY started`)
}

// Get implements Store.
func (s *SQLStore) Get(ctx context.Context, id string) (Snapshot, error) {
	out, err := s.snapshots(ctx, `SELECT `+instanceColumns+` FROM workflow_instances WHERE id = ?`, id)
	if err != nil {
		return Snapshot{}, err
	}
	if len(out) == 0 {
		return Snapshot{}, ErrNotFound
	}
	return out[0], nil
}

// List implements Store: the newest instances first.
func (s *SQLStore) List(ctx context.Context, f Filter) ([]Instance, error) {
	var (
		where []string
		args  []any
	)
	if f.Workflow != "" {
		where, args = append(where, "workflow = ?"), append(args, f.Workflow)
	}
	if f.Starter != "" {
		where, args = append(where, "starter = ?"), append(args, f.Starter)
	}
	if f.Active {
		where = append(where, "ended = 0")
	}
	q := `SELECT ` + instanceColumns + ` FROM workflow_instances`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ") // #nosec G202 -- fixed conditions only; values are parameters
	}
	q += " ORDER BY started DESC, id"
	if f.Limit > 0 {
		q += " LIMIT ?"
		args = append(args, f.Limit)
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Instance{}
	for rows.Next() {
		i, _, err := scanInstance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// History implements Store.
func (s *SQLStore) History(ctx context.Context, id string) ([]HistoryEntry, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM workflow_instances WHERE id = ?`, id).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrNotFound
	}
	rows, err := s.db.QueryContext(ctx, `SELECT time, token, element, event, code, message FROM workflow_history
		WHERE instance_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HistoryEntry{}
	for rows.Next() {
		var (
			h  HistoryEntry
			ms int64
		)
		if err := rows.Scan(&ms, &h.Token, &h.Element, &h.Event, &h.Code, &h.Message); err != nil {
			return nil, err
		}
		h.Time = fromMillis(ms)
		out = append(out, h)
	}
	return out, rows.Err()
}

// Prune implements Store. Definition versions no instance uses any more are deleted too.
func (s *SQLStore) Prune(ctx context.Context, before time.Time) (int, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM workflow_instances WHERE ended > 0 AND ended < ?`, before.UnixMilli())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM workflow_definitions WHERE created_at < ? AND hash NOT IN
		(SELECT version FROM workflow_instances)`, before.UnixMilli()); err != nil {
		return int(n), err
	}
	return int(n), nil
}
