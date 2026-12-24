// Package store keeps the instance records (name, API key hash, linked device, webhook).
//
// WhatsApp session data itself lives in the whatsmeow tables of the same database; this
// package only stores what FireZAP API adds on top of it.
package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/firezaprepo/firezap-api/internal/seal"
)

// ErrNotFound is returned when an instance does not exist.
var ErrNotFound = errors.New("instance not found")

// Instance is a WhatsApp number managed by the API.
type Instance struct {
	ID            string
	Name          string
	APIKeyHash    string
	DeviceJID     string // empty until the number is linked
	WebhookURL    string
	WebhookSecret string
	CreatedAt     time.Time
	// LinkedAt is when the current number was linked (nil while none is). Sending limits
	// that grow with the age of the link count from here.
	LinkedAt *time.Time
	Settings Settings
}

// Settings are the per-instance options changed with PUT /instances/{id}/settings.
type Settings struct {
	// RejectCalls declines every incoming voice or video call as soon as it rings.
	RejectCalls bool `json:"rejectCalls"`
	// RejectCallMessage, when set, is sent to the caller after a call is declined.
	RejectCallMessage string `json:"rejectCallMessage"`
	// OptOut listens for stop words: a contact who sends one of OptOutWords alone is added to
	// the opt-out list (which always applies, whether this is on or not).
	OptOut bool `json:"optOut"`
	// OptOutWords and OptInWords are compared to the whole message, ignoring case, accents and
	// punctuation. Empty means the defaults.
	OptOutWords []string `json:"optOutWords"`
	// OptOutReply, when set, is sent to a contact right after they opt out.
	OptOutReply string `json:"optOutReply"`
	// OptInWords take a contact off the opt-out list.
	OptInWords []string `json:"optInWords"`
	// OptInReply, when set, is sent to a contact who opted back in.
	OptInReply string `json:"optInReply"`
}

// Store reads and writes instance records.
type Store struct {
	db  *sql.DB
	box *seal.Box // encrypts the Cloud API secrets; nil without FZ_DATA_KEY
}

// New wraps an open database connection.
func New(db *sql.DB) *Store {
	return &Store{db: db}
}

// WithBox turns on the encryption of the secrets kept in the database (FZ_DATA_KEY).
func (s *Store) WithBox(b *seal.Box) *Store {
	s.box = b
	return s
}

const schema = `
CREATE TABLE IF NOT EXISTS fz_instances (
	id             TEXT PRIMARY KEY,
	name           TEXT NOT NULL,
	api_key_hash   TEXT NOT NULL,
	device_jid     TEXT,
	webhook_url    TEXT NOT NULL DEFAULT '',
	webhook_secret TEXT NOT NULL DEFAULT '',
	created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS fz_instances_api_key_hash_idx ON fz_instances (api_key_hash);
ALTER TABLE fz_instances ADD COLUMN IF NOT EXISTS linked_at TIMESTAMPTZ;
-- Instances linked before linked_at existed count from their creation.
UPDATE fz_instances SET linked_at = created_at WHERE device_jid IS NOT NULL AND linked_at IS NULL;
ALTER TABLE fz_instances ADD COLUMN IF NOT EXISTS reject_calls BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE fz_instances ADD COLUMN IF NOT EXISTS reject_call_message TEXT NOT NULL DEFAULT '';
ALTER TABLE fz_instances ADD COLUMN IF NOT EXISTS opt_out BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE fz_instances ADD COLUMN IF NOT EXISTS opt_out_words TEXT NOT NULL DEFAULT '';
ALTER TABLE fz_instances ADD COLUMN IF NOT EXISTS opt_out_reply TEXT NOT NULL DEFAULT '';
ALTER TABLE fz_instances ADD COLUMN IF NOT EXISTS opt_in_words TEXT NOT NULL DEFAULT '';
ALTER TABLE fz_instances ADD COLUMN IF NOT EXISTS opt_in_reply TEXT NOT NULL DEFAULT '';
` + pacingSchema + outboxSchema + sentSchema + keysSchema + labelsSchema + cloudSchema + optOutSchema + sendLogSchema + pollsSchema

