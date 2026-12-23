package store

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// The send log: one row per message an instance sent (or tried to), with its delivery status.
// Like the rest of the API it keeps no content: the chat, the kind and what happened.
const sendLogSchema = `
CREATE TABLE IF NOT EXISTS fz_send_log (
	id          BIGSERIAL PRIMARY KEY,
	instance_id TEXT NOT NULL REFERENCES fz_instances(id) ON DELETE CASCADE,
	message_id  TEXT NOT NULL DEFAULT '',
	chat        TEXT NOT NULL,
	kind        TEXT NOT NULL,
	source      TEXT NOT NULL DEFAULT 'api',
	status      TEXT NOT NULL,
	error       TEXT NOT NULL DEFAULT '',
	created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS fz_send_log_instance_idx ON fz_send_log (instance_id, id DESC);
CREATE INDEX IF NOT EXISTS fz_send_log_message_idx ON fz_send_log (instance_id, message_id) WHERE message_id <> '';
CREATE INDEX IF NOT EXISTS fz_send_log_created_idx ON fz_send_log (created_at);
`

// SendEntry is one line of the send log.
type SendEntry struct {
	ID        int64     `json:"id"`
	MessageID string    `json:"messageId,omitempty"`
	Chat      string    `json:"chat"`
	Kind      string    `json:"kind"`
	Source    string    `json:"source"` // "api" or "auto" (an automatic reply of the API)
	Status    string    `json:"status"` // sent, delivered, read, played, failed, blocked
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// SendQuery filters the send log. Chats matches any of the forms of one person; Before is the id
// of the last entry of the previous page.
type SendQuery struct {
	Status string
	Chats  []string
	Before int64
	Limit  int
}

// LogSend adds a line to the send log.
func (s *Store) LogSend(ctx context.Context, id string, e SendEntry) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO fz_send_log (instance_id, message_id, chat, kind, source, status, error) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		id, e.MessageID, e.Chat, e.Kind, e.Source, e.Status, e.Error)
	return err
}

// UpdateSends moves messages forward: sent → delivered → read → played. failed replaces sent or
// delivered (Meta may report a failure after accepting a message); nothing moves back.
func (s *Store) UpdateSends(ctx context.Context, id string, messageIDs []string, status, errText string) error {
	if len(messageIDs) == 0 {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE fz_send_log SET status = $3::text, error = CASE WHEN $4::text <> '' THEN $4::text ELSE error END, updated_at = now()
		WHERE instance_id = $1 AND message_id = ANY($2) AND status NOT IN ('failed', 'blocked') AND (
			($3::text = 'failed' AND status IN ('sent', 'delivered')) OR
			array_position(ARRAY['sent','delivered','read','played'], status) < array_position(ARRAY['sent','delivered','read','played'], $3::text))`,
		id, messageIDs, status, errText)
	return err
}

// Sends returns a page of the send log, newest first, and the cursor of the next page ("" at the end).
func (s *Store) Sends(ctx context.Context, id string, q SendQuery) ([]SendEntry, string, error) {
	where := []string{"instance_id = $1"}
	args := []any{id}
	if q.Status != "" {
		args = append(args, q.Status)
		where = append(where, "status = $"+strconv.Itoa(len(args)))
	}
	if len(q.Chats) > 0 {
		args = append(args, q.Chats)
		where = append(where, "chat = ANY($"+strconv.Itoa(len(args))+")")
	}
	if q.Before > 0 {
		args = append(args, q.Before)
		where = append(where, "id < $"+strconv.Itoa(len(args)))
	}
	args = append(args, q.Limit+1)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, message_id, chat, kind, source, status, error, created_at, updated_at FROM fz_send_log
		WHERE `+strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := []SendEntry{}
	for rows.Next() {
		var e SendEntry
		if err := rows.Scan(&e.ID, &e.MessageID, &e.Chat, &e.Kind, &e.Source, &e.Status, &e.Error, &e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, "", err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > q.Limit {
		out = out[:q.Limit]
		next = strconv.FormatInt(out[len(out)-1].ID, 10)
	}
	return out, next, nil
}

// PruneSendLog forgets entries older than t and returns how many were forgotten.
func (s *Store) PruneSendLog(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM fz_send_log WHERE created_at < $1`, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
