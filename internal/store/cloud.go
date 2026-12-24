package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/firezaprepo/firezap-api/internal/seal"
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

// ErrNoDataKey is a secret stored encrypted on a server started without FZ_DATA_KEY.
var ErrNoDataKey = errors.New("cannot decrypt: the secrets are encrypted and FZ_DATA_KEY is not set")

// CloudConfig is the Cloud API configuration of an instance.
type CloudConfig struct {
	PhoneNumberID string
	WabaID        string
	AccessToken   string
	AppSecret     string
	VerifyToken   string
	GraphVersion  string
	UpdatedAt     time.Time
	// SecretsErr is set when the access token and app secret could not be decrypted (a
	// different or missing FZ_DATA_KEY). Both are then empty: the instance cannot work until
	// they are set again.
	SecretsErr error
}

// The access token and the app secret are encrypted when the server has FZ_DATA_KEY. Each is
// bound to its instance and column, so a value copied elsewhere does not decrypt.
func whereToken(id string) string  { return "fz_cloud/" + id + "/access_token" }
func whereSecret(id string) string { return "fz_cloud/" + id + "/app_secret" }

// open decrypts one stored secret. stale is true when it should be written again sealed with
// the current key.
func (s *Store) open(stored, where string) (plain string, stale bool, err error) {
	if s.box == nil {
		if seal.IsSealed(stored) {
			return "", false, ErrNoDataKey
		}
		return stored, false, nil
	}
	return s.box.Open(stored, where)
}

// seal encrypts one secret to store it, or leaves it as it is without FZ_DATA_KEY.
func (s *Store) seal(plain, where string) (string, error) {
	if s.box == nil {
		return plain, nil
	}
	return s.box.Seal(plain, where)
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
		var token, secret string
		if err := rows.Scan(&id, &c.PhoneNumberID, &c.WabaID, &token, &secret, &c.VerifyToken, &c.GraphVersion, &c.UpdatedAt); err != nil {
			return nil, err
		}
		var errT, errS error
		c.AccessToken, _, errT = s.open(token, whereToken(id))
		c.AppSecret, _, errS = s.open(secret, whereSecret(id))
		if errT == nil {
			errT = errS // one reason is enough: both are cleared either way
		}
		if errT != nil {
			c.AccessToken, c.AppSecret, c.SecretsErr = "", "", errT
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
	token, err := s.seal(c.AccessToken, whereToken(id))
	if err != nil {
		return err
	}
	secret, err := s.seal(c.AppSecret, whereSecret(id))
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO fz_cloud (instance_id, phone_number_id, waba_id, access_token, app_secret, verify_token, graph_version)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (instance_id) DO UPDATE SET phone_number_id = EXCLUDED.phone_number_id, waba_id = EXCLUDED.waba_id,
			access_token = EXCLUDED.access_token, app_secret = EXCLUDED.app_secret, verify_token = EXCLUDED.verify_token,
			graph_version = EXCLUDED.graph_version, updated_at = now()`,
		id, c.PhoneNumberID, c.WabaID, token, secret, c.VerifyToken, c.GraphVersion)
	return err
}

// SealReport is what SealCloudSecrets found and did.
type SealReport struct {
	Sealed     int      // configurations encrypted now (they were plain, or under FZ_DATA_KEY_OLD)
	Plain      int      // configurations left unencrypted because FZ_DATA_KEY is not set
	Unreadable []string // instances whose secrets no key decrypts
}

// SealCloudSecrets runs at start. With FZ_DATA_KEY it encrypts the secrets stored before
// encryption was turned on, and those still under the previous key (FZ_DATA_KEY_OLD), so a
// key change finishes in one start. Without it, it only counts what is stored unencrypted.
func (s *Store) SealCloudSecrets(ctx context.Context) (SealReport, error) {
	var r SealReport
	rows, err := s.db.QueryContext(ctx, `SELECT instance_id, access_token, app_secret FROM fz_cloud ORDER BY instance_id`)
	if err != nil {
		return r, err
	}
	type row struct{ id, token, secret string }
	var all []row
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.id, &x.token, &x.secret); err != nil {
			rows.Close()
			return r, err
		}
		all = append(all, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return r, err
	}
	for _, x := range all {
		token, staleT, errT := s.open(x.token, whereToken(x.id))
		secret, staleS, errS := s.open(x.secret, whereSecret(x.id))
		switch {
		case errT != nil || errS != nil:
			r.Unreadable = append(r.Unreadable, x.id)
			continue
		case s.box == nil:
			if x.token != "" || x.secret != "" {
				r.Plain++
			}
			continue
		case !staleT && !staleS:
			continue
		}
		newToken, err := s.box.Seal(token, whereToken(x.id))
		if err != nil {
			return r, err
		}
		newSecret, err := s.box.Seal(secret, whereSecret(x.id))
		if err != nil {
			return r, err
		}
		// Only if nobody changed the row in the meantime.
		res, err := s.db.ExecContext(ctx, `UPDATE fz_cloud SET access_token = $2, app_secret = $3
			WHERE instance_id = $1 AND access_token = $4 AND app_secret = $5`, x.id, newToken, newSecret, x.token, x.secret)
		if err != nil {
			return r, fmt.Errorf("encrypt the secrets of %s: %w", x.id, err)
		}
		if n, _ := res.RowsAffected(); n == 1 {
			r.Sealed++
		}
	}
	return r, nil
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
