// Package instance runs one WhatsApp connection (whatsmeow client) per instance and turns
// WhatsApp events into webhook events.
//
// Each instance is isolated: it has its own client, its own lock and its own send pacing,
// so a stuck or banned number never blocks the others.
package instance

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	wastore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"

	"github.com/firezaprepo/firezap-api/internal/auth"
	"github.com/firezaprepo/firezap-api/internal/cloud"
	"github.com/firezaprepo/firezap-api/internal/store"
	"github.com/firezaprepo/firezap-api/internal/webhook"
)

// Status is the connection state of an instance.
type Status string

const (
	StatusDisconnected Status = "disconnected" // not connected (never linked, or connection dropped)
	StatusConnecting   Status = "connecting"   // opening the connection
	StatusQR           Status = "qr"           // waiting for the QR code or pairing code
	StatusConnected    Status = "connected"    // linked and online
	StatusLoggedOut    Status = "logged_out"   // the number was unlinked; a new QR code is needed
)

// Errors returned to the HTTP layer.
var (
	ErrExists        = errors.New("an instance with this id already exists")
	ErrNotConnected  = errors.New("instance is not connected")
	ErrAlreadyLinked = errors.New("instance is already linked to a number")
	// ErrOverLimit is a request larger than the sending limits allow at all (not retryable).
	ErrOverLimit = errors.New("request exceeds the sending limits")
)

