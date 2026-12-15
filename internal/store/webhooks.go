package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

// HookToken is a token that starts runs with POST /hooks/<token>. Only the SHA-256 hash of
// the token is kept, which the caller makes: the store never sees a token.
type HookToken struct {
	ID         string
	Name       string
	Hash       string   // hex SHA-256 of the token
	Prefix     string   // the token's first characters, to tell tokens apart on the page
	Gorunfiles []string // the stored Gorunfiles it may run; empty means any
	Servers    []string // the servers it may run on; empty means any
	Target     string   // what it runs: "", "task:a,b", "bundle:name" or "schedule:name"
	CreatedBy  string
	CreatedAt  time.Time
	LastUsedAt time.Time
}

// HookCall is one call to POST /hooks/<token> with a known token.
type HookCall struct {
	ID        string
	TokenID   string
	TokenName string // kept, so the call still reads after the token is revoked
	CalledAt  time.Time
	Client    string
	Status    int    // the HTTP status gorun answered with
	RunID     string // the run it started, or ""
	Message   string
}

// Webhook is a URL gorun posts to when runs start, fail, finish or change something.
type Webhook struct {
	ID         string
	Name       string
	URL        string
	Format     string   // json, slack or discord
	Events     []string // started, finished, failed, changed
	Secret     string   // signs the body with HMAC-SHA256; it must be kept to sign, so it isn't hashed
	BaseURL    string   // the web UI's address, for links to runs
	CreatedBy  string
	CreatedAt  time.Time
	LastAt     time.Time // the last delivery, or zero
	LastStatus int       // its HTTP status, or 0 when it didn't get an answer
	LastError  string
}

// newID is a random id for a row.
func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// AddHookToken keeps a new token, and returns its id.
func (s *Store) AddHookToken(ctx context.Context, t HookToken) (string, error) {
	if t.ID == "" {
		t.ID = newID()
	}
	return t.ID, s.exec(ctx, `INSERT INTO hook_tokens (id, name, token_hash, prefix, gorunfiles, servers, target, created_by, created_at, last_used_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.Name, t.Hash, t.Prefix, toJSON(nonNil(t.Gorunfiles)), toJSON(nonNil(t.Servers)), t.Target, t.CreatedBy, timeText(t.CreatedAt), timeText(t.LastUsedAt))
}

const hookTokenCols = `id, name, token_hash, prefix, gorunfiles, servers, target, created_by, created_at, last_used_at`

// HookTokens lists the tokens, newest first.
func (s *Store) HookTokens(ctx context.Context) ([]HookToken, error) {
	rows, err := s.query(ctx, `SELECT `+hookTokenCols+` FROM hook_tokens ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []HookToken
	for rows.Next() {
		t, err := scanHookToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// HookTokenByHash returns the token with that hash, and false when there is none.
func (s *Store) HookTokenByHash(ctx context.Context, hash string) (HookToken, bool, error) {
	t, err := scanHookToken(s.queryRow(ctx, `SELECT `+hookTokenCols+` FROM hook_tokens WHERE token_hash = ?`, hash))
	if errors.Is(err, sql.ErrNoRows) {
		return HookToken{}, false, nil
	}
	return t, err == nil, err
}

func scanHookToken(row interface{ Scan(...any) error }) (HookToken, error) {
	var t HookToken
	var gorunfiles, servers sql.NullString
	var created, used string
	if err := row.Scan(&t.ID, &t.Name, &t.Hash, &t.Prefix, &gorunfiles, &servers, &t.Target, &t.CreatedBy, &created, &used); err != nil {
		return HookToken{}, err
	}
	fromJSON(gorunfiles, &t.Gorunfiles)
	fromJSON(servers, &t.Servers)
	t.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	t.LastUsedAt, _ = time.Parse(time.RFC3339Nano, used)
	return t, nil
}

// TouchHookToken notes when a token was last used.
func (s *Store) TouchHookToken(ctx context.Context, id string, at time.Time) error {
	return s.exec(ctx, `UPDATE hook_tokens SET last_used_at = ? WHERE id = ?`, timeText(at), id)
}

// DeleteHookToken revokes a token. Its calls stay in the call log.
func (s *Store) DeleteHookToken(ctx context.Context, id string) error {
	return s.exec(ctx, `DELETE FROM hook_tokens WHERE id = ?`, id)
}

// AddHookCall records one call a token made.
func (s *Store) AddHookCall(ctx context.Context, c HookCall) error {
	if c.ID == "" {
		c.ID = newID()
	}
	return s.exec(ctx, `INSERT INTO hook_calls (id, token_id, token_name, called_at, client, status, run_id, message) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.TokenID, c.TokenName, timeText(c.CalledAt), c.Client, c.Status, c.RunID, c.Message)
}

// HookCalls lists the latest calls, newest first, at most limit of them.
func (s *Store) HookCalls(ctx context.Context, limit int) ([]HookCall, error) {
	rows, err := s.query(ctx, `SELECT id, token_id, token_name, called_at, client, status, run_id, message FROM hook_calls ORDER BY called_at DESC, id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []HookCall
	for rows.Next() {
		var c HookCall
		var at string
		if err := rows.Scan(&c.ID, &c.TokenID, &c.TokenName, &at, &c.Client, &c.Status, &c.RunID, &c.Message); err != nil {
			return nil, err
		}
		c.CalledAt, _ = time.Parse(time.RFC3339Nano, at)
		out = append(out, c)
	}
	return out, rows.Err()
}

// AddWebhook keeps a new outbound webhook, and returns its id.
func (s *Store) AddWebhook(ctx context.Context, h Webhook) (string, error) {
	if h.ID == "" {
		h.ID = newID()
	}
	return h.ID, s.exec(ctx, `INSERT INTO webhooks (id, name, url, format, events, secret, base_url, created_by, created_at, last_at, last_status, last_error)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		h.ID, h.Name, h.URL, h.Format, toJSON(nonNil(h.Events)), h.Secret, h.BaseURL, h.CreatedBy, timeText(h.CreatedAt), timeText(h.LastAt), h.LastStatus, h.LastError)
}

// Webhooks lists the outbound webhooks by name.
func (s *Store) Webhooks(ctx context.Context) ([]Webhook, error) {
	rows, err := s.query(ctx, `SELECT id, name, url, format, events, secret, base_url, created_by, created_at, last_at, last_status, last_error FROM webhooks ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Webhook
	for rows.Next() {
		var h Webhook
		var events sql.NullString
		var created, last string
		if err := rows.Scan(&h.ID, &h.Name, &h.URL, &h.Format, &events, &h.Secret, &h.BaseURL, &h.CreatedBy, &created, &last, &h.LastStatus, &h.LastError); err != nil {
			return nil, err
		}
		fromJSON(events, &h.Events)
		h.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		h.LastAt, _ = time.Parse(time.RFC3339Nano, last)
		out = append(out, h)
	}
	return out, rows.Err()
}

// SetWebhookResult notes how the latest delivery to a webhook went.
func (s *Store) SetWebhookResult(ctx context.Context, id string, at time.Time, status int, errText string) error {
	return s.exec(ctx, `UPDATE webhooks SET last_at = ?, last_status = ?, last_error = ? WHERE id = ?`, timeText(at), status, errText, id)
}

// DeleteWebhook removes an outbound webhook.
func (s *Store) DeleteWebhook(ctx context.Context, id string) error {
	return s.exec(ctx, `DELETE FROM webhooks WHERE id = ?`, id)
}

// nonNil is list, or an empty list for nil, so the column holds [] rather than null.
func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}
