package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/firezaprepo/firezap-api/internal/webhook"
)

// The webhook outbox (see webhook/outbox.go). An event is written here before it is sent and
// deleted as soon as the receiver accepts it, so a crash or a receiver that is down loses
// nothing. Events that run out of attempts stay as "failed" for WEBHOOK_FAILED_RETENTION_HOURS,
// to be sent again from the dashboard or the API, and are then deleted.
const outboxSchema = `
CREATE TABLE IF NOT EXISTS fz_webhook_outbox (
	id              BIGSERIAL PRIMARY KEY,
	instance_id     TEXT NOT NULL REFERENCES fz_instances(id) ON DELETE CASCADE,
	event_id        TEXT NOT NULL,
	event           TEXT NOT NULL,
	body            BYTEA NOT NULL,
	status          TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'failed')),
	attempts        INTEGER NOT NULL DEFAULT 0,
	next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	last_error      TEXT NOT NULL DEFAULT '',
	created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
	failed_at       TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS fz_webhook_outbox_due_idx ON fz_webhook_outbox (next_attempt_at) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS fz_webhook_outbox_instance_idx ON fz_webhook_outbox (instance_id, status);
-- A copy for the global webhook (the one set with the admin key that receives every instance's
-- events). It keeps the instance_id of the event, so deleting an instance drops its copies too.
ALTER TABLE fz_webhook_outbox ADD COLUMN IF NOT EXISTS global BOOLEAN NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS fz_global_webhook (
	id     BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
	url    TEXT NOT NULL DEFAULT '',
	secret TEXT NOT NULL DEFAULT ''
);
`

// Outbox is the PostgreSQL side of webhook.Queue.
type Outbox struct{ s *Store }

// Outbox returns the webhook outbox kept in the same database.
func (s *Store) Outbox() *Outbox { return &Outbox{s: s} }

// Enqueue stores an event to be delivered (global = the copy for the global webhook).
func (o *Outbox) Enqueue(ctx context.Context, instanceID, eventID, event string, global bool, body []byte) error {
	_, err := o.s.db.ExecContext(ctx,
		`INSERT INTO fz_webhook_outbox (instance_id, event_id, event, global, body) VALUES ($1, $2, $3, $4, $5)`,
		instanceID, eventID, event, global, body)
	return err
}

// GlobalWebhook returns the global webhook (empty URL when none is set).
func (s *Store) GlobalWebhook(ctx context.Context) (webhook.Target, error) {
	var t webhook.Target
	err := s.db.QueryRowContext(ctx, `SELECT url, secret FROM fz_global_webhook WHERE id`).Scan(&t.URL, &t.Secret)
	if errors.Is(err, sql.ErrNoRows) {
		return webhook.Target{}, nil
	}
	return t, err
}

