package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Scoped API keys: extra keys of an instance that can only read, or read and send, and
// optionally only in some chats. The instance's own key (fz_instances.api_key_hash) keeps full
// access; these are for integrations and AI agents that should reach less. Only the SHA-256 of
// each key is stored, like the instance keys.
const keysSchema = `
CREATE TABLE IF NOT EXISTS fz_api_keys (
	id           TEXT PRIMARY KEY,
	instance_id  TEXT NOT NULL REFERENCES fz_instances(id) ON DELETE CASCADE,
	name         TEXT NOT NULL,
	key_hash     TEXT NOT NULL UNIQUE,
	access       TEXT NOT NULL CHECK (access IN ('read', 'send')),
	chats        TEXT[] NOT NULL DEFAULT '{}',
	created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
	last_used_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS fz_api_keys_instance_idx ON fz_api_keys (instance_id);
`

// ErrKeyNotFound is returned when a scoped key does not exist.
var ErrKeyNotFound = errors.New("key not found")

// APIKey is a scoped key (without the key itself, which is shown once and never stored).
type APIKey struct {
	ID         string     `json:"id"`
	Instance   string     `json:"instance"`
	Name       string     `json:"name"`
	Access     string     `json:"access"` // "read" or "send"
	Chats      []string   `json:"chats"`  // empty: every chat
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	hash       string
}

// chats is read as JSON: database/sql has no array type.
const keyColumns = `id, instance_id, name, key_hash, access, array_to_json(chats)::text, created_at, last_used_at`

func scanKey(row interface{ Scan(...any) error }) (APIKey, error) {
	var k APIKey
	var raw string
	err := row.Scan(&k.ID, &k.Instance, &k.Name, &k.hash, &k.Access, &raw, &k.CreatedAt, &k.LastUsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return k, ErrKeyNotFound
	}
	if err != nil {
		return k, err
	}
	var chats []string
	if err := json.Unmarshal([]byte(raw), &chats); err != nil {
		return k, err
	}
	if chats == nil {
		chats = []string{}
	}
	k.Chats = chats
	return k, nil
}

// CreateKey stores a scoped key by its hash.
func (s *Store) CreateKey(ctx context.Context, k APIKey, hash string) error {
	chats := k.Chats
	if chats == nil {
		chats = []string{}
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO fz_api_keys (id, instance_id, name, key_hash, access, chats) VALUES ($1, $2, $3, $4, $5, $6)`,
		k.ID, k.Instance, k.Name, hash, k.Access, chats) // pgx encodes []string as text[]
	return err
}

// Keys lists the scoped keys of an instance, oldest first.
func (s *Store) Keys(ctx context.Context, instanceID string) ([]APIKey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+keyColumns+` FROM fz_api_keys WHERE instance_id = $1 ORDER BY created_at, id`, instanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []APIKey{}
	for rows.Next() {
		k, err := scanKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// CountKeys returns how many scoped keys an instance has.
func (s *Store) CountKeys(ctx context.Context, instanceID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM fz_api_keys WHERE instance_id = $1`, instanceID).Scan(&n)
	return n, err
}

// KeyByHash returns the scoped key with this hash.
func (s *Store) KeyByHash(ctx context.Context, hash string) (APIKey, error) {
	return scanKey(s.db.QueryRowContext(ctx, `SELECT `+keyColumns+` FROM fz_api_keys WHERE key_hash = $1`, hash))
}

// DeleteKey revokes a scoped key of an instance.
func (s *Store) DeleteKey(ctx context.Context, instanceID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM fz_api_keys WHERE instance_id = $1 AND id = $2`, instanceID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrKeyNotFound
	}
	return nil
}

// TouchKey records that a key was used, at most once a minute (it is for "last used", not an
// access log).
func (s *Store) TouchKey(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE fz_api_keys SET last_used_at = now()
		WHERE id = $1 AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')`, id)
	return err
}
