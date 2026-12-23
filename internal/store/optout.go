package store

import (
	"context"
	"time"
)

// Contacts who asked a number not to message them again (see instance/optout.go). A person may
// be known by phone number and by LID: chat is the phone-number JID when it is known, alt the
// other form.
const optOutSchema = `
CREATE TABLE IF NOT EXISTS fz_opt_outs (
	instance_id TEXT NOT NULL REFERENCES fz_instances(id) ON DELETE CASCADE,
	chat        TEXT NOT NULL,
	alt         TEXT NOT NULL DEFAULT '',
	source      TEXT NOT NULL,
	word        TEXT NOT NULL DEFAULT '',
	created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
	PRIMARY KEY (instance_id, chat)
);
`

// OptOut is a contact who asked not to get messages from a number.
type OptOut struct {
	Chat      string    `json:"chat"`
	Alt       string    `json:"alt,omitempty"`
	Source    string    `json:"source"` // "keyword" (they sent a stop word) or "api"
	Word      string    `json:"word,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// OptOuts returns the opted-out contacts of an instance, newest first.
func (s *Store) OptOuts(ctx context.Context, id string) ([]OptOut, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT chat, alt, source, word, created_at FROM fz_opt_outs WHERE instance_id = $1 ORDER BY created_at DESC, chat`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OptOut
	for rows.Next() {
		var o OptOut
		if err := rows.Scan(&o.Chat, &o.Alt, &o.Source, &o.Word, &o.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// AddOptOut records a contact who opted out; one already recorded keeps its first date.
func (s *Store) AddOptOut(ctx context.Context, id string, o OptOut) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO fz_opt_outs (instance_id, chat, alt, source, word) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (instance_id, chat) DO UPDATE SET alt = CASE WHEN EXCLUDED.alt <> '' THEN EXCLUDED.alt ELSE fz_opt_outs.alt END`,
		id, o.Chat, o.Alt, o.Source, o.Word)
	return err
}

// RemoveOptOut forgets the records of a contact given any of its forms.
func (s *Store) RemoveOptOut(ctx context.Context, id string, forms []string) (int64, error) {
	if len(forms) == 0 {
		return 0, nil
	}
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM fz_opt_outs WHERE instance_id = $1 AND (chat = ANY($2) OR (alt <> '' AND alt = ANY($2)))`, id, forms)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
