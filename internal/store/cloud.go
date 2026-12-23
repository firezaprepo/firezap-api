package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
)

// An instance in Cloud API mode has a row in fz_cloud: the Meta phone number it uses and the
// secrets to call the Graph API and to check Meta's webhooks. An instance without a row is in
// Web mode (QR code).
//
// fz_cloud_windows remembers when each contact last wrote to the number: outside 24 hours the
// Cloud API only delivers templates, and it says so only later, in a failed status.
const cloudSchema = `
CREATE TABLE IF NOT EXISTS fz_cloud (
	instance_id     TEXT PRIMARY KEY REFERENCES fz_instances(id) ON DELETE CASCADE,
	phone_number_id TEXT NOT NULL UNIQUE,
	waba_id         TEXT NOT NULL DEFAULT '',
	access_token    TEXT NOT NULL,
	app_secret      TEXT NOT NULL,
	verify_token    TEXT NOT NULL,
	graph_version   TEXT NOT NULL DEFAULT '',
	created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS fz_cloud_windows (
	instance_id TEXT NOT NULL REFERENCES fz_instances(id) ON DELETE CASCADE,
	chat        TEXT NOT NULL,
	last_in     TIMESTAMPTZ NOT NULL,
	PRIMARY KEY (instance_id, chat)
);
CREATE INDEX IF NOT EXISTS fz_cloud_windows_last_in_idx ON fz_cloud_windows (last_in);
`

// ErrPhoneInUse is a Meta phone number already used by another instance.
var ErrPhoneInUse = errors.New("this phone number id is already used by another instance")

// CloudConfig is the Cloud API configuration of an instance.
type CloudConfig struct {
	PhoneNumberID string
	WabaID        string
	AccessToken   string
	AppSecret     string
	VerifyToken   string
	GraphVersion  string
	UpdatedAt     time.Time
}

// CloudConfigs returns the Cloud API configuration of every instance that has one.
func (s *Store) CloudConfigs(ctx context.Context) (map[string]CloudConfig, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT instance_id, phone_number_id, waba_id, access_token, app_secret,
		verify_token, graph_version, updated_at FROM fz_cloud`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]CloudConfig{}
	for rows.Next() {
		var id string
		var c CloudConfig
		if err := rows.Scan(&id, &c.PhoneNumberID, &c.WabaID, &c.AccessToken, &c.AppSecret, &c.VerifyToken, &c.GraphVersion, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out[id] = c
	}
	return out, rows.Err()
}

// SetCloud stores (or replaces) the Cloud API configuration of an instance.
func (s *Store) SetCloud(ctx context.Context, id string, c CloudConfig) error {
	var taken string
	err := s.db.QueryRowContext(ctx, `SELECT instance_id FROM fz_cloud WHERE phone_number_id = $1 AND instance_id <> $2`,
		c.PhoneNumberID, id).Scan(&taken)
	switch {
	case err == nil:
		return ErrPhoneInUse
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO fz_cloud (instance_id, phone_number_id, waba_id, access_token, app_secret, verify_token, graph_version)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (instance_id) DO UPDATE SET phone_number_id = EXCLUDED.phone_number_id, waba_id = EXCLUDED.waba_id,
			access_token = EXCLUDED.access_token, app_secret = EXCLUDED.app_secret, verify_token = EXCLUDED.verify_token,
			graph_version = EXCLUDED.graph_version, updated_at = now()`,
		id, c.PhoneNumberID, c.WabaID, c.AccessToken, c.AppSecret, c.VerifyToken, c.GraphVersion)
	return err
}

// DeleteCloud removes the Cloud API configuration: the instance goes back to Web mode.
func (s *Store) DeleteCloud(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM fz_cloud_windows WHERE instance_id = $1`, id); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM fz_cloud WHERE instance_id = $1`, id)
	return err
}

// TouchWindow records that a contact wrote to the instance at a given time.
func (s *Store) TouchWindow(ctx context.Context, id, chat string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO fz_cloud_windows (instance_id, chat, last_in) VALUES ($1, $2, $3)
		ON CONFLICT (instance_id, chat) DO UPDATE SET last_in = GREATEST(fz_cloud_windows.last_in, EXCLUDED.last_in)`,
		id, chat, at)
	return err
}

// LastInbound returns when any of the given forms of a chat last wrote to the instance; ok is
// false when none ever did (as far as this server saw).
func (s *Store) LastInbound(ctx context.Context, id string, chats []string) (time.Time, bool, error) {
	if len(chats) == 0 {
		return time.Time{}, false, nil
	}
	args := []any{id}
	marks := make([]string, 0, len(chats))
	for _, c := range chats {
		args = append(args, c)
		marks = append(marks, "$"+strconv.Itoa(len(args)))
	}
	var at sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT max(last_in) FROM fz_cloud_windows WHERE instance_id = $1 AND chat IN (`+
		strings.Join(marks, ", ")+`)`, args...).Scan(&at)
	if err != nil {
		return time.Time{}, false, err
	}
	return at.Time, at.Valid, nil
}

// PruneWindows forgets contacts that have not written for a long time.
func (s *Store) PruneWindows(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM fz_cloud_windows WHERE last_in < $1`, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
