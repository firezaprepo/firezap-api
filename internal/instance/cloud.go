package instance

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types"

	"github.com/firezaprepo/firezap-api/internal/auth"
	"github.com/firezaprepo/firezap-api/internal/cloud"
	"github.com/firezaprepo/firezap-api/internal/store"
)

// Cloud API mode: the instance uses a phone number of Meta's official WhatsApp Business
// Platform instead of a linked device. The same routes send and receive; what the Cloud API
// does not offer (groups, labels, calls, editing…) answers ErrCloudUnsupported.

// Cloud API errors returned to the HTTP layer.
var (
	// ErrCloudUnsupported is an action the Cloud API does not offer.
	ErrCloudUnsupported = errors.New("this is not available for an instance in Cloud API mode")
	// ErrNotCloud is a Cloud API action asked of an instance in Web mode.
	ErrNotCloud = errors.New("this instance is not in Cloud API mode")
	// ErrCloudConfig is a configuration Meta refused, or one that is incomplete.
	ErrCloudConfig = errors.New("invalid Cloud API configuration")
	// ErrOutsideWindow is a free-form message to a contact who last wrote more than 24 hours
	// ago: the Cloud API would accept it and then fail to deliver it.
	ErrOutsideWindow = errors.New("outside the 24-hour customer service window: the contact last wrote more than 24 hours ago, so only a template can be delivered (POST /instances/{id}/messages/template)")
	// ErrInvalidTemplate is a template request that cannot work.
	ErrInvalidTemplate = errors.New("invalid template")
	// ErrCloudLocked is an instance whose access token and app secret could not be decrypted
	// at start (FZ_DATA_KEY changed or is missing): nothing works until they are set again.
	ErrCloudLocked = errors.New("the access token and app secret of this instance cannot be decrypted with this server's FZ_DATA_KEY: set them again with PUT /instances/{id}/cloud")
)

// serviceWindow is how long after a contact's last message free-form messages are delivered.
const serviceWindow = 24 * time.Hour

// windowRetention is how long the time of a contact's last message is kept.
const windowRetention = 30 * 24 * time.Hour

// cloudStore keeps Cloud API configurations and service windows (store.Store).
type cloudStore interface {
	CloudConfigs(ctx context.Context) (map[string]store.CloudConfig, error)
	SetCloud(ctx context.Context, id string, c store.CloudConfig) error
	DeleteCloud(ctx context.Context, id string) error
	TouchWindow(ctx context.Context, id, chat string, at time.Time) error
	LastInbound(ctx context.Context, id string, chats []string) (time.Time, bool, error)
	PruneWindows(ctx context.Context, before time.Time) (int64, error)
}

// cloudState is the Cloud API side of a runtime, guarded by runtime.mu.
type cloudState struct {
	cfg       store.CloudConfig
	info      cloud.PhoneInfo
	checkedAt time.Time
	lastErr   string
	seen      seenBook // message ids already delivered (Meta may send a webhook twice)
}

// CloudSummary is shown in Info for an instance in Cloud API mode.
type CloudSummary struct {
	PhoneNumberID string `json:"phoneNumberId"`
	WabaID        string `json:"wabaId,omitempty"`
	QualityRating string `json:"qualityRating,omitempty"`
	LastError     string `json:"lastError,omitempty"`
}

// CloudSetup configures an instance for the Cloud API. Empty AccessToken or AppSecret keep the
// stored ones (to change only one of them).
type CloudSetup struct {
	PhoneNumberID string
	WabaID        string
	AccessToken   string
	AppSecret     string
	GraphVersion  string
}

// CloudView is the Cloud API configuration as the API shows it: never the access token nor the
// app secret, only whether they are set.
type CloudView struct {
	PhoneNumberID  string    `json:"phoneNumberId"`
	WabaID         string    `json:"wabaId,omitempty"`
	GraphVersion   string    `json:"graphVersion"`
	DisplayPhone   string    `json:"displayPhoneNumber,omitempty"`
	VerifiedName   string    `json:"verifiedName,omitempty"`
	QualityRating  string    `json:"qualityRating,omitempty"`
	AccessTokenSet bool      `json:"accessTokenSet"`
	AppSecretSet   bool      `json:"appSecretSet"`
	VerifyToken    string    `json:"verifyToken"`
	WebhookPath    string    `json:"webhookPath"` // the callback URL is PUBLIC_URL + this path
	CheckedAt      time.Time `json:"checkedAt,omitzero"`
	LastError      string    `json:"lastError,omitempty"`
}

// WithCloud sets the Graph API client used by instances in Cloud API mode.
func (m *Manager) WithCloud(c *cloud.Client) *Manager {
	m.cloudAPI = c
	return m
}

// isCloud reports whether the instance is in Cloud API mode.
func (rt *runtime) isCloud() bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.cloud != nil
}