// SetGlobalWebhook stores the global webhook (an empty URL turns it off).
func (s *Store) SetGlobalWebhook(ctx context.Context, url, secret string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO fz_global_webhook (id, url, secret) VALUES (true, $1, $2)
		ON CONFLICT (id) DO UPDATE SET url = EXCLUDED.url, secret = EXCLUDED.secret`, url, secret)
	return err
}

// Claim takes the due events the request asks for and hides them from other claims for the
// lease, so a delivery that hangs or a crash in the middle makes the event due again instead
// of losing it. The webhook URL and secret are read now, not when the event was written: after
// the user fixes a wrong URL, the retries go to the right one.
//
// Oldest first, but at most PerInstance events of one instance's webhook (PerGlobal of the
// global one), and none of the webhooks the dispatcher left out: one webhook with a long
// backlog, or one that is down, cannot take the turn of the others. Only the 2000 oldest due
// events are looked at, to keep the query cheap when a backlog is large.
func (o *Outbox) Claim(ctx context.Context, req webhook.ClaimRequest) ([]webhook.Item, error) {
	skip := req.Skip
	if skip == nil {
		skip = []string{} // NULL would match nothing
	}
	rows, err := o.s.db.QueryContext(ctx, `
		WITH due AS (
			SELECT id FROM fz_webhook_outbox WHERE id IN (
				SELECT id FROM (
					SELECT id, global,
					       row_number() OVER (PARTITION BY CASE WHEN global THEN NULL ELSE instance_id END ORDER BY id) AS n
					FROM (
						SELECT id, instance_id, global FROM fz_webhook_outbox
						WHERE status = 'pending' AND next_attempt_at <= now()
						  AND NOT (global AND $3) AND (global OR instance_id <> ALL($4))
						ORDER BY id LIMIT 2000
					) oldest
				) ranked
				WHERE n <= CASE WHEN global THEN $6::bigint ELSE $5::bigint END
				ORDER BY id LIMIT $1)
			FOR UPDATE SKIP LOCKED
		), claimed AS (
			UPDATE fz_webhook_outbox o SET next_attempt_at = now() + make_interval(secs => $2)
			FROM due WHERE o.id = due.id
			RETURNING o.id, o.instance_id, o.event, o.body, o.attempts, o.global
		)
		SELECT c.id, c.instance_id, c.event, c.body, c.attempts, c.global,
		       CASE WHEN c.global THEN COALESCE(g.url, '') ELSE i.webhook_url END,
		       CASE WHEN c.global THEN COALESCE(g.secret, '') ELSE i.webhook_secret END
		FROM claimed c JOIN fz_instances i ON i.id = c.instance_id
		LEFT JOIN fz_global_webhook g ON g.id
		ORDER BY c.id`, req.Limit, req.Lease.Seconds(), req.SkipGlobal, skip, req.PerInstance, req.PerGlobal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []webhook.Item
	for rows.Next() {
		var it webhook.Item
		if err := rows.Scan(&it.ID, &it.Instance, &it.Event, &it.Body, &it.Attempts, &it.Global, &it.Target.URL, &it.Target.Secret); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// Delivered removes an event the receiver accepted (or that has nowhere to go any more).
func (o *Outbox) Delivered(ctx context.Context, id int64) error {
	_, err := o.s.db.ExecContext(ctx, `DELETE FROM fz_webhook_outbox WHERE id = $1`, id)
	return err
}

// Retry schedules another attempt.
func (o *Outbox) Retry(ctx context.Context, id int64, attempts int, at time.Time, lastErr string) error {
	_, err := o.s.db.ExecContext(ctx,
		`UPDATE fz_webhook_outbox SET attempts = $2, next_attempt_at = $3, last_error = $4 WHERE id = $1`,
		id, attempts, at, lastErr)
	return err
}

// Fail marks an event that ran out of attempts. keep = false deletes it instead.
func (o *Outbox) Fail(ctx context.Context, id int64, attempts int, lastErr string, keep bool) error {
	if !keep {
		return o.Delivered(ctx, id)
	}
	_, err := o.s.db.ExecContext(ctx,
		`UPDATE fz_webhook_outbox SET status = 'failed', attempts = $2, last_error = $3, failed_at = now() WHERE id = $1`,
		id, attempts, lastErr)
	return err
}

// Expire gives up the pending events of one webhook (instanceID, or "" for the global one)
// written more than age ago: their receiver has been down all that time. keep = false deletes
// them instead of keeping them as failed.
func (o *Outbox) Expire(ctx context.Context, instanceID string, age time.Duration, lastErr string, keep bool) (int64, error) {
	global, id := scope(instanceID)
	where := `status = 'pending' AND global = $1 AND ($1 OR instance_id = $2)
		AND created_at < now() - make_interval(secs => $3)`
	var res sql.Result
	var err error
	if keep {
		res, err = o.s.db.ExecContext(ctx, `UPDATE fz_webhook_outbox SET status = 'failed', failed_at = now(), last_error = $4
			WHERE `+where, global, id, age.Seconds(), lastErr)
	} else {
		res, err = o.s.db.ExecContext(ctx, `DELETE FROM fz_webhook_outbox WHERE `+where, global, id, age.Seconds())
	}
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Purge deletes failed events older than the retention.
func (o *Outbox) Purge(ctx context.Context, retention time.Duration) (int64, error) {
	res, err := o.s.db.ExecContext(ctx,
		`DELETE FROM fz_webhook_outbox WHERE status = 'failed' AND failed_at < now() - make_interval(secs => $1)`,
		retention.Seconds())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Counts returns how many events wait and how many failed, per instance (copies for the global
// webhook are counted apart, in GlobalCounts).
func (o *Outbox) Counts(ctx context.Context) (map[string]webhook.Counts, error) {
	rows, err := o.s.db.QueryContext(ctx, `
		SELECT instance_id,
		       COUNT(*) FILTER (WHERE status = 'pending'),
		       COUNT(*) FILTER (WHERE status = 'failed')
		FROM fz_webhook_outbox WHERE NOT global GROUP BY instance_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]webhook.Counts{}
	for rows.Next() {
		var id string
		var c webhook.Counts
		if err := rows.Scan(&id, &c.Pending, &c.Failed); err != nil {
			return nil, err
		}
		out[id] = c
	}
	return out, rows.Err()
}