// Migrate creates the tables this package needs. It is safe to run on every start.
func (s *Store) Migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, schema)
	return err
}

const columns = `id, name, api_key_hash, COALESCE(device_jid, ''), webhook_url, webhook_secret, created_at, linked_at, reject_calls, reject_call_message, opt_out, opt_out_words, opt_out_reply, opt_in_words, opt_in_reply`

func scan(row interface{ Scan(...any) error }) (Instance, error) {
	var in Instance
	var outWords, inWords string
	err := row.Scan(&in.ID, &in.Name, &in.APIKeyHash, &in.DeviceJID, &in.WebhookURL, &in.WebhookSecret, &in.CreatedAt, &in.LinkedAt,
		&in.Settings.RejectCalls, &in.Settings.RejectCallMessage,
		&in.Settings.OptOut, &outWords, &in.Settings.OptOutReply, &inWords, &in.Settings.OptInReply)
	in.Settings.OptOutWords, in.Settings.OptInWords = splitWords(outWords), splitWords(inWords)
	if errors.Is(err, sql.ErrNoRows) {
		return in, ErrNotFound
	}
	return in, err
}

// Create inserts a new instance.
func (s *Store) Create(ctx context.Context, in Instance) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO fz_instances (id, name, api_key_hash) VALUES ($1, $2, $3)`,
		in.ID, in.Name, in.APIKeyHash)
	return err
}

// Get returns one instance.
func (s *Store) Get(ctx context.Context, id string) (Instance, error) {
	return scan(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM fz_instances WHERE id = $1`, id))
}

// GetByKeyHash returns the instance that owns an API key.
func (s *Store) GetByKeyHash(ctx context.Context, hash string) (Instance, error) {
	return scan(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM fz_instances WHERE api_key_hash = $1`, hash))
}

// List returns every instance, oldest first.
func (s *Store) List(ctx context.Context) ([]Instance, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM fz_instances ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Instance
	for rows.Next() {
		in, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}

// exec runs an update that must touch exactly one instance.
func (s *Store) exec(ctx context.Context, query string, args ...any) error {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetDevice records the WhatsApp device linked to the instance ("" clears it). Linking starts
// the age of the link over: it may be another number, and a number unlinked and linked again
// is treated as new.
func (s *Store) SetDevice(ctx context.Context, id, jid string) error {
	if jid == "" {
		return s.exec(ctx, `UPDATE fz_instances SET device_jid = NULL, linked_at = NULL WHERE id = $1`, id)
	}
	return s.exec(ctx, `UPDATE fz_instances SET device_jid = $2, linked_at = now() WHERE id = $1`, id, jid)
}

// SetAPIKeyHash replaces the hash of the instance's API key (the old key stops working).
func (s *Store) SetAPIKeyHash(ctx context.Context, id, hash string) error {
	return s.exec(ctx, `UPDATE fz_instances SET api_key_hash = $2 WHERE id = $1`, id, hash)
}

// SetWebhook stores where the instance sends its events.
func (s *Store) SetWebhook(ctx context.Context, id, url, secret string) error {
	return s.exec(ctx, `UPDATE fz_instances SET webhook_url = $2, webhook_secret = $3 WHERE id = $1`, id, url, secret)
}

// SetSettings stores the per-instance options.
func (s *Store) SetSettings(ctx context.Context, id string, st Settings) error {
	return s.exec(ctx, `UPDATE fz_instances SET reject_calls = $2, reject_call_message = $3,
		opt_out = $4, opt_out_words = $5, opt_out_reply = $6, opt_in_words = $7, opt_in_reply = $8 WHERE id = $1`,
		id, st.RejectCalls, st.RejectCallMessage,
		st.OptOut, strings.Join(st.OptOutWords, "\n"), st.OptOutReply, strings.Join(st.OptInWords, "\n"), st.OptInReply)
}

// splitWords reads a list of words stored one per line.
func splitWords(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// Ping checks that the database answers.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// Delete removes the instance record.
func (s *Store) Delete(ctx context.Context, id string) error {
	return s.exec(ctx, `DELETE FROM fz_instances WHERE id = $1`, id)
}