// cloudRuntime returns the instance when it exists and is in Cloud API mode.
func (m *Manager) cloudRuntime(id string) (*runtime, bool) {
	rt, err := m.get(id)
	if err != nil || !rt.isCloud() {
		return nil, false
	}
	return rt, true
}

// account returns what the Graph API client needs to act for the instance.
func (rt *runtime) account() (cloud.Account, error) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.cloud == nil {
		return cloud.Account{}, ErrNotCloud
	}
	c := rt.cloud.cfg
	if c.SecretsErr != nil {
		return cloud.Account{}, ErrCloudLocked
	}
	return cloud.Account{PhoneNumberID: c.PhoneNumberID, Token: c.AccessToken, Version: c.GraphVersion}, nil
}

func (m *Manager) restoreCloud(ctx context.Context) {
	if m.cloudDB == nil {
		return
	}
	cfgs, err := m.cloudDB.CloudConfigs(ctx)
	if err != nil {
		m.log.Error("restore: read Cloud API configurations", "error", err)
		return
	}
	for id, cfg := range cfgs {
		rt, err := m.get(id)
		if err != nil {
			continue
		}
		if cfg.SecretsErr != nil {
			m.log.Error("restore: Cloud API secrets cannot be decrypted; set the access token and app secret again",
				"instance", id, "error", cfg.SecretsErr)
			rt.mu.Lock()
			rt.cloud = &cloudState{cfg: cfg, lastErr: ErrCloudLocked.Error()}
			rt.status = StatusDisconnected
			rt.mu.Unlock()
			continue
		}
		rt.mu.Lock()
		rt.cloud = &cloudState{cfg: cfg}
		rt.status = StatusConnecting
		rt.mu.Unlock()
		go m.checkCloud(rt)
	}
	if len(cfgs) > 0 {
		m.log.Info("cloud api instances restored", "total", len(cfgs))
	}
	go m.pruneWindows()
}

