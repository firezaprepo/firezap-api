package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Labels of WhatsApp Business (and the chat lists of personal accounts, which WhatsApp keeps
// the same way). WhatsApp has no "list the labels" call: they arrive through app state sync, so
// the API keeps its own copy, updated by every label event.
//
// Associations are not tied to fz_labels by a foreign key: during a sync, a chat can be labeled
// before the label itself arrives.
const labelsSchema = `
CREATE TABLE IF NOT EXISTS fz_labels (
	instance_id   TEXT NOT NULL REFERENCES fz_instances(id) ON DELETE CASCADE,
	label_id      TEXT NOT NULL,
	name          TEXT NOT NULL DEFAULT '',
	color         INTEGER NOT NULL DEFAULT 0,
	predefined_id INTEGER,
	order_index   INTEGER,
	list_type     INTEGER NOT NULL DEFAULT 0,
	active        BOOLEAN,
	updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (instance_id, label_id)
);
CREATE TABLE IF NOT EXISTS fz_label_chats (
	instance_id TEXT NOT NULL REFERENCES fz_instances(id) ON DELETE CASCADE,
	label_id    TEXT NOT NULL,
	chat        TEXT NOT NULL,
	labeled_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (instance_id, label_id, chat)
);
CREATE INDEX IF NOT EXISTS fz_label_chats_chat_idx ON fz_label_chats (instance_id, chat);
CREATE TABLE IF NOT EXISTS fz_label_messages (
	instance_id TEXT NOT NULL REFERENCES fz_instances(id) ON DELETE CASCADE,
	label_id    TEXT NOT NULL,
	chat        TEXT NOT NULL,
	message_id  TEXT NOT NULL,
	labeled_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (instance_id, label_id, chat, message_id)
);
CREATE TABLE IF NOT EXISTS fz_label_sync (
	instance_id TEXT PRIMARY KEY REFERENCES fz_instances(id) ON DELETE CASCADE,
	synced_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
`

// Label is a label as WhatsApp describes it.
type Label struct {
	ID           string
	Name         string
	Color        int
	PredefinedID *int
	OrderIndex   *int
	ListType     int
	Active       *bool
	UpdatedAt    time.Time
	Chats        int // how many chats carry it (filled by Labels)
}

// ErrLabelNotFound is returned for a label the instance does not have.
var ErrLabelNotFound = errors.New("label not found")

func nullInt(p *int) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*p), Valid: true}
}

func nullBool(p *bool) sql.NullBool {
	if p == nil {
		return sql.NullBool{}
	}
	return sql.NullBool{Bool: *p, Valid: true}
}

