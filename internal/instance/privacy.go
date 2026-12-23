package instance

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// Blocking contacts and the number's privacy settings (Web mode). Both are kept by WhatsApp's
// servers, not in the app state: the API reads them on request and changes made on the phone
// arrive as blocklist.update and privacy.update events.

// ErrInvalidPrivacy is a privacy change that cannot be made.
var ErrInvalidPrivacy = errors.New("invalid privacy setting")

// BlockedContact is a blocked person: the LID WhatsApp lists and, when known, the phone.
type BlockedContact struct {
	Chat   string `json:"chat"`
	ChatPn string `json:"chatPn,omitempty"`
}

func blockedContact(ctx context.Context, cli *whatsmeow.Client, lid, pn types.JID) BlockedContact {
	b := BlockedContact{Chat: lid.ToNonAD().String()}
	if !pn.IsEmpty() {
		b.ChatPn = pn.ToNonAD().String()
	} else if p := phoneJID(ctx, lidsOf(cli), lid, types.JID{}); p != "" && p != b.Chat {
		b.ChatPn = p
	}
	if b.ChatPn == b.Chat {
		b.ChatPn = ""
	}
	return b
}

// blockBook remembers the blocklist as last read, in memory. WhatsApp often only says "the list
// changed"; comparing with this copy tells who was blocked or unblocked.
type blockBook struct {
	mu    sync.Mutex
	known bool
	list  map[string]BlockedContact // by chat (the LID)
}

// replace stores a fresh list and returns who joined and who left it since the last one.
// known is false when there was no earlier list to compare with.
func (b *blockBook) replace(list []BlockedContact) (added, removed []BlockedContact, known bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	known = b.known
	added, removed = diffBlocks(b.list, list)
	b.list = map[string]BlockedContact{}
	for _, c := range list {
		b.list[c.Chat] = c
	}
	b.known = true
	return added, removed, known
}

// set records one change made through the API, so the notice that follows it is not news.
func (b *blockBook) set(c BlockedContact, blocked bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.known {
		return
	}
	if blocked {
		b.list[c.Chat] = c
	} else {
		delete(b.list, c.Chat)
	}
}

func (b *blockBook) forget() {
	b.mu.Lock()
	b.known, b.list = false, nil
	b.mu.Unlock()
}

// diffBlocks compares two blocklists, in a stable order.
func diffBlocks(old map[string]BlockedContact, now []BlockedContact) (added, removed []BlockedContact) {
	seen := map[string]bool{}
	for _, c := range now {
		seen[c.Chat] = true
		if _, ok := old[c.Chat]; !ok {
			added = append(added, c)
		}
	}
	for chat, c := range old {
		if !seen[chat] {
			removed = append(removed, c)
		}
	}
	sort.Slice(removed, func(i, j int) bool { return removed[i].Chat < removed[j].Chat })
	return added, removed
}

// fetchBlocklist reads the blocklist from WhatsApp.
func (m *Manager) fetchBlocklist(ctx context.Context, rt *runtime, cli *whatsmeow.Client) ([]BlockedContact, error) {
	var list *types.Blocklist
	err := m.lookupPaced(ctx, rt, 1, func() error {
		var e error
		list, e = cli.GetBlocklist(ctx, "")
		return e
	})
	if err != nil {
		return nil, err
	}
	out := []BlockedContact{}
	if list != nil {
		for _, it := range list.Items {
			out = append(out, blockedContact(ctx, cli, it.LID, it.PN))
		}
	}
	return out, nil
}

// primeBlocklist reads the blocklist once a connection settles, so the first change after it
// can already be told apart.
func (m *Manager) primeBlocklist(rt *runtime, cli *whatsmeow.Client) {
	time.Sleep(30 * time.Second)
	rt.mu.Lock()
	same := rt.client == cli
	rt.mu.Unlock()
	if !same || !cli.IsConnected() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	list, err := m.fetchBlocklist(ctx, rt, cli)
	if err != nil {
		m.log.Debug("blocklist: could not read", "instance", rt.rec.ID, "error", err)
		return
	}
	rt.blocks.replace(list)
}

// Blocklist lists the people this number blocked.
func (m *Manager) Blocklist(ctx context.Context, id string) ([]BlockedContact, error) {
	rt, cli, err := m.connected(id)
	if err != nil {
		return nil, err
	}
	out, err := m.fetchBlocklist(ctx, rt, cli)
	if err != nil {
		return nil, err
	}
	rt.blocks.replace(out)
	return out, nil
}