// checkCloud reads the number's details from Meta: it proves the token still works and keeps
// the name and quality rating shown up to date.
func (m *Manager) checkCloud(rt *runtime) error {
	acct, err := rt.account()
	if err != nil {
		return err // ErrCloudLocked: Meta cannot be asked without the token
	}
	if m.cloudAPI == nil {
		return fmt.Errorf("%w: the Cloud API client is not configured", ErrCloudConfig)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	info, err := m.cloudAPI.PhoneNumber(ctx, acct)
	rt.mu.Lock()
	if rt.cloud != nil {
		rt.cloud.checkedAt = time.Now().UTC()
		if err == nil {
			rt.cloud.info, rt.cloud.lastErr = info, ""
		} else {
			rt.cloud.lastErr = err.Error()
		}
	}
	rt.mu.Unlock()
	if err != nil {
		m.log.Warn("cloud api: number check failed", "instance", rt.rec.ID, "error", err)
		m.setStatus(rt, StatusDisconnected)
		return err
	}
	m.setStatus(rt, StatusConnected)
	return nil
}

// noteCloudError marks the instance offline when Meta refused its token: every send would fail
// until someone gives it a new one.
func (m *Manager) noteCloudError(rt *runtime, err error) {
	var ce *cloud.Error
	if !errors.As(err, &ce) || !ce.TokenInvalid() {
		return
	}
	rt.mu.Lock()
	if rt.cloud != nil {
		rt.cloud.lastErr = ce.Error()
	}
	rt.mu.Unlock()
	m.setStatus(rt, StatusDisconnected)
}

// ConfigureCloud puts an instance in Cloud API mode, or changes its configuration. Meta is asked
// for the number's details first, so a wrong id or token is refused here, not on the first send.
// An instance in Web mode must not have a linked number (log it out first).
func (m *Manager) ConfigureCloud(ctx context.Context, id string, in CloudSetup) (CloudView, error) {
	rt, err := m.get(id)
	if err != nil {
		return CloudView{}, err
	}
	if m.cloudDB == nil || m.cloudAPI == nil {
		return CloudView{}, fmt.Errorf("%w: Cloud API mode is not available on this server", ErrCloudConfig)
	}
	in.PhoneNumberID, in.WabaID = strings.TrimSpace(in.PhoneNumberID), strings.TrimSpace(in.WabaID)
	in.AccessToken, in.AppSecret = strings.TrimSpace(in.AccessToken), strings.TrimSpace(in.AppSecret)
	in.GraphVersion = strings.TrimSpace(in.GraphVersion)

	rt.mu.Lock()
	var prev *store.CloudConfig
	if rt.cloud != nil {
		c := rt.cloud.cfg
		prev = &c
	}
	linked := rt.client != nil && rt.client.Store.ID != nil
	rt.mu.Unlock()
	if linked {
		return CloudView{}, fmt.Errorf("%w: log the linked number out first (POST /instances/{id}/logout)", ErrAlreadyLinked)
	}

	cfg := store.CloudConfig{PhoneNumberID: in.PhoneNumberID, WabaID: in.WabaID, AccessToken: in.AccessToken,
		AppSecret: in.AppSecret, GraphVersion: in.GraphVersion}
	if prev != nil {
		if cfg.PhoneNumberID == "" {
			cfg.PhoneNumberID = prev.PhoneNumberID
		}
		if cfg.AccessToken == "" {
			cfg.AccessToken = prev.AccessToken
		}
		if cfg.AppSecret == "" {
			cfg.AppSecret = prev.AppSecret
		}
		if cfg.WabaID == "" {
			cfg.WabaID = prev.WabaID
		}
		if cfg.GraphVersion == "" {
			cfg.GraphVersion = prev.GraphVersion
		}
		cfg.VerifyToken = prev.VerifyToken
	}
	switch {
	case !cloud.ValidID(cfg.PhoneNumberID):
		return CloudView{}, fmt.Errorf("%w: phoneNumberId must be the numeric id of the phone number in Meta's WhatsApp Manager", ErrCloudConfig)
	case cfg.WabaID != "" && !cloud.ValidID(cfg.WabaID):
		return CloudView{}, fmt.Errorf("%w: wabaId must be the numeric id of the WhatsApp Business Account", ErrCloudConfig)
	case prev != nil && prev.SecretsErr != nil && (in.AccessToken == "" || in.AppSecret == ""):
		return CloudView{}, fmt.Errorf("%w: the stored access token and app secret cannot be decrypted with this server's FZ_DATA_KEY: send both again", ErrCloudConfig)
	case cfg.AccessToken == "" || len(cfg.AccessToken) > 1024 || strings.ContainsAny(cfg.AccessToken, " \t\r\n"):
		return CloudView{}, fmt.Errorf("%w: accessToken is required (a system user token of the Meta app)", ErrCloudConfig)
	case cfg.AppSecret == "" || len(cfg.AppSecret) > 256 || strings.ContainsAny(cfg.AppSecret, " \t\r\n"):
		return CloudView{}, fmt.Errorf("%w: appSecret is required (the app secret, in the Meta app under App settings, Basic): it checks that webhooks come from Meta", ErrCloudConfig)
	case cfg.GraphVersion != "" && !cloud.ValidVersion(cfg.GraphVersion):
		return CloudView{}, fmt.Errorf("%w: graphVersion must look like v23.0", ErrCloudConfig)
	}
	if cfg.VerifyToken == "" {
		if cfg.VerifyToken, err = auth.NewSecret(); err != nil {
			return CloudView{}, err
		}
	}

	info, err := m.cloudAPI.PhoneNumber(ctx, cloud.Account{PhoneNumberID: cfg.PhoneNumberID, Token: cfg.AccessToken, Version: cfg.GraphVersion})
	if err != nil {
		var ce *cloud.Error
		if errors.As(err, &ce) {
			return CloudView{}, fmt.Errorf("%w: Meta refused it: %s", ErrCloudConfig, ce.Message)
		}
		return CloudView{}, err
	}
	if err := m.cloudDB.SetCloud(ctx, id, cfg); err != nil {
		if errors.Is(err, store.ErrPhoneInUse) {
			return CloudView{}, fmt.Errorf("%w: %v", ErrCloudConfig, err)
		}
		return CloudView{}, err
	}

	rt.mu.Lock()
	cli := rt.client
	rt.client, rt.qr = nil, ""
	seen := seenBook{}
	if rt.cloud != nil && prev != nil && prev.PhoneNumberID == cfg.PhoneNumberID {
		seen = rt.cloud.seen
	}
	rt.cloud = &cloudState{cfg: cfg, info: info, checkedAt: time.Now().UTC(), seen: seen}
	rt.mu.Unlock()
	if cli != nil {
		cli.Disconnect() // a QR code flow that was waiting
	}
	if prev == nil || prev.PhoneNumberID != cfg.PhoneNumberID {
		m.forgetLabels(id)
		rt.limMu.Lock()
		now := time.Now()
		rt.linked = &now
		rt.limMu.Unlock()
	}
	m.setStatus(rt, StatusConnected)
	m.log.Info("cloud api configured", "instance", id)
	return m.CloudConfig(id)
}

// CloudConfig shows the Cloud API configuration of an instance.
func (m *Manager) CloudConfig(id string) (CloudView, error) {
	rt, err := m.get(id)
	if err != nil {
		return CloudView{}, err
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.cloud == nil {
		return CloudView{}, ErrNotCloud
	}
	c := rt.cloud
	v := CloudView{PhoneNumberID: c.cfg.PhoneNumberID, WabaID: c.cfg.WabaID, GraphVersion: c.cfg.GraphVersion,
		DisplayPhone: c.info.DisplayPhoneNumber, VerifiedName: c.info.VerifiedName, QualityRating: c.info.QualityRating,
		AccessTokenSet: c.cfg.AccessToken != "", AppSecretSet: c.cfg.AppSecret != "", VerifyToken: c.cfg.VerifyToken,
		WebhookPath: "/cloud/" + rt.rec.ID + "/webhook", CheckedAt: c.checkedAt, LastError: c.lastErr}
	if v.GraphVersion == "" && m.cloudAPI != nil {
		v.GraphVersion = m.cloudAPI.Version
	}
	if v.GraphVersion == "" {
		v.GraphVersion = cloud.DefaultVersion
	}
	return v, nil
}

// RemoveCloud takes an instance out of Cloud API mode: it goes back to Web mode, unlinked.
func (m *Manager) RemoveCloud(ctx context.Context, id string) error {
	rt, err := m.get(id)
	if err != nil {
		return err
	}
	if !rt.isCloud() {
		return ErrNotCloud
	}
	if err := m.cloudDB.DeleteCloud(ctx, id); err != nil {
		return err
	}
	rt.mu.Lock()
	rt.cloud = nil
	rt.mu.Unlock()
	rt.limMu.Lock()
	rt.linked = nil
	rt.limMu.Unlock()
	rt.unread.clear()
	m.setStatus(rt, StatusLoggedOut)
	m.log.Info("cloud api removed", "instance", id)
	return nil
}

func (m *Manager) pruneWindows() {
	if m.cloudDB == nil {
		return
	}
	prune := func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := m.cloudDB.PruneWindows(ctx, time.Now().Add(-windowRetention)); err != nil {
			m.log.Error("cloud api: prune service windows", "error", err)
		}
	}
	prune()
	for range time.Tick(6 * time.Hour) {
		prune()
	}
}

// ── Sending ─────────────────────────────────────────────────────────────────

// cloudTarget turns a recipient into the phone number the Cloud API sends to. It reaches phone
// numbers only: no groups, channels or LIDs.
func cloudTarget(to string) (string, error) {
	jid, err := ParseRecipient(to)
	if err != nil {
		return "", err
	}
	if jid.Server != types.DefaultUserServer || len(jid.User) < 8 || len(jid.User) > 15 || onlyDigits(jid.User) != jid.User {
		return "", fmt.Errorf("%w: in Cloud API mode messages go to phone numbers only (no groups, channels or LIDs)", ErrInvalidRecipient)
	}
	return jid.User, nil
}

// checkWindow refuses a free-form message when the contact is known to have last written more
// than 24 hours ago. A contact never seen (for example one who wrote before the instance was
// configured) is let through: Meta then reports a failed status if the window is closed.
func (m *Manager) checkWindow(ctx context.Context, rt *runtime, digits string) error {
	if m.cloudDB == nil {
		return nil
	}
	at, ok, err := m.cloudDB.LastInbound(ctx, rt.rec.ID, phoneVariants(digits))
	if err != nil {
		m.log.Error("cloud api: read service window", "instance", rt.rec.ID, "error", err)
		return nil
	}
	if ok && time.Since(at) > serviceWindow {
		return ErrOutsideWindow
	}
	return nil
}

// cloudSend posts a message to one phone number. freeForm messages (anything but a template)
// are checked against the 24-hour window first.
func (m *Manager) cloudSend(ctx context.Context, rt *runtime, digits string, payload map[string]any, freeForm, remember bool) (Sent, error) {
	acct, err := rt.account()
	if err != nil {
		return Sent{}, err
	}
	kind := cloudKind(payload)
	if remember { // a new message: reactions are not refused
		if err := m.checkOptOut(ctx, rt, []string{digits + "@" + types.DefaultUserServer}); err != nil {
			m.logSend(ctx, rt, SendEntry{Chat: digits + "@" + types.DefaultUserServer, Kind: kind, Status: "blocked", Error: "opt-out"})
			return Sent{}, err
		}
	}
	if freeForm {
		if err := m.checkWindow(ctx, rt, digits); err != nil {
			return Sent{}, err
		}
	}
	payload["recipient_type"] = "individual"
	payload["to"] = digits
	res, err := m.cloudAPI.Send(ctx, acct, payload)
	sentAt := time.Now()
	rt.limMu.Lock()
	rt.limit.recordN(sentAt, 1) // shown in the dashboard; Meta applies its own limits
	rt.limMu.Unlock()
	m.countSent(ctx, rt, sentAt, 1, false)
	if err != nil {
		m.noteCloudError(rt, err)
		m.logSend(ctx, rt, SendEntry{Chat: digits + "@" + types.DefaultUserServer, Kind: kind, Status: "failed", Error: err.Error()})
		return Sent{}, err
	}
	to := digits
	if res.WaID != "" {
		to = res.WaID
	}
	chat := to + "@" + types.DefaultUserServer
	m.logSend(ctx, rt, SendEntry{MessageID: res.MessageID, Chat: chat, Kind: kind, Status: "sent"})
	if remember {
		m.rememberSent(rt, res.MessageID, chat)
	}
	return Sent{ID: res.MessageID, To: chat}, nil
}

// cloudContext makes a message a reply.
func cloudContext(payload map[string]any, q *Quote) error {
	if q == nil {
		return nil
	}
	if !validMessageID(q.MessageID) {
		return fmt.Errorf("%w: replyTo.messageId is missing or invalid", ErrInvalidMessageRef)
	}
	payload["context"] = map[string]any{"message_id": q.MessageID}
	return nil
}

func (m *Manager) cloudText(ctx context.Context, rt *runtime, to, text string, quote *Quote, mentions Mentions) (Sent, error) {
	digits, err := cloudTarget(to)
	if err != nil {
		return Sent{}, err
	}
	if mentions.All || len(mentions.Numbers) > 0 {
		return Sent{}, fmt.Errorf("%w: mentions are for groups, which the Cloud API does not reach", ErrInvalidMention)
	}
	payload := map[string]any{"type": "text", "text": map[string]any{"body": text, "preview_url": strings.Contains(text, "://")}}
	if err := cloudContext(payload, quote); err != nil {
		return Sent{}, err
	}
	return m.cloudSend(ctx, rt, digits, payload, true, true)
}

func (m *Manager) cloudMedia(ctx context.Context, rt *runtime, to string, out OutgoingMedia) (Sent, error) {
	digits, err := cloudTarget(to)
	if err != nil {
		return Sent{}, err
	}
	if out.Mentions.All || len(out.Mentions.Numbers) > 0 {
		return Sent{}, fmt.Errorf("%w: mentions are for groups, which the Cloud API does not reach", ErrInvalidMention)
	}
	if err := prepareOutgoing(&out); err != nil {
		return Sent{}, err
	}
	payload := map[string]any{"type": out.Kind}
	if err := cloudContext(payload, out.Quote); err != nil {
		return Sent{}, err
	}
	// The opt-out list and the window are checked before the upload, which is the slow part.
	if err := m.checkOptOut(ctx, rt, []string{digits + "@" + types.DefaultUserServer}); err != nil {
		m.logSend(ctx, rt, SendEntry{Chat: digits + "@" + types.DefaultUserServer, Kind: out.Kind, Status: "blocked", Error: "opt-out"})
		return Sent{}, err
	}
	if err := m.checkWindow(ctx, rt, digits); err != nil {
		return Sent{}, err
	}
	acct, err := rt.account()
	if err != nil {
		return Sent{}, err
	}
	mediaID, err := m.cloudAPI.Upload(ctx, acct, out.Data, baseMime(out.Mimetype), out.FileName)
	if err != nil {
		m.noteCloudError(rt, err)
		return Sent{}, err
	}
	obj := map[string]any{"id": mediaID}
	switch out.Kind {
	case "image", "video":
		if out.Caption != "" {
			obj["caption"] = out.Caption
		}
	case "document":
		obj["filename"] = out.FileName
		if out.Caption != "" {
			obj["caption"] = out.Caption
		}
	}
	payload[out.Kind] = obj
	return m.cloudSend(ctx, rt, digits, payload, false, true)
}

func (m *Manager) cloudReaction(ctx context.Context, rt *runtime, r Reaction) (string, error) {
	if !validEmoji(r.Emoji) {
		return "", fmt.Errorf("%w: emoji must be a single emoji (empty removes the reaction)", ErrInvalidReaction)
	}
	if !validMessageID(r.MessageID) {
		return "", fmt.Errorf("%w: messageId is missing or invalid", ErrInvalidMessageRef)
	}
	digits, err := cloudTarget(r.Chat)
	if err != nil {
		return "", err
	}
	payload := map[string]any{"type": "reaction", "reaction": map[string]any{"message_id": r.MessageID, "emoji": r.Emoji}}
	sent, err := m.cloudSend(ctx, rt, digits, payload, true, false)
	return sent.ID, err
}

// Template is an approved message template (the only kind of message the Cloud API delivers
// outside the 24-hour window).
type Template struct {
	Name     string
	Language string
	// Components fill the template's variables, header media and buttons, exactly as the
	// Cloud API documents them (a JSON array). Empty for a template without variables.
	Components json.RawMessage
}

var (
	templateNameRe = regexp.MustCompile(`^[a-z0-9_]{1,512}$`)
	languageRe     = regexp.MustCompile(`^[a-z]{2,3}(_[A-Za-z]{2,4})?$`)
)

// maxComponents bounds the components of a template request.
const maxComponents = 64 << 10

// SendTemplate sends an approved template. Only instances in Cloud API mode have templates.
func (m *Manager) SendTemplate(ctx context.Context, id, to string, t Template) (Sent, error) {
	rt, err := m.get(id)
	if err != nil {
		return Sent{}, err
	}
	if !rt.isCloud() {
		return Sent{}, fmt.Errorf("%w: templates are sent by instances in Cloud API mode only", ErrNotCloud)
	}
	digits, err := cloudTarget(to)
	if err != nil {
		return Sent{}, err
	}
	t.Name, t.Language = strings.TrimSpace(t.Name), strings.TrimSpace(t.Language)
	switch {
	case !templateNameRe.MatchString(t.Name):
		return Sent{}, fmt.Errorf("%w: name must be the template name (lowercase letters, digits and _)", ErrInvalidTemplate)
	case !languageRe.MatchString(t.Language):
		return Sent{}, fmt.Errorf("%w: language must be the template's language code, like pt_BR or en_US", ErrInvalidTemplate)
	case len(t.Components) > maxComponents:
		return Sent{}, fmt.Errorf("%w: components are too large", ErrInvalidTemplate)
	}
	tpl := map[string]any{"name": t.Name, "language": map[string]any{"code": t.Language}}
	if c := strings.TrimSpace(string(t.Components)); c != "" && c != "null" {
		var list []json.RawMessage
		if err := json.Unmarshal(t.Components, &list); err != nil {
			return Sent{}, fmt.Errorf("%w: components must be a JSON array", ErrInvalidTemplate)
		}
		if len(list) > 0 {
			tpl["components"] = list
		}
	}
	return m.cloudSend(ctx, rt, digits, map[string]any{"type": "template", "template": tpl}, false, true)
}

// cloudMarkRead marks messages as read. Marking a message marks every earlier one of the chat,
// so one request for the newest is enough.
func (m *Manager) cloudMarkRead(ctx context.Context, rt *runtime, req ReadRequest) (int, error) {
	digits, err := cloudTarget(req.Chat)
	if err != nil {
		return 0, err
	}
	ids := make([]string, 0, len(req.MessageIDs))
	for _, mid := range req.MessageIDs {
		mid = strings.TrimSpace(mid)
		if !validMessageID(mid) {
			return 0, fmt.Errorf("%w: messageId %q is invalid", ErrInvalidMessageRef, mid)
		}
		ids = append(ids, mid)
	}
	if len(ids) > 0 {
		for _, form := range phoneVariants(digits) {
			rt.unread.forget(form + "@" + types.DefaultUserServer)
		}
	} else {
		for _, form := range phoneVariants(digits) {
			for _, u := range rt.unread.take(form + "@" + types.DefaultUserServer) {
				ids = append(ids, string(u.id))
			}
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	acct, err := rt.account()
	if err != nil {
		return 0, err
	}
	if _, err := m.cloudAPI.Send(ctx, acct, map[string]any{"status": "read", "message_id": ids[len(ids)-1]}); err != nil {
		m.noteCloudError(rt, err)
		return 0, err
	}
	return len(ids), nil
}

// cloudDownload downloads a received file by its media id. The caller must Close the result.
func (m *Manager) cloudDownload(ctx context.Context, rt *runtime, med Media, max int64) (*MediaFile, error) {
	if !cloud.ValidID(med.ID) {
		return nil, fmt.Errorf("%w: id must be the media id received in message.received", ErrInvalidMedia)
	}
	acct, err := rt.account()
	if err != nil {
		return nil, err
	}
	info, err := m.cloudAPI.Media(ctx, acct, med.ID)
	if err != nil {
		var ce *cloud.Error
		if errors.As(err, &ce) && (ce.Status == 404 || ce.Code == 100) {
			return nil, ErrMediaGone
		}
		m.noteCloudError(rt, err)
		return nil, err
	}
	if info.FileSize > max {
		return nil, ErrMediaTooLarge
	}
	tmp, err := os.CreateTemp("", "firezap-media-*")
	if err != nil {
		return nil, err
	}
	out := &MediaFile{File: tmp}
	n, err := m.cloudAPI.Download(ctx, acct, info.URL, tmp, max)
	if err != nil {
		_ = out.Close()
		var ce *cloud.Error
		switch {
		case errors.Is(err, cloud.ErrTooLarge):
			return nil, ErrMediaTooLarge
		case errors.As(err, &ce) && (ce.Status == 404 || ce.Status == 410):
			return nil, ErrMediaGone
		}
		return nil, err
	}
	out.Size = n
	if _, err := tmp.Seek(0, 0); err != nil {
		_ = out.Close()
		return nil, err
	}
	return out, nil
}

// ── Receiving ───────────────────────────────────────────────────────────────

// ErrCloudSignature is a webhook that did not come from Meta (or for an unknown instance).
var ErrCloudSignature = errors.New("invalid webhook signature")

// CloudVerify answers Meta's check when the callback URL is saved in the app: the verify token
// must be the instance's.
func (m *Manager) CloudVerify(id, mode, token string) bool {
	rt, err := m.get(id)
	if err != nil || mode != "subscribe" || token == "" {
		return false
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.cloud != nil && hmac.Equal([]byte(token), []byte(rt.cloud.cfg.VerifyToken))
}

// CloudWebhook handles a webhook Meta sent to an instance's callback URL. The signature is
// checked with that instance's app secret. One Meta app may send the changes of all its numbers
// to one callback URL: each change goes to the instance of its phone number, among those of the
// same app (same app secret).
func (m *Manager) CloudWebhook(id string, body []byte, signature string) error {
	rt, err := m.get(id)
	if err != nil {
		return ErrCloudSignature
	}
	rt.mu.Lock()
	secret := ""
	if rt.cloud != nil {
		secret = rt.cloud.cfg.AppSecret
	}
	rt.mu.Unlock()
	if !cloud.VerifySignature(body, signature, secret) {
		return ErrCloudSignature
	}
	var p cloud.Payload
	if err := json.Unmarshal(body, &p); err != nil {
		m.log.Warn("cloud api: webhook body is not valid JSON", "instance", id)
		return nil // signed by Meta: answering an error would only make it send again
	}
	for _, e := range p.Entry {
		for _, ch := range e.Changes {
			if ch.Field == "message_template_status_update" {
				m.templateStatus(e.ID, secret, ch.Value)
				continue
			}
			if ch.Field != "messages" {
				continue
			}
			target := m.cloudByPhone(ch.Value.Metadata.PhoneNumberID, secret)
			if target == nil {
				m.log.Warn("cloud api: webhook for a phone number no instance of this app uses", "instance", id)
				continue
			}
			m.cloudValue(target, ch.Value)
		}
	}
	return nil
}

// cloudByPhone finds the instance of a phone number id among those of one app.
func (m *Manager) cloudByPhone(phoneNumberID, secret string) *runtime {
	if phoneNumberID == "" {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, rt := range m.instances {
		rt.mu.Lock()
		ok := rt.cloud != nil && rt.cloud.cfg.PhoneNumberID == phoneNumberID && hmac.Equal([]byte(rt.cloud.cfg.AppSecret), []byte(secret))
		rt.mu.Unlock()
		if ok {
			return rt
		}
	}
	return nil
}

// cloudValue turns the messages and statuses of one change into the same events as Web mode.
func (m *Manager) cloudValue(rt *runtime, v cloud.Value) {
	names := map[string]string{}
	for _, c := range v.Contacts {
		names[c.WaID] = c.Profile.Name
	}
	for _, msg := range v.Messages {
		if msg.ID == "" || msg.From == "" {
			continue
		}
		rt.mu.Lock()
		dup := rt.cloud == nil || !rt.cloud.seen.add(msg.ID, time.Now())
		rt.mu.Unlock()
		if dup {
			continue
		}
		data := cloudMessageData(msg, names[msg.From])
		at, _ := data["timestamp"].(time.Time)
		chat, _ := data["chat"].(string)
		if m.cloudDB != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if err := m.cloudDB.TouchWindow(ctx, rt.rec.ID, msg.From, at); err != nil {
				m.log.Error("cloud api: record service window", "instance", rt.rec.ID, "error", err)
			}
			cancel()
		}
		if k, _ := data["type"].(string); k != "reaction" {
			rt.unread.add(chat, unreadMsg{id: types.MessageID(msg.ID), at: at})
		}
		m.emit(rt, "message.received", data)
		if k, _ := data["type"].(string); k == "text" {
			text, _ := data["text"].(string)
			from := msg.From
			go m.stopWord(rt, chat, "", text, func(ctx context.Context, answer string) error {
				_, err := m.cloudSend(ctx, rt, from, map[string]any{"type": "text", "text": map[string]any{"body": answer}}, true, false)
				return err
			})
		}
	}
	for _, st := range v.Statuses {
		if data := cloudStatusData(st); data != nil {
			errText := ""
			if errs, ok := data["errors"].([]CloudErrorInfo); ok && len(errs) > 0 {
				errText = fmt.Sprintf("%d: %s", errs[0].Code, errs[0].Message)
			}
			m.updateSends(rt, []string{st.ID}, st.Status, errText)
			m.emit(rt, "message.status", data)
		}
	}
}

// cloudMessageData builds the message.received event of a Cloud API message, with the same
// fields as in Web mode (private chats only: the Cloud API does not reach groups).
func cloudMessageData(msg cloud.Message, pushName string) map[string]any {
	chat := msg.From + "@" + types.DefaultUserServer
	at := cloud.Time(msg.Timestamp)
	if at.IsZero() {
		at = time.Now().UTC()
	}
	data := map[string]any{
		"id":        msg.ID,
		"chat":      chat,
		"chatPn":    chat,
		"sender":    chat,
		"senderPn":  chat,
		"fromMe":    false,
		"isGroup":   false,
		"chatType":  "private",
		"pushName":  pushName,
		"timestamp": at,
	}
	kind, text := "other", ""
	if mk, med := msg.Media(); med != nil {
		kind, text = mk, med.Caption
		data["media"] = &Media{Kind: mk, Mimetype: med.MimeType, FileName: med.Filename, PTT: mk == "audio" && med.Voice, ID: med.ID}
	} else {
		switch {
		case msg.Text != nil:
			kind, text = "text", msg.Text.Body
		case msg.Reaction != nil:
			kind, text = "reaction", msg.Reaction.Emoji
			data["target"] = msg.Reaction.MessageID
		case msg.Location != nil:
			l := msg.Location
			kind, text = "location", l.Name
			data["location"] = &SharedLocation{Latitude: l.Latitude, Longitude: l.Longitude, Name: l.Name, Address: l.Address, URL: l.URL}
		case len(msg.Contacts) > 0:
			kind = "contact"
			if len(msg.Contacts) > 1 {
				kind = "contacts"
			}
			text = msg.Contacts[0].DisplayName()
			cards := make([]SharedContact, 0, len(msg.Contacts))
			for _, c := range msg.Contacts {
				cards = append(cards, SharedContact{Name: c.DisplayName(), VCard: c.VCard()})
			}
			data["contacts"] = cards
		case msg.Button != nil:
			// A quick reply button of a template.
			kind, text = "button_reply", msg.Button.Text
			data["reply"] = map[string]any{"id": msg.Button.Payload, "title": msg.Button.Text}
		case msg.Interactive != nil && msg.Interactive.ButtonReply != nil:
			b := msg.Interactive.ButtonReply
			kind, text = "button_reply", b.Title
			data["reply"] = map[string]any{"id": b.ID, "title": b.Title}
		case msg.Interactive != nil && msg.Interactive.ListReply != nil:
			l := msg.Interactive.ListReply
			kind, text = "list_reply", l.Title
			reply := map[string]any{"id": l.ID, "title": l.Title}
			if l.Description != "" {
				reply["description"] = l.Description
			}
			data["reply"] = reply
		case msg.Interactive != nil && msg.Interactive.NfmReply != nil:
			f := msg.Interactive.NfmReply
			kind, text = "flow_reply", f.Body
			data["reply"] = map[string]any{"name": f.Name, "response": f.ResponseJSON}
		}
	}
	if kind == "other" && msg.Type != "" {
		data["rawType"] = msg.Type
	}
	data["type"], data["text"] = kind, text
	if msg.Context != nil && msg.Context.ID != "" && kind != "reaction" {
		data["replyTo"] = &QuotedRef{ID: msg.Context.ID}
	}
	if len(msg.Referral) > 0 && string(msg.Referral) != "null" {
		data["referral"] = msg.Referral // the ad or post the person came from
	}
	if len(msg.Errors) > 0 {
		data["errors"] = cloudErrors(msg.Errors)
	}
	return data
}

// cloudStatusData builds the message.status event of a delivery update, or nil to skip it.
func cloudStatusData(st cloud.Status) map[string]any {
	switch st.Status {
	case "sent", "delivered", "read", "failed":
	default:
		return nil
	}
	if st.ID == "" || st.RecipientID == "" {
		return nil
	}
	chat := st.RecipientID + "@" + types.DefaultUserServer
	at := cloud.Time(st.Timestamp)
	if at.IsZero() {
		at = time.Now().UTC()
	}
	data := map[string]any{"ids": []string{st.ID}, "chat": chat, "chatPn": chat, "status": st.Status, "timestamp": at}
	if len(st.Errors) > 0 {
		data["errors"] = cloudErrors(st.Errors)
	}
	return data
}

// CloudErrorInfo is an error Meta reported about a message.
type CloudErrorInfo struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func cloudErrors(list []cloud.ErrorInfo) []CloudErrorInfo {
	out := make([]CloudErrorInfo, 0, len(list))
	for _, e := range list {
		out = append(out, CloudErrorInfo{Code: e.Code, Message: e.Describe()})
	}
	return out
}

// seenBook remembers recent message ids, to drop the webhooks Meta sends twice. Guarded by
// runtime.mu.
type seenBook struct {
	ids map[string]time.Time
}

// add records an id and reports whether it is new.
func (b *seenBook) add(id string, now time.Time) bool {
	if b.ids == nil {
		b.ids = map[string]time.Time{}
	}
	if at, ok := b.ids[id]; ok && now.Sub(at) < 24*time.Hour {
		return false
	}
	if len(b.ids) >= 5000 {
		for k, at := range b.ids {
			if now.Sub(at) > time.Hour {
				delete(b.ids, k)
			}
		}
		if len(b.ids) >= 5000 { // a burst: start over rather than grow forever
			b.ids = map[string]time.Time{}
		}
	}
	b.ids[id] = now
	return true
}

// clear forgets every chat (the instance changed number or mode).
func (b *unreadBook) clear() {
	b.mu.Lock()
	b.chats = nil
	b.mu.Unlock()
}