// PutLabel creates or replaces a label.
func (s *Store) PutLabel(ctx context.Context, instanceID string, l Label) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO fz_labels (instance_id, label_id, name, color, predefined_id, order_index, list_type, active, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
		ON CONFLICT (instance_id, label_id) DO UPDATE SET
			name = EXCLUDED.name, color = EXCLUDED.color, predefined_id = EXCLUDED.predefined_id,
			order_index = EXCLUDED.order_index, list_type = EXCLUDED.list_type, active = EXCLUDED.active,
			updated_at = now()`,
		instanceID, l.ID, l.Name, l.Color, nullInt(l.PredefinedID), nullInt(l.OrderIndex), l.ListType, nullBool(l.Active))
	return err
}

// RemoveLabel forgets a deleted label and everything it was on.
func (s *Store) RemoveLabel(ctx context.Context, instanceID, labelID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	for _, q := range []string{
		`DELETE FROM fz_labels WHERE instance_id = $1 AND label_id = $2`,
		`DELETE FROM fz_label_chats WHERE instance_id = $1 AND label_id = $2`,
		`DELETE FROM fz_label_messages WHERE instance_id = $1 AND label_id = $2`,
	} {
		if _, err := tx.ExecContext(ctx, q, instanceID, labelID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const labelColumns = `l.label_id, l.name, l.color, l.predefined_id, l.order_index, l.list_type, l.active, l.updated_at`

func scanLabel(sc interface{ Scan(...any) error }, extra ...any) (Label, error) {
	var l Label
	var pre, ord sql.NullInt64
	var act sql.NullBool
	err := sc.Scan(append([]any{&l.ID, &l.Name, &l.Color, &pre, &ord, &l.ListType, &act, &l.UpdatedAt}, extra...)...)
	if pre.Valid {
		v := int(pre.Int64)
		l.PredefinedID = &v
	}
	if ord.Valid {
		v := int(ord.Int64)
		l.OrderIndex = &v
	}
	if act.Valid {
		v := act.Bool
		l.Active = &v
	}
	return l, err
}

// Labels lists an instance's labels with how many chats carry each.
func (s *Store) Labels(ctx context.Context, instanceID string) ([]Label, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+labelColumns+`, (SELECT count(*) FROM fz_label_chats c WHERE c.instance_id = l.instance_id AND c.label_id = l.label_id)
		FROM fz_labels l WHERE l.instance_id = $1
		ORDER BY l.order_index NULLS LAST, CASE WHEN l.label_id ~ '^[0-9]{1,9}$' THEN l.label_id::int END NULLS LAST, l.label_id`, instanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Label{}
	for rows.Next() {
		var n int
		l, err := scanLabel(rows, &n)
		if err != nil {
			return nil, err
		}
		l.Chats = n
		out = append(out, l)
	}
	return out, rows.Err()
}

// GetLabel returns one label, or ErrLabelNotFound.
func (s *Store) GetLabel(ctx context.Context, instanceID, labelID string) (Label, error) {
	l, err := scanLabel(s.db.QueryRowContext(ctx,
		`SELECT `+labelColumns+` FROM fz_labels l WHERE l.instance_id = $1 AND l.label_id = $2`, instanceID, labelID))
	if errors.Is(err, sql.ErrNoRows) {
		return Label{}, ErrLabelNotFound
	}
	return l, err
}

// SetLabelChat records that a chat got or lost a label.
func (s *Store) SetLabelChat(ctx context.Context, instanceID, labelID, chat string, labeled bool) error {
	var err error
	if labeled {
		_, err = s.db.ExecContext(ctx, `
			INSERT INTO fz_label_chats (instance_id, label_id, chat) VALUES ($1, $2, $3)
			ON CONFLICT DO NOTHING`, instanceID, labelID, chat)
	} else {
		_, err = s.db.ExecContext(ctx,
			`DELETE FROM fz_label_chats WHERE instance_id = $1 AND label_id = $2 AND chat = $3`, instanceID, labelID, chat)
	}
	return err
}

// SetLabelMessage records that a message got or lost a label.
func (s *Store) SetLabelMessage(ctx context.Context, instanceID, labelID, chat, messageID string, labeled bool) error {
	var err error
	if labeled {
		_, err = s.db.ExecContext(ctx, `
			INSERT INTO fz_label_messages (instance_id, label_id, chat, message_id) VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING`, instanceID, labelID, chat, messageID)
	} else {
		_, err = s.db.ExecContext(ctx, `
			DELETE FROM fz_label_messages WHERE instance_id = $1 AND label_id = $2 AND chat = $3 AND message_id = $4`,
			instanceID, labelID, chat, messageID)
	}
	return err
}

// LabelChats lists the chats that carry a label, newest first.
func (s *Store) LabelChats(ctx context.Context, instanceID, labelID string) ([]string, error) {
	return s.column(ctx, `
		SELECT chat FROM fz_label_chats WHERE instance_id = $1 AND label_id = $2
		ORDER BY labeled_at DESC, chat`, instanceID, labelID)
}

// ChatLabels lists the ids of the labels on a chat, written in any of the given forms (phone
// JID and LID of the same person).
func (s *Store) ChatLabels(ctx context.Context, instanceID string, chats ...string) ([]string, error) {
	return s.column(ctx, `
		SELECT DISTINCT label_id FROM fz_label_chats WHERE instance_id = $1 AND chat = ANY($2)
		ORDER BY label_id`, instanceID, chats)
}

// LabelMessages lists the messages that carry a label, newest first.
func (s *Store) LabelMessages(ctx context.Context, instanceID, labelID string) ([][2]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT chat, message_id FROM fz_label_messages WHERE instance_id = $1 AND label_id = $2
		ORDER BY labeled_at DESC LIMIT 1000`, instanceID, labelID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := [][2]string{}
	for rows.Next() {
		var p [2]string
		if err := rows.Scan(&p[0], &p[1]); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) column(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ClearLabels forgets an instance's labels, before they are synced again or when the number is
// unlinked.
func (s *Store) ClearLabels(ctx context.Context, instanceID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	for _, q := range []string{
		`DELETE FROM fz_labels WHERE instance_id = $1`,
		`DELETE FROM fz_label_chats WHERE instance_id = $1`,
		`DELETE FROM fz_label_messages WHERE instance_id = $1`,
		`DELETE FROM fz_label_sync WHERE instance_id = $1`,
	} {
		if _, err := tx.ExecContext(ctx, q, instanceID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// MarkLabelsSynced records that a full sync of the labels finished.
func (s *Store) MarkLabelsSynced(ctx context.Context, instanceID string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO fz_label_sync (instance_id) VALUES ($1)
		ON CONFLICT (instance_id) DO UPDATE SET synced_at = now()`, instanceID)
	return err
}

// LabelsSynced returns when the labels were last fully synced (nil: never).
func (s *Store) LabelsSynced(ctx context.Context, instanceID string) (*time.Time, error) {
	var t time.Time
	err := s.db.QueryRowContext(ctx, `SELECT synced_at FROM fz_label_sync WHERE instance_id = $1`, instanceID).Scan(&t)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}