// SetBlocked blocks or unblocks a person. A blocked person's messages and calls stop arriving,
// and they no longer see the number's last seen, online, photo, about or status.
func (m *Manager) SetBlocked(ctx context.Context, id, chat string, blocked bool) (BlockedContact, error) {
	jid, err := ParseRecipient(chat)
	if err != nil {
		return BlockedContact{}, err
	}
	switch jid.Server {
	case types.DefaultUserServer, types.HiddenUserServer:
	default:
		return BlockedContact{}, fmt.Errorf("%w: only people can be blocked, not groups or channels", ErrInvalidRecipient)
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return BlockedContact{}, err
	}
	jid = jid.ToNonAD()
	if jid.Server == types.DefaultUserServer {
		if cli.Store != nil && cli.Store.ID != nil && jid.User == cli.Store.ID.User {
			return BlockedContact{}, fmt.Errorf("%w: a number cannot block itself", ErrInvalidRecipient)
		}
		if jid, err = m.recipient(ctx, rt, cli, jid); err != nil {
			return BlockedContact{}, err
		}
	}
	action := events.BlocklistChangeActionBlock
	if !blocked {
		action = events.BlocklistChangeActionUnblock
	}
	err = m.lookupPaced(ctx, rt, 1, func() error {
		_, e := cli.UpdateBlocklist(ctx, jid, action, "")
		return e
	})
	if err != nil {
		return BlockedContact{}, err
	}
	lid, pn := jid, types.JID{}
	if jid.Server == types.DefaultUserServer {
		pn = jid
		if cli.Store != nil && cli.Store.LIDs != nil {
			if l, e := cli.Store.LIDs.GetLIDForPN(ctx, jid); e == nil && !l.IsEmpty() {
				lid = l
			}
		}
	}
	out := blockedContact(ctx, cli, lid, pn)
	rt.blocks.set(out, blocked)
	return out, nil
}

// handleBlocklist reports blocks made on another device: one blocklist.update per person.
// WhatsApp often only says the list changed; then the list is read again and compared with the
// last one (reload: true when there was none to compare with).
func (m *Manager) handleBlocklist(rt *runtime, cli *whatsmeow.Client, e *events.Blocklist) {
	if e.Action == events.BlocklistActionModify || len(e.Changes) == 0 {
		go m.blocklistChanged(rt, cli)
		return
	}
	ctx := context.Background()
	for _, c := range e.Changes {
		var pn types.JID
		if c.JID.Server == types.DefaultUserServer {
			pn = c.JID
		}
		b := blockedContact(ctx, cli, c.JID, pn)
		blocked := c.Action == events.BlocklistChangeActionBlock
		rt.blocks.set(b, blocked)
		m.emitBlock(rt, b, blocked)
	}
}

func (m *Manager) emitBlock(rt *runtime, b BlockedContact, blocked bool) {
	d := map[string]any{"chat": b.Chat, "blocked": blocked}
	if b.ChatPn != "" {
		d["chatPn"] = b.ChatPn
	}
	m.emit(rt, "blocklist.update", d)
}

// blocklistChanged reads the list after a bare "it changed" and reports the difference.
func (m *Manager) blocklistChanged(rt *runtime, cli *whatsmeow.Client) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	list, err := m.fetchBlocklist(ctx, rt, cli)
	if err != nil {
		m.log.Debug("blocklist: could not read after a change", "instance", rt.rec.ID, "error", err)
		m.emit(rt, "blocklist.update", map[string]any{"reload": true})
		return
	}
	added, removed, known := rt.blocks.replace(list)
	if !known {
		m.emit(rt, "blocklist.update", map[string]any{"reload": true})
		return
	}
	for _, b := range added {
		m.emitBlock(rt, b, true)
	}
	for _, b := range removed {
		m.emitBlock(rt, b, false)
	}
}

// ── Privacy ─────────────────────────────────────────────────────────────────

// privacyField is one privacy setting: its name in the API, WhatsApp's name and the values
// WhatsApp accepts for it.
type privacyField struct {
	name   string
	wa     types.PrivacySettingType
	values []types.PrivacySetting
	get    func(types.PrivacySettings) types.PrivacySetting
}

var everyoneContactsNobody = []types.PrivacySetting{types.PrivacySettingAll, types.PrivacySettingContacts,
	types.PrivacySettingContactBlacklist, types.PrivacySettingNone}

// privacyFields are the settings the API reads and changes, in the order they are changed.
var privacyFields = []privacyField{
	{"lastSeen", types.PrivacySettingTypeLastSeen, everyoneContactsNobody,
		func(s types.PrivacySettings) types.PrivacySetting { return s.LastSeen }},
	{"online", types.PrivacySettingTypeOnline, []types.PrivacySetting{types.PrivacySettingAll, types.PrivacySettingMatchLastSeen},
		func(s types.PrivacySettings) types.PrivacySetting { return s.Online }},
	{"profilePhoto", types.PrivacySettingTypeProfile, everyoneContactsNobody,
		func(s types.PrivacySettings) types.PrivacySetting { return s.Profile }},
	{"about", types.PrivacySettingTypeStatus, everyoneContactsNobody,
		func(s types.PrivacySettings) types.PrivacySetting { return s.Status }},
	{"readReceipts", types.PrivacySettingTypeReadReceipts, []types.PrivacySetting{types.PrivacySettingAll, types.PrivacySettingNone},
		func(s types.PrivacySettings) types.PrivacySetting { return s.ReadReceipts }},
	{"groupAdd", types.PrivacySettingTypeGroupAdd, everyoneContactsNobody,
		func(s types.PrivacySettings) types.PrivacySetting { return s.GroupAdd }},
	{"callAdd", types.PrivacySettingTypeCallAdd, []types.PrivacySetting{types.PrivacySettingAll, types.PrivacySettingKnown},
		func(s types.PrivacySettings) types.PrivacySetting { return s.CallAdd }},
}