// Info is the public view of an instance.
type Info struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status Status `json:"status"`
	// Provider is how the instance reaches WhatsApp: "web" (a linked device, QR code) or
	// "cloud" (Meta's official Cloud API).
	Provider string `json:"provider"`
	Phone    string `json:"phone,omitempty"`
	// ProfileName is the name the linked account shows on WhatsApp (its push name).
	ProfileName string `json:"profileName,omitempty"`
	// BusinessName is set when the linked account is a WhatsApp Business account.
	BusinessName string    `json:"businessName,omitempty"`
	Business     bool      `json:"business"`
	WebhookURL   string    `json:"webhookUrl,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	Sending      SendStats `json:"sending"`
	Settings     Settings  `json:"settings"`
	// Webhook is how many events wait for delivery and how many gave up (filled by the HTTP
	// layer from the outbox).
	Webhook *webhook.Counts `json:"webhook,omitempty"`
	// Cloud is set in Cloud API mode.
	Cloud *CloudSummary `json:"cloud,omitempty"`
}

// QRInfo is the current QR code of an instance waiting to be linked.
type QRInfo struct {
	Status    Status    `json:"status"`
	Code      string    `json:"code,omitempty"`
	ExpiresAt time.Time `json:"expiresAt,omitempty"`
}

type runtime struct {
	mu        sync.Mutex
	rec       store.Instance
	client    *whatsmeow.Client
	status    Status
	qr        string
	qrExpires time.Time

	// Sending: one message at a time per instance, in arrival order (a channel of capacity 1
	// hands the slot to the waiting goroutines first come, first served).
	sendSlot chan struct{}
	queued   atomic.Int32
	limMu    sync.Mutex
	limit    sendLimiter
	// Guarded by limMu too (see daily.go): today's counters, the failure breaker and when the
	// current number was linked.
	today  dayCount
	brk    pause
	linked *time.Time

	// What WhatsApp answered about phone numbers (see recipient.go).
	dirMu sync.Mutex
	dir   directory

	presence presenceTimer // pending "stop typing" per chat (presence.go)
	unread   unreadBook    // received messages not marked as read yet (presence.go)
	photos   photoBook     // profile photo lookups (photo.go)
	calls    callBook      // recent call offers, to decline them by id (calls.go)

	labelCheck atomic.Bool // the labels were checked (and synced if needed) on this connection (labels.go)
	blocks     blockBook   // the blocklist as last seen, to tell who changed (privacy.go)
	optReplies replyGate   // when each contact last got a stop/opt-in confirmation (optout.go)

	cloud *cloudState // set in Cloud API mode (cloud.go); guarded by mu

	optouts   map[string]string // opt-out list: form of a person → chat of the record (optout.go); guarded by mu
	optLoaded bool              // optouts was read from the database; guarded by mu
}

// Manager owns every instance.
type Manager struct {
	store     *store.Store
	container *sqlstore.Container
	hooks     *webhook.Dispatcher
	log       *slog.Logger
	waLog     waLog.Logger
	limits    SendLimits
	daily     DailyLimits
	pace      pacingStore
	sent      sentStore
	labels    labelStore
	cloudDB   cloudStore
	cloudAPI  *cloud.Client
	optDB     optOutStore
	sendLog   sendLogStore
	polls     pollStore
	// sendLogDays is how long the send log is kept; 0 turns it off (sendlog.go).
	sendLogDays int

	mu        sync.RWMutex
	instances map[string]*runtime
}

// NewManager creates the manager. Call Restore to reconnect the instances that were linked.
func NewManager(st *store.Store, container *sqlstore.Container, hooks *webhook.Dispatcher,
	log *slog.Logger, wlog waLog.Logger, limits SendLimits, daily DailyLimits) *Manager {
	m := &Manager{
		store: st, container: container, hooks: hooks, log: log, waLog: wlog,
		limits: limits, daily: daily, instances: map[string]*runtime{},
	}
	if st != nil {
		m.pace, m.sent, m.labels, m.cloudDB, m.optDB, m.sendLog, m.polls = st, st, st, st, st, st, st
	}
	return m
}

func (m *Manager) newRuntime(rec store.Instance, status Status) *runtime {
	return &runtime{rec: rec, status: status, sendSlot: make(chan struct{}, 1), limit: sendLimiter{limits: m.limits}, linked: rec.LinkedAt}
}

// Restore loads every instance and reconnects the ones that are linked to a number, so a
// server restart does not require scanning the QR code again.
func (m *Manager) Restore(ctx context.Context) error {
	recs, err := m.store.List(ctx)
	if err != nil {
		return err
	}
	for _, rec := range recs {
		rt := m.newRuntime(rec, StatusDisconnected)
		m.mu.Lock()
		m.instances[rec.ID] = rt
		m.mu.Unlock()
		if rec.DeviceJID == "" {
			continue
		}
		jid, err := types.ParseJID(rec.DeviceJID)
		if err != nil {
			m.log.Error("restore: invalid device jid", "instance", rec.ID, "error", err)
			continue
		}
		device, err := m.container.GetDevice(ctx, jid)
		if err != nil || device == nil {
			// The session is gone (for example the number was unlinked while we were offline).
			m.log.Warn("restore: session not found, a new QR code is needed", "instance", rec.ID)
			_ = m.store.SetDevice(ctx, rec.ID, "")
			rt.status = StatusLoggedOut
			continue
		}
		rt.client = m.newClient(rt, device)
		go func(id string, cli *whatsmeow.Client) {
			if err := cli.Connect(); err != nil {
				m.log.Error("restore: connect failed", "instance", id, "error", err)
			}
		}(rec.ID, rt.client)
	}
	m.log.Info("instances restored", "total", len(recs))
	m.restoreCloud(ctx)
	go m.pruneSent()
	go m.pruneSendLog()
	go m.prunePolls()
	return nil
}

func (m *Manager) get(id string) (*runtime, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rt, ok := m.instances[id]
	if !ok {
		return nil, store.ErrNotFound
	}
	return rt, nil
}

// Create registers a new instance and returns its API key. The key is shown only once.
func (m *Manager) Create(ctx context.Context, id, name string) (Info, string, error) {
	if _, err := m.get(id); err == nil {
		return Info{}, "", ErrExists
	}
	key, err := auth.NewKey()
	if err != nil {
		return Info{}, "", err
	}
	rec := store.Instance{ID: id, Name: name, APIKeyHash: auth.HashKey(key), CreatedAt: time.Now()}
	if err := m.store.Create(ctx, rec); err != nil {
		return Info{}, "", err
	}
	rt := m.newRuntime(rec, StatusDisconnected)
	m.mu.Lock()
	m.instances[id] = rt
	m.mu.Unlock()
	return rt.info(), key, nil
}

// RotateKey gives the instance a new API key and returns it; the old key stops working at once.
// The key is shown only here, like on Create: only its hash is stored.
func (m *Manager) RotateKey(ctx context.Context, id string) (string, error) {
	rt, err := m.get(id)
	if err != nil {
		return "", err
	}
	key, err := auth.NewKey()
	if err != nil {
		return "", err
	}
	hash := auth.HashKey(key)
	if err := m.store.SetAPIKeyHash(ctx, id, hash); err != nil {
		return "", err
	}
	rt.mu.Lock()
	rt.rec.APIKeyHash = hash
	rt.mu.Unlock()
	return key, nil
}

// List returns every instance.
func (m *Manager) List() []Info {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Info, 0, len(m.instances))
	now := time.Now()
	for _, rt := range m.instances {
		out = append(out, m.info(rt, now))
	}
	return out
}

// Get returns one instance.
func (m *Manager) Get(id string) (Info, error) {
	rt, err := m.get(id)
	if err != nil {
		return Info{}, err
	}
	return m.info(rt, time.Now()), nil
}

// info is the public view of an instance, with the day's sending.
func (m *Manager) info(rt *runtime, now time.Time) Info {
	// After a restart the day's counters are only read on the first send; read them here too,
	// or the dashboard would show 0 for a day that already has sends. Cheap: it only reaches the
	// database when the day changed.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	m.ensureDay(ctx, rt, now)
	cancel()
	in := rt.info()
	in.Sending.Today = m.dayStats(rt, now)
	return in
}

// linkedAt is when the current number was linked. The caller holds rt.limMu.
func (rt *runtime) linkedAt() *time.Time { return rt.linked }

func (rt *runtime) info() Info {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	in := Info{ID: rt.rec.ID, Name: rt.rec.Name, Status: rt.status, Provider: "web", WebhookURL: rt.rec.WebhookURL, CreatedAt: rt.rec.CreatedAt, Settings: withDefaultWords(rt.rec.Settings)}
	if c := rt.cloud; c != nil {
		in.Provider = "cloud"
		in.Phone = onlyDigits(c.info.DisplayPhoneNumber)
		in.ProfileName, in.BusinessName, in.Business = c.info.VerifiedName, c.info.VerifiedName, true
		in.Cloud = &CloudSummary{PhoneNumberID: c.cfg.PhoneNumberID, WabaID: c.cfg.WabaID, QualityRating: c.info.QualityRating, LastError: c.lastErr}
	} else if rt.client != nil && rt.client.Store.ID != nil {
		in.Phone = rt.client.Store.ID.User
		in.ProfileName = rt.client.Store.PushName
		in.BusinessName = rt.client.Store.BusinessName
		in.Business = in.BusinessName != ""
	}
	in.Sending = rt.sendStats()
	return in
}

func (rt *runtime) sendStats() SendStats {
	rt.limMu.Lock()
	minute, hour := rt.limit.stats(time.Now())
	rt.limMu.Unlock()
	return SendStats{Queued: int(rt.queued.Load()), LastMinute: minute, LastHour: hour}
}

// Connect opens the connection. If the instance is not linked yet, it starts the QR flow:
// read the code with QR (or use Pair for a pairing code).
func (m *Manager) Connect(id string) error {
	rt, err := m.get(id)
	if err != nil {
		return err
	}
	if rt.isCloud() {
		return m.checkCloud(rt) // nothing to open: check that the token still works
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.client != nil && rt.client.IsConnected() {
		return nil
	}
	if rt.client == nil {
		rt.client = m.newClient(rt, m.container.NewDevice())
	}
	cli := rt.client
	if cli.Store.ID != nil {
		rt.status = StatusConnecting
		return cli.Connect()
	}

	qrChan, err := cli.GetQRChannel(context.Background())
	if err != nil {
		return err
	}
	if err := cli.Connect(); err != nil {
		return err
	}
	rt.status = StatusConnecting
	go m.watchQR(rt, qrChan)
	return nil
}

func (m *Manager) watchQR(rt *runtime, qrChan <-chan whatsmeow.QRChannelItem) {
	for item := range qrChan {
		rt.mu.Lock()
		switch item.Event {
		case whatsmeow.QRChannelEventCode:
			rt.status = StatusQR
			rt.qr = item.Code
			rt.qrExpires = time.Now().Add(item.Timeout)
		case whatsmeow.QRChannelSuccess.Event:
			rt.qr = ""
		default: // timeout or error: the code expired without being scanned
			rt.qr = ""
			if rt.status != StatusConnected {
				rt.status = StatusDisconnected
			}
		}
		status, id := rt.status, rt.rec.ID
		rt.mu.Unlock()
		if item.Event == whatsmeow.QRChannelEventCode {
			m.emit(rt, "connection.update", map[string]any{"status": status})
		} else if item.Event != whatsmeow.QRChannelSuccess.Event {
			m.log.Info("qr flow ended without linking", "instance", id, "reason", item.Event)
			m.emit(rt, "connection.update", map[string]any{"status": status, "reason": item.Event})
		}
	}
}

// QR returns the current QR code of an instance waiting to be linked.
func (m *Manager) QR(id string) (QRInfo, error) {
	rt, err := m.get(id)
	if err != nil {
		return QRInfo{}, err
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.cloud != nil {
		return QRInfo{}, fmt.Errorf("%w: a Cloud API number has no QR code", ErrCloudUnsupported)
	}
	q := QRInfo{Status: rt.status}
	if rt.status == StatusQR && rt.qr != "" {
		q.Code, q.ExpiresAt = rt.qr, rt.qrExpires
	}
	return q, nil
}

// Pair links the instance with an 8-character pairing code instead of the QR code. The user
// types the code on the phone: WhatsApp > Linked devices > Link with phone number.
func (m *Manager) Pair(ctx context.Context, id, phone string) (string, error) {
	jid, err := ParseRecipient(phone)
	if err != nil || jid.Server != types.DefaultUserServer {
		return "", ErrInvalidRecipient
	}
	rt, err := m.get(id)
	if err != nil {
		return "", err
	}
	if rt.isCloud() {
		return "", fmt.Errorf("%w: a Cloud API number has no pairing code", ErrCloudUnsupported)
	}
	rt.mu.Lock()
	linked := rt.client != nil && rt.client.Store.ID != nil
	rt.mu.Unlock()
	if linked {
		return "", ErrAlreadyLinked
	}
	if err := m.Connect(id); err != nil {
		return "", err
	}
	// WhatsApp only accepts the pairing request once the connection reaches the QR stage.
	deadline := time.Now().Add(15 * time.Second)
	for {
		rt.mu.Lock()
		ready, cli := rt.status == StatusQR, rt.client
		rt.mu.Unlock()
		if ready {
			return cli.PairPhone(ctx, jid.User, true, whatsmeow.PairClientChrome, "Chrome (Linux)")
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("timed out waiting for the connection to be ready for pairing: %w", context.DeadlineExceeded)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// Logout unlinks the number. A new QR code is needed to use the instance again.
func (m *Manager) Logout(ctx context.Context, id string) error {
	rt, err := m.get(id)
	if err != nil {
		return err
	}
	if rt.isCloud() {
		return m.RemoveCloud(ctx, id) // the Cloud API number stops being used by this instance
	}
	rt.mu.Lock()
	cli := rt.client
	rt.client, rt.status, rt.qr = nil, StatusLoggedOut, ""
	rt.mu.Unlock()
	if cli != nil {
		if cli.Store.ID != nil && cli.IsConnected() {
			if err := cli.Logout(ctx); err != nil {
				m.log.Warn("logout: whatsapp did not confirm, removing the session locally", "instance", id, "error", err)
				_ = cli.Store.Delete(ctx)
			}
		} else if cli.Store.ID != nil {
			_ = cli.Store.Delete(ctx)
		}
		cli.Disconnect()
	}
	if err := m.store.SetDevice(ctx, id, ""); err != nil {
		return err
	}
	m.forgetLabels(id)
	m.emit(rt, "connection.update", map[string]any{"status": StatusLoggedOut})
	return nil
}

// Delete unlinks the number and removes the instance.
func (m *Manager) Delete(ctx context.Context, id string) error {
	if err := m.Logout(ctx, id); err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if err := m.store.Delete(ctx, id); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.instances, id)
	m.mu.Unlock()
	m.hooks.Monitor().Forget(id)
	return nil
}

// Webhook returns the instance's webhook URL and whether it has a secret.
func (m *Manager) Webhook(id string) (string, bool, error) {
	rt, err := m.get(id)
	if err != nil {
		return "", false, err
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.rec.WebhookURL, rt.rec.WebhookSecret != "", nil
}

// SetWebhook changes where the instance sends its events. An empty secret generates one.
func (m *Manager) SetWebhook(ctx context.Context, id, url, secret string) (string, error) {
	rt, err := m.get(id)
	if err != nil {
		return "", err
	}
	if url != "" && secret == "" {
		if secret, err = auth.NewSecret(); err != nil {
			return "", err
		}
	}
	if err := m.store.SetWebhook(ctx, id, url, secret); err != nil {
		return "", err
	}
	rt.mu.Lock()
	rt.rec.WebhookURL, rt.rec.WebhookSecret = url, secret
	rt.mu.Unlock()
	return secret, nil
}

// SendText sends a text message, optionally as a reply (quote may be nil) and mentioning group
// members, and returns the WhatsApp message ID. It goes through the instance's send queue and
// limits.
func (m *Manager) SendText(ctx context.Context, id, to, text string, quote *Quote, mentions Mentions) (Sent, error) {
	if rt, ok := m.cloudRuntime(id); ok {
		return m.cloudText(ctx, rt, to, text, quote, mentions)
	}
	jid, err := ParseRecipient(to)
	if err != nil {
		return Sent{}, err
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return Sent{}, err
	}
	if jid, err = m.recipient(ctx, rt, cli, jid); err != nil {
		return Sent{}, err
	}
	ci, err := quoteContext(cli, jid, quote)
	if err != nil {
		return Sent{}, err
	}
	if ci, err = m.withMentions(ctx, cli, jid, ci, mentions); err != nil {
		return Sent{}, err
	}
	msgID, err := m.pacedNew(ctx, rt, cli, jid, withContext(&waE2E.Message{Conversation: proto.String(text)}, ci))
	return Sent{ID: msgID, To: jid.String()}, err
}

// Sent is the answer to a send: the WhatsApp message id and the account it went to (for a
// phone number, the form WhatsApp actually has — see recipient.go).
type Sent struct {
	ID string `json:"id"`
	To string `json:"to"`
}

// connected returns an instance whose number is linked and online.
func (m *Manager) connected(id string) (*runtime, *whatsmeow.Client, error) {
	rt, err := m.get(id)
	if err != nil {
		return nil, nil, err
	}
	rt.mu.Lock()
	cli, isCloud := rt.client, rt.cloud != nil
	rt.mu.Unlock()
	if isCloud {
		return nil, nil, ErrCloudUnsupported // everything that needs a linked device
	}
	if cli == nil || !cli.IsConnected() || !cli.IsLoggedIn() {
		return nil, nil, ErrNotConnected
	}
	return rt, cli, nil
}

// paced sends a message through the instance's queue: one at a time, in arrival order, and
// within the sending limits (SEND_MIN_INTERVAL_MS, SEND_MAX_PER_MINUTE, SEND_MAX_PER_HOUR), so
// every kind of message shares one pace. It never waits past the request's deadline: when the
// queue is full or the limits would hold the message too long, it returns a *RateLimitError
// and nothing is sent.
func (m *Manager) paced(ctx context.Context, rt *runtime, cli *whatsmeow.Client, jid types.JID, msg *waE2E.Message) (string, error) {
	return m.send(ctx, rt, cli, jid, msg, false)
}

// pacedNew is paced for a new message (text or media), which may open a chat with someone the
// number never talked to: that counts against SEND_NEW_CHAT_SCHEDULE. Reactions, edits and
// deletions use paced: they always refer to an existing conversation.
func (m *Manager) pacedNew(ctx context.Context, rt *runtime, cli *whatsmeow.Client, jid types.JID, msg *waE2E.Message, extra ...whatsmeow.SendRequestExtra) (string, error) {
	return m.send(ctx, rt, cli, jid, msg, true, extra...)
}

func (m *Manager) send(ctx context.Context, rt *runtime, cli *whatsmeow.Client, jid types.JID, msg *waE2E.Message, opener bool, extra ...whatsmeow.SendRequestExtra) (string, error) {
	kind := Describe(msg).Kind
	if opener {
		if err := m.checkOptOut(ctx, rt, chatForms(ctx, cli, jid)); err != nil {
			m.logSend(ctx, rt, SendEntry{Chat: jid.ToNonAD().String(), Kind: kind, Status: "blocked", Error: "opt-out"})
			return "", err
		}
	}
	newChat := opener && m.isNewChat(ctx, rt, cli, jid)
	var id string
	err := m.gate(ctx, rt, 1, newChat, func() error {
		resp, err := cli.SendMessage(ctx, jid, msg, extra...)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrSendFailed, err)
		}
		id = resp.ID
		return nil
	})
	switch {
	case err == nil:
		m.logSend(ctx, rt, SendEntry{MessageID: id, Chat: jid.ToNonAD().String(), Kind: kind, Status: "sent"})
	case errors.Is(err, ErrSendFailed):
		m.logSend(ctx, rt, SendEntry{Chat: jid.ToNonAD().String(), Kind: kind, Status: "failed", Error: err.Error()})
	}
	if err == nil && opener {
		m.markChats(rt, chatForms(ctx, cli, jid)...)
		m.rememberSent(rt, id, jid.String()) // so it can be edited or deleted by id alone
	}
	return id, err
}

// throttled runs an action that WhatsApp counts as activity of the number (a message, or a
// group change) through the instance's queue and limits. units is how many messages it is
// worth: adding 20 people to a group counts as 20.
func (m *Manager) throttled(ctx context.Context, rt *runtime, units int, action func() error) error {
	return m.gate(ctx, rt, units, false, action)
}

// lookupPaced runs a lookup (not a message) through the send queue and the per-minute and per-hour
// pace, so WhatsApp is not hammered with queries, but it does not count against the daily
// limits nor trip the pause after failures: nothing is delivered to anyone.
func (m *Manager) lookupPaced(ctx context.Context, rt *runtime, units int, action func() error) error {
	return m.run(ctx, rt, units, false, false, action)
}

// gate is throttled, also told whether the request opens a chat with someone new.
func (m *Manager) gate(ctx context.Context, rt *runtime, units int, newChat bool, action func() error) error {
	return m.run(ctx, rt, units, newChat, true, action)
}

// run queues an action within the instance's limits; message = false is a lookup (see lookupPaced).
func (m *Manager) run(ctx context.Context, rt *runtime, units int, newChat, message bool, action func() error) error {
	rt.limMu.Lock()
	fits := rt.limit.fits(units)
	rt.limMu.Unlock()
	if !fits {
		return fmt.Errorf("%w: this request counts as %d messages, more than SEND_MAX_PER_MINUTE or SEND_MAX_PER_HOUR allow", ErrOverLimit, units)
	}
	queued := int(rt.queued.Add(1))
	defer rt.queued.Add(-1)
	if m.limits.QueueMax > 0 && queued > m.limits.QueueMax {
		return &RateLimitError{Reason: "the send queue of this instance is full", RetryAfter: m.backlog(rt, queued)}
	}
	select {
	case rt.sendSlot <- struct{}{}:
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return &RateLimitError{Reason: "the send queue of this instance is busy", RetryAfter: m.backlog(rt, int(rt.queued.Load()))}
		}
		return ctx.Err()
	}
	defer func() { <-rt.sendSlot }()

	now := time.Now()
	m.ensureDay(ctx, rt, now)
	rt.limMu.Lock()
	if message {
		if err := m.dailyCheck(rt, now, units, newChat); err != nil {
			rt.limMu.Unlock()
			return err
		}
	}
	at := rt.limit.nextFor(now, units)
	rt.limMu.Unlock()
	if wait := time.Until(at); wait > 0 {
		if deadline, ok := ctx.Deadline(); ok && at.After(deadline) {
			return &RateLimitError{Reason: "the sending limit of this instance was reached", RetryAfter: wait}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
	err := action()
	// Counted even when it failed: WhatsApp may have received it, and a number that is failing
	// should slow down, not speed up.
	sentAt := time.Now()
	rt.limMu.Lock()
	rt.limit.recordN(sentAt, units)
	rt.limMu.Unlock()
	if message {
		m.countSent(ctx, rt, sentAt, units, newChat)
		m.noteResult(rt, err)
	}
	return err
}

// backlog estimates how long the messages waiting in the queue will take to go.
func (m *Manager) backlog(rt *runtime, waiting int) time.Duration {
	rt.limMu.Lock()
	wait := time.Until(rt.limit.next(time.Now()))
	rt.limMu.Unlock()
	wait += time.Duration(waiting) * m.limits.MinInterval
	if wait < time.Second {
		wait = time.Second
	}
	return wait
}

// Shutdown closes every connection without unlinking the numbers.
func (m *Manager) Shutdown() {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, rt := range m.instances {
		rt.mu.Lock()
		if rt.client != nil {
			rt.client.Disconnect()
		}
		rt.mu.Unlock()
	}
}

func (m *Manager) newClient(rt *runtime, device *wastore.Device) *whatsmeow.Client {
	cli := whatsmeow.NewClient(device, m.waLog.Sub(rt.rec.ID))
	// Labels come only from app state events, including the ones of the first (full) sync.
	cli.EmitAppStateEventsOnFullSync = true
	cli.AddEventHandler(func(evt any) { m.handle(rt, cli, evt) })
	return cli
}

func (m *Manager) emit(rt *runtime, name string, data any) {
	rt.mu.Lock()
	target := webhook.Target{URL: rt.rec.WebhookURL, Secret: rt.rec.WebhookSecret}
	id := rt.rec.ID
	rt.mu.Unlock()
	m.hooks.Send(target, webhook.Event{Event: name, Instance: id, Timestamp: time.Now().UTC(), Data: data})
}

func (m *Manager) setStatus(rt *runtime, s Status) {
	rt.mu.Lock()
	changed := rt.status != s
	rt.status = s
	rt.mu.Unlock()
	if changed {
		m.emit(rt, "connection.update", map[string]any{"status": s})
	}
}

// lidsOf returns the LID ↔ phone map of a client, or nil.
func lidsOf(cli *whatsmeow.Client) lidLookup {
	if cli == nil || cli.Store == nil || cli.Store.LIDs == nil {
		return nil
	}
	return cli.Store.LIDs
}

func (m *Manager) handle(rt *runtime, cli *whatsmeow.Client, evt any) {
	if rt.isCloud() {
		return // a device client left from before the instance moved to the Cloud API
	}
	switch e := evt.(type) {
	case *events.CallOffer, *events.CallOfferNotice, *events.CallAccept, *events.CallReject, *events.CallTerminate:
		m.handleCall(rt, evt)
	case *events.LabelEdit, *events.LabelAssociationChat, *events.LabelAssociationMessage, *events.AppStateSyncComplete:
		m.handleLabel(rt, cli, evt)
	case *events.Archive, *events.Pin, *events.Mute, *events.MarkChatAsRead, *events.DeleteChat, *events.ClearChat:
		m.handleChatSetting(rt, cli, evt)
	case *events.Blocklist:
		m.handleBlocklist(rt, cli, e)
	case *events.PrivacySettings:
		m.handlePrivacy(rt, cli, e)
	case *events.PairSuccess:
		m.forgetLabels(rt.rec.ID) // a new number: the labels of the previous one do not apply
		rt.blocks.forget()
		if err := m.store.SetDevice(context.Background(), rt.rec.ID, e.ID.String()); err != nil {
			m.log.Error("pair: could not save the linked device", "instance", rt.rec.ID, "error", err)
		}
		linked := time.Now()
		rt.limMu.Lock()
		rt.linked = &linked // a new link starts the daily allowance from day 0
		rt.limMu.Unlock()
		m.log.Info("instance linked", "instance", rt.rec.ID, "phone", e.ID.User)
	case *events.Connected:
		m.setStatus(rt, StatusConnected)
		m.maybeSyncLabels(rt, cli)
		go m.primeBlocklist(rt, cli)
	case *events.Disconnected:
		// whatsmeow reconnects by itself; the status is updated again on Connected.
		m.setStatus(rt, StatusDisconnected)
	case *events.StreamReplaced:
		m.log.Warn("connection replaced by another session", "instance", rt.rec.ID)
		m.setStatus(rt, StatusDisconnected)
	case *events.LoggedOut:
		m.log.Warn("number unlinked from the phone", "instance", rt.rec.ID, "reason", e.Reason.String())
		rt.mu.Lock()
		rt.client = nil
		rt.mu.Unlock()
		_ = m.store.SetDevice(context.Background(), rt.rec.ID, "")
		m.forgetLabels(rt.rec.ID)
		rt.blocks.forget()
		rt.limMu.Lock()
		rt.linked = nil
		rt.limMu.Unlock()
		m.setStatus(rt, StatusLoggedOut)
	case *events.Message:
		if e.Message.GetPollUpdateMessage() != nil {
			go m.pollVote(rt, cli, e) // encrypted: decrypted and sent as poll.vote
			return
		}
		d := Describe(e.Message)
		if !d.Deliver {
			return // encryption or protocol plumbing: nothing a person sees (see Describe)
		}
		ctx, lids := context.Background(), lidsOf(cli)
		data := map[string]any{
			"id":        e.Info.ID,
			"chat":      e.Info.Chat.String(),
			"sender":    e.Info.Sender.String(),
			"senderPn":  phoneJID(ctx, lids, e.Info.Sender, e.Info.SenderAlt),
			"fromMe":    e.Info.IsFromMe,
			"isGroup":   e.Info.IsGroup,
			"chatType":  ChatType(e.Info.Chat),
			"pushName":  e.Info.PushName,
			"timestamp": e.Info.Timestamp.UTC(),
			"type":      d.Kind,
			"text":      d.Text,
		}
		if d.Media != nil {
			data["media"] = d.Media // download with POST /instances/{id}/media/download
		}
		if len(d.Contacts) > 0 {
			data["contacts"] = d.Contacts
		}
		if d.Location != nil {
			data["location"] = d.Location
		}
		if d.Poll != nil {
			data["poll"] = d.Poll
			go m.savePoll(rt, store.Poll{MessageID: e.Info.ID, Chat: e.Info.Chat.String(), Name: d.Poll.Name, Options: d.Poll.Options})
		}
		if d.RawType != "" {
			data["rawType"] = d.RawType
		}
		if ChatType(e.Info.Chat) == "private" {
			// In a private chat the chat is the other person: the sender when they wrote to us,
			// the recipient when the message was sent from this number.
			alt := e.Info.SenderAlt
			if e.Info.IsFromMe {
				alt = e.Info.RecipientAlt
			}
			data["chatPn"] = phoneJID(ctx, lids, e.Info.Chat, alt)
			// Whoever wrote to us, or got a message typed on the phone, is not a stranger.
			forms := chatForms(ctx, cli, e.Info.Chat)
			if pn, _ := data["chatPn"].(string); pn != "" {
				forms = append(forms, pn)
			}
			m.markChats(rt, forms...)
			if !e.Info.IsFromMe && d.Kind == "text" && d.Text != "" {
				chat, alt := e.Info.Chat.ToNonAD().String(), ""
				if pn, _ := data["chatPn"].(string); pn != "" && pn != chat {
					chat, alt = pn, chat // the phone number is the record, the LID the other form
				}
				go m.stopWord(rt, chat, alt, d.Text, func(ctx context.Context, text string) error {
					to, err := types.ParseJID(chat)
					if err != nil {
						return err
					}
					_, err = m.paced(ctx, rt, cli, to, &waE2E.Message{Conversation: proto.String(text)})
					return err
				})
			}
		}
		if d.Target != "" {
			data["target"] = d.Target
		}
		if q := quotedOf(e.Message); q != nil {
			data["replyTo"] = q // this message answers an earlier one
		}
		// Remember what was received, so POST /chats/read can mark the chat; a message sent
		// from this number means the chat was answered, and the phone marked it read.
		if e.Info.IsFromMe {
			if k := d.Kind; k != "reaction" && k != "revoke" && k != "edit" {
				m.rememberSent(rt, e.Info.ID, e.Info.Chat.String()) // typed on the phone
			}
			rt.unread.forget(e.Info.Chat.String())
			if ChatType(e.Info.Chat) == "private" {
				for _, f := range chatForms(ctx, cli, e.Info.Chat) {
					rt.unread.forget(f) // the same person may be recorded by phone number or LID
				}
			}
		} else if t := ChatType(e.Info.Chat); (t == "private" || t == "group") && d.Kind != "reaction" {
			rt.unread.add(e.Info.Chat.String(), unreadMsg{id: e.Info.ID, sender: e.Info.Sender.ToNonAD(), at: e.Info.Timestamp})
		}
		m.emit(rt, "message.received", data)
	case *events.HistorySync:
		// Right after linking, the phone sends its chat history: those conversations already
		// exist, so messages to them are not first contacts.
		var chats []string
		for _, c := range e.Data.GetConversations() {
			if jid, err := types.ParseJID(c.GetID()); err == nil && (jid.Server == types.DefaultUserServer || jid.Server == types.HiddenUserServer) {
				chats = append(chats, jid.ToNonAD().String())
			}
		}
		m.markChats(rt, chats...)
	case *events.GroupInfo:
		c := groupChange{Chat: e.JID.String(), JoinReason: e.JoinReason,
			Join: jidStrings(e.Join), Leave: jidStrings(e.Leave), Promote: jidStrings(e.Promote), Demote: jidStrings(e.Demote),
			InviteReset: e.NewInviteLink != nil}
		if e.Sender != nil {
			c.Sender = jidString(*e.Sender)
		}
		if e.SenderPN != nil {
			c.SenderPn = jidString(*e.SenderPN)
		}
		if e.Name != nil {
			c.Name = &e.Name.Name
		}
		if e.Topic != nil {
			c.Description = &e.Topic.Topic
		}
		if e.Announce != nil {
			c.Announce = &e.Announce.IsAnnounce
		}
		if e.Locked != nil {
			c.Locked = &e.Locked.IsLocked
		}
		m.emit(rt, "group.update", c.data())
	case *events.JoinedGroup:
		c := groupChange{Chat: e.JID.String(), Name: &e.Name, JoinReason: e.Reason, Joined: true}
		if e.Sender != nil {
			c.Sender = jidString(*e.Sender)
		}
		if e.SenderPN != nil {
			c.SenderPn = jidString(*e.SenderPN)
		}
		m.emit(rt, "group.update", c.data())
	case *events.Receipt:
		if e.IsFromMe && (e.Type == types.ReceiptTypeRead || e.Type == types.ReceiptTypeReadSelf) {
			rt.unread.forget(e.Chat.String()) // read on the phone or another device
		}
		var status string
		switch e.Type {
		case types.ReceiptTypeDelivered:
			status = "delivered"
		case types.ReceiptTypeRead:
			status = "read"
		case types.ReceiptTypePlayed:
			status = "played" // a voice note or video was played
		default:
			return
		}
		ctx, lids := context.Background(), lidsOf(cli)
		data := map[string]any{
			"ids":       e.MessageIDs,
			"chat":      e.Chat.String(),
			"status":    status,
			"timestamp": e.Timestamp.UTC(),
		}
		if e.IsGroup {
			// In a group every participant sends their own receipt.
			data["participant"] = e.Sender.ToNonAD().String()
			data["participantPn"] = phoneJID(ctx, lids, e.Sender, e.SenderAlt)
		} else {
			data["chatPn"] = phoneJID(ctx, lids, e.Chat, e.SenderAlt)
		}
		if !e.IsFromMe {
			ids := make([]string, len(e.MessageIDs))
			for n, mid := range e.MessageIDs {
				ids[n] = string(mid)
			}
			m.updateSends(rt, ids, status, "")
		}
		m.emit(rt, "message.status", data)
	}
}
