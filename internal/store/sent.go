package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// The API keeps no messages, but editing or deleting a message needs its chat. To let callers
// do that with only the message id, each instance remembers, for a few days, which chat its own
// messages went to: the id and the chat, never the content.
const sentSchema = `
CREATE TABLE IF NOT EXISTS fz_sent_messages (
	instance_id TEXT NOT NULL REFERENCES fz_instances(id) ON DELETE CASCADE,
	message_id  TEXT NOT NULL,
	chat        TEXT NOT NULL,
	sent_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (instance_id, message_id)
);
CREATE INDEX IF NOT EXISTS fz_sent_messages_sent_at_idx ON fz_sent_messages (sent_at);
`

// RememberSent records the chat a message of this instance went to.
func (s *Store) RememberSent(ctx context.Context, id, messageID, chat string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO fz_sent_messages (instance_id, message_id, chat) VALUES ($1, $2, $3)
		ON CONFLICT (instance_id, message_id) DO UPDATE SET chat = EXCLUDED.chat`,
		id, messageID, chat)
	return err
}

// SentChat returns the chat a remembered message went to; ok is false when it is not known.
func (s *Store) SentChat(ctx context.Context, id, messageID string) (chat string, ok bool, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT chat FROM fz_sent_messages WHERE instance_id = $1 AND message_id = $2`, id, messageID).Scan(&chat)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return chat, err == nil, err
}

// PruneSent forgets messages sent before t and returns how many were forgotten.
func (s *Store) PruneSent(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM fz_sent_messages WHERE sent_at < $1`, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