// Privacy is the number's privacy settings, with WhatsApp's values: "all" (everyone),
// "contacts", "contact_blacklist" (my contacts except the people chosen on the phone), "none"
// (nobody), "match_last_seen" (online: same as last seen), "known" (calls: silence unknown
// callers). An empty value is one WhatsApp did not report.
type Privacy struct {
	LastSeen     string `json:"lastSeen"`
	Online       string `json:"online"`
	ProfilePhoto string `json:"profilePhoto"`
	About        string `json:"about"`
	ReadReceipts string `json:"readReceipts"`
	GroupAdd     string `json:"groupAdd"`
	CallAdd      string `json:"callAdd"`
}

func publicPrivacy(s types.PrivacySettings) Privacy {
	return Privacy{
		LastSeen: string(s.LastSeen), Online: string(s.Online), ProfilePhoto: string(s.Profile),
		About: string(s.Status), ReadReceipts: string(s.ReadReceipts), GroupAdd: string(s.GroupAdd),
		CallAdd: string(s.CallAdd),
	}
}

// PrivacyChange is a set of settings to change, by their API name ("lastSeen": "contacts").
type PrivacyChange map[string]string

// checkPrivacy validates every setting before any is sent, and returns them in order.
func checkPrivacy(c PrivacyChange) ([]privacyField, []types.PrivacySetting, error) {
	if len(c) == 0 {
		return nil, nil, fmt.Errorf("%w: nothing to change", ErrInvalidPrivacy)
	}
	known := map[string]bool{}
	for _, f := range privacyFields {
		known[f.name] = true
	}
	for k := range c {
		if !known[k] {
			return nil, nil, fmt.Errorf("%w: unknown setting %q", ErrInvalidPrivacy, k)
		}
	}
	var fields []privacyField
	var values []types.PrivacySetting
	for _, f := range privacyFields {
		v, ok := c[f.name]
		if !ok {
			continue
		}
		valid := false
		for _, allowed := range f.values {
			if string(allowed) == v {
				valid = true
			}
		}
		if !valid {
			names := make([]string, len(f.values))
			for i, a := range f.values {
				names[i] = string(a)
			}
			return nil, nil, fmt.Errorf("%w: %s takes %v", ErrInvalidPrivacy, f.name, names)
		}
		fields = append(fields, f)
		values = append(values, types.PrivacySetting(v))
	}
	return fields, values, nil
}

// GetPrivacy reads the number's privacy settings from WhatsApp.
func (m *Manager) GetPrivacy(ctx context.Context, id string) (Privacy, error) {
	rt, cli, err := m.connected(id)
	if err != nil {
		return Privacy{}, err
	}
	var s *types.PrivacySettings
	err = m.lookupPaced(ctx, rt, 1, func() error {
		var e error
		s, e = cli.TryFetchPrivacySettings(ctx, true)
		return e
	})
	if err != nil {
		return Privacy{}, err
	}
	return publicPrivacy(*s), nil
}

// SetPrivacy changes some privacy settings and returns all of them after the change.
func (m *Manager) SetPrivacy(ctx context.Context, id string, c PrivacyChange) (Privacy, error) {
	fields, values, err := checkPrivacy(c)
	if err != nil {
		return Privacy{}, err
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return Privacy{}, err
	}
	var last types.PrivacySettings
	for i, f := range fields {
		err := m.lookupPaced(ctx, rt, 1, func() error {
			var e error
			last, e = cli.SetPrivacySetting(ctx, f.wa, values[i])
			return e
		})
		if err != nil {
			return Privacy{}, err
		}
	}
	return publicPrivacy(last), nil
}

// handlePrivacy reports privacy settings changed on another device. whatsmeow leaves the
// event's NewSettings empty but updates its cached copy before the event, so the settings come
// from that copy.
func (m *Manager) handlePrivacy(rt *runtime, cli *whatsmeow.Client, e *events.PrivacySettings) {
	changed := []string{}
	flags := []struct {
		on   bool
		name string
	}{
		{e.LastSeenChanged, "lastSeen"}, {e.OnlineChanged, "online"}, {e.ProfileChanged, "profilePhoto"},
		{e.StatusChanged, "about"}, {e.ReadReceiptsChanged, "readReceipts"}, {e.GroupAddChanged, "groupAdd"},
		{e.CallAddChanged, "callAdd"},
	}
	for _, f := range flags {
		if f.on {
			changed = append(changed, f.name)
		}
	}
	if len(changed) == 0 {
		return // only settings the API does not show changed
	}
	settings := e.NewSettings
	if cached, err := cli.TryFetchPrivacySettings(context.Background(), false); err == nil && cached != nil {
		settings = *cached
	}
	m.emit(rt, "privacy.update", map[string]any{"changed": changed, "settings": publicPrivacy(settings)})
}
