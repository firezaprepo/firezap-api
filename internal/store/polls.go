package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Polls seen by a number (sent through the API or received), kept so that votes can be told by
// option name: a vote carries only the SHA-256 of each option chosen. Options are joined by
// newlines (an option has none). Rows are pruned after some days (see instance/poll.go).
const pollsSchema = `
CREATE TABLE IF NOT EXISTS fz_polls (
	instance_id TEXT NOT NULL REFERENCES fz_instances(id) ON DELETE CASCADE,
	message_id  TEXT NOT NULL,
	chat        TEXT NOT NULL,
	name        TEXT NOT NULL,
	options     TEXT NOT NULL,
	created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (instance_id, message_id)
);
CREATE INDEX IF NOT EXISTS fz_polls_created ON fz_polls (created_at);
`

// Poll is a poll a number sent or received.
type Poll struct {
	MessageID string
	Chat      string
	Name      string
	Options   []string
}

// SavePoll records a poll; a poll seen again keeps its first record.
func (s *Store) SavePoll(ctx context.Context, id string, p Poll) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO fz_polls (instance_id, message_id, chat, name, options)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT (instance_id, message_id) DO NOTHING`,
		id, p.MessageID, p.Chat, p.Name, strings.Join(p.Options, "\n"))
	return err
}

// PollByID returns a recorded poll; ok is false when it is not known.
func (s *Store) PollByID(ctx context.Context, id, messageID string) (Poll, bool, error) {
	var p Poll
	var options string
	err := s.db.QueryRowContext(ctx, `SELECT message_id, chat, name, options FROM fz_polls WHERE instance_id = $1 AND message_id = $2`,
		id, messageID).Scan(&p.MessageID, &p.Chat, &p.Name, &options)
	if errors.Is(err, sql.ErrNoRows) {
		return Poll{}, false, nil
	}
	if err != nil {
		return Poll{}, false, err
	}
	p.Options = strings.Split(options, "\n")
	return p, true, nil
}

// PrunePolls deletes polls recorded before a time.
func (s *Store) PrunePolls(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM fz_polls WHERE created_at < $1`, before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