// CountsFor returns how many events wait and how many failed for one instance's webhook.
func (o *Outbox) CountsFor(ctx context.Context, instanceID string) (webhook.Counts, error) {
	var c webhook.Counts
	err := o.s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FILTER (WHERE status = 'pending'), COUNT(*) FILTER (WHERE status = 'failed')
		FROM fz_webhook_outbox WHERE instance_id = $1 AND NOT global`, instanceID).Scan(&c.Pending, &c.Failed)
	return c, err
}

// GlobalCounts returns how many events wait for the global webhook and how many failed.
func (o *Outbox) GlobalCounts(ctx context.Context) (webhook.Counts, error) {
	var c webhook.Counts
	err := o.s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FILTER (WHERE status = 'pending'), COUNT(*) FILTER (WHERE status = 'failed')
		FROM fz_webhook_outbox WHERE global`).Scan(&c.Pending, &c.Failed)
	return c, err
}

// A scope picks the failed events of one instance's webhook (instanceID) or of the global
// webhook (instanceID == ""): in SQL, "global = $g AND ($g OR instance_id = $i)".
func scope(instanceID string) (global bool, id string) { return instanceID == "", instanceID }

// Failed lists failed events, newest first: an instance's (instanceID) or the global webhook's
// (""). The body is left out: the list is for deciding what to do, and the content stays on the
// server.
func (o *Outbox) Failed(ctx context.Context, instanceID string, limit int) ([]webhook.Failure, error) {
	g, id := scope(instanceID)
	rows, err := o.s.db.QueryContext(ctx, `
		SELECT id, instance_id, event_id, event, attempts, last_error, created_at, failed_at
		FROM fz_webhook_outbox WHERE global = $1 AND ($1 OR instance_id = $2) AND status = 'failed'
		ORDER BY id DESC LIMIT $3`, g, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []webhook.Failure{}
	for rows.Next() {
		var f webhook.Failure
		if err := rows.Scan(&f.ID, &f.Instance, &f.EventID, &f.Event, &f.Attempts, &f.LastError, &f.CreatedAt, &f.FailedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// RetryFailed puts failed events of an instance ("" = of the global webhook) back in line (all
// of them when ids is empty) with a fresh set of attempts. It returns how many.
func (o *Outbox) RetryFailed(ctx context.Context, instanceID string, ids []int64) (int64, error) {
	if ids == nil {
		ids = []int64{} // nil would be sent as NULL, and cardinality(NULL) matches nothing
	}
	g, id := scope(instanceID)
	res, err := o.s.db.ExecContext(ctx, `
		UPDATE fz_webhook_outbox SET status = 'pending', attempts = 0, next_attempt_at = now(), failed_at = NULL
		WHERE global = $1 AND ($1 OR instance_id = $2) AND status = 'failed'
		  AND (cardinality($3::bigint[]) = 0 OR id = ANY($3))`,
		g, id, ids)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DiscardFailed deletes failed events of an instance ("" = of the global webhook), all of them
// when ids is empty.
func (o *Outbox) DiscardFailed(ctx context.Context, instanceID string, ids []int64) (int64, error) {
	if ids == nil {
		ids = []int64{} // nil would be sent as NULL, and cardinality(NULL) matches nothing
	}
	g, id := scope(instanceID)
	res, err := o.s.db.ExecContext(ctx, `
		DELETE FROM fz_webhook_outbox
		WHERE global = $1 AND ($1 OR instance_id = $2) AND status = 'failed'
		  AND (cardinality($3::bigint[]) = 0 OR id = ANY($3))`,
		g, id, ids)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
