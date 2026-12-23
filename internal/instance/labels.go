package instance

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/firezaprepo/firezap-api/internal/store"
)

// WhatsApp Business labels. WhatsApp keeps them in the account's app state (the same place as
// pins, mutes and archives) and has no call to list them: they arrive as events when the state
// is synced. The API keeps a copy in its database, kept up to date by those events, and changes
// them by sending app state patches, as the phone does.

// Errors of the label routes.
var (
	ErrLabelNotFound  = store.ErrLabelNotFound
	ErrInvalidLabel   = errors.New("invalid label")
	ErrLabelsSyncing  = errors.New("the labels of this number are still being synced: try again in a minute")
	errNoLabelStorage = errors.New("labels need the database")
)

const (
	maxLabelName  = 100
	maxLabelColor = 19 // WhatsApp Business offers 20 colors, 0 to 19
	// labelSyncDelay lets the sync that follows a connection run first: a newly linked number
	// gets its labels from it, and only numbers linked before labels were kept need a full sync.
	labelSyncDelay = 45 * time.Second
)

// labelStore keeps the labels (store.Store).
type labelStore interface {
	PutLabel(ctx context.Context, instanceID string, l store.Label) error
	RemoveLabel(ctx context.Context, instanceID, labelID string) error
	Labels(ctx context.Context, instanceID string) ([]store.Label, error)
	GetLabel(ctx context.Context, instanceID, labelID string) (store.Label, error)
	SetLabelChat(ctx context.Context, instanceID, labelID, chat string, labeled bool) error
	SetLabelMessage(ctx context.Context, instanceID, labelID, chat, messageID string, labeled bool) error
	LabelChats(ctx context.Context, instanceID, labelID string) ([]string, error)
	ChatLabels(ctx context.Context, instanceID string, chats ...string) ([]string, error)
	ClearLabels(ctx context.Context, instanceID string) error
	MarkLabelsSynced(ctx context.Context, instanceID string) error
	LabelsSynced(ctx context.Context, instanceID string) (*time.Time, error)
}

// Label is the public view of a label.
type Label struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color int    `json:"color"`
	// Type is WhatsApp's kind of list ("custom", "predefined", "unread", "groups"…), empty for a
	// plain label.
	Type         string    `json:"type,omitempty"`
	PredefinedID *int      `json:"predefinedId,omitempty"`
	Chats        int       `json:"chats"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// LabelList is an instance's labels and when they were last fully synced.
type LabelList struct {
	Labels   []Label    `json:"labels"`
	SyncedAt *time.Time `json:"syncedAt"`
}

// LabeledChat is a chat that carries a label.
type LabeledChat struct {
	Chat   string `json:"chat"`
	ChatPn string `json:"chatPn,omitempty"`
}

func listTypeName(t int) string {
	if t == 0 {
		return ""
	}
	if name, ok := waSyncAction.LabelEditAction_ListType_name[int32(t)]; ok {
		return strings.ToLower(name)
	}
	return strconv.Itoa(t)
}

// shownName drops the direction marks WhatsApp puts around the names of its own lists
// ("\u200eNão lidas"). The stored name keeps them, so an edit sends back what WhatsApp sent.
func shownName(name string) string {
	return strings.Trim(name, "\u200e\u200f\u202a\u202b\u202c\u2066\u2067\u2068\u2069")
}

func publicLabel(l store.Label) Label {
	return Label{ID: l.ID, Name: shownName(l.Name), Color: l.Color, Type: listTypeName(l.ListType),
		PredefinedID: l.PredefinedID, Chats: l.Chats, UpdatedAt: l.UpdatedAt}
}

func intPtr(p *int32) *int {
	if p == nil {
		return nil
	}
	v := int(*p)
	return &v
}

// storedLabel turns a label event into what is stored.
func storedLabel(id string, a *waSyncAction.LabelEditAction) store.Label {
	return store.Label{ID: id, Name: a.GetName(), Color: int(a.GetColor()), PredefinedID: intPtr(a.PredefinedID),
		OrderIndex: intPtr(a.OrderIndex), ListType: int(a.GetType()), Active: a.IsActive}
}

// editAction is the full description of a label for a patch: what is stored, with the change.
// Fields WhatsApp set (predefined id, order, list type) are sent back unchanged.
func editAction(l store.Label, deleted bool) *waSyncAction.LabelEditAction {
	a := &waSyncAction.LabelEditAction{
		Name:    proto.String(l.Name),
		Color:   proto.Int32(int32(l.Color)),
		Deleted: proto.Bool(deleted),
	}
	if l.PredefinedID != nil {
		a.PredefinedID = proto.Int32(int32(*l.PredefinedID))
	}
	if l.OrderIndex != nil {
		a.OrderIndex = proto.Int32(int32(*l.OrderIndex))
	}
	if l.ListType != 0 {
		a.Type = waSyncAction.LabelEditAction_ListType(l.ListType).Enum()
	}
	if l.Active != nil {
		a.IsActive = proto.Bool(*l.Active)
	}
	return a
}

func labelEditPatch(labelID string, a *waSyncAction.LabelEditAction) appstate.PatchInfo {
	return appstate.PatchInfo{
		Type: appstate.WAPatchRegular,
		Mutations: []appstate.MutationInfo{{
			Index:   []string{appstate.IndexLabelEdit, labelID},
			Version: 3,
			Value:   &waSyncAction.SyncActionValue{LabelEditAction: a},
		}},
	}
}

// nextLabelID is the id for a new label: WhatsApp numbers them, so one more than the largest.
func nextLabelID(labels []store.Label) string {
	top := 0
	for _, l := range labels {
		if n, err := strconv.Atoi(l.ID); err == nil && n > top {
			top = n
		}
	}
	return strconv.Itoa(top + 1)
}

func validLabelID(id string) bool {
	if id == "" || len(id) > 40 {
		return false
	}
	for _, r := range id {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func checkLabelName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxLabelName {
		return "", fmt.Errorf("%w: name is required (up to %d characters)", ErrInvalidLabel, maxLabelName)
	}
	return name, nil
}

func checkLabelColor(c int) error {
	if c < 0 || c > maxLabelColor {
		return fmt.Errorf("%w: color must be 0 to %d", ErrInvalidLabel, maxLabelColor)
	}
	return nil
}

// ── Events ──────────────────────────────────────────────────────────────────

// handleLabel stores a label event and, unless it is part of a full sync (the whole state being
// read again), reports it to the webhook.
func (m *Manager) handleLabel(rt *runtime, cli *whatsmeow.Client, evt any) {
	if m.labels == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	id := rt.rec.ID
	switch e := evt.(type) {
	case *events.LabelEdit:
		var err error
		if e.Action.GetDeleted() {
			err = m.labels.RemoveLabel(ctx, id, e.LabelID)
		} else {
			err = m.labels.PutLabel(ctx, id, storedLabel(e.LabelID, e.Action))
		}
		if err != nil {
			m.log.Warn("labels: could not store a label", "instance", id, "error", err)
		}
		if !e.FromFullSync {
			d := map[string]any{"labelId": e.LabelID, "name": shownName(e.Action.GetName()), "color": e.Action.GetColor(),
				"deleted": e.Action.GetDeleted()}
			if t := listTypeName(int(e.Action.GetType())); t != "" {
				d["type"] = t
			}
			m.emit(rt, "label.update", d)
		}
	case *events.LabelAssociationChat:
		chat := e.JID.ToNonAD()
		labeled := e.Action.GetLabeled()
		if err := m.labels.SetLabelChat(ctx, id, e.LabelID, chat.String(), labeled); err != nil {
			m.log.Warn("labels: could not store a labeled chat", "instance", id, "error", err)
		}
		if !e.FromFullSync {
			d := map[string]any{"labelId": e.LabelID, "chat": chat.String(), "labeled": labeled}
			if pn := phoneJID(ctx, lidsOf(cli), chat, types.JID{}); pn != "" && pn != chat.String() {
				d["chatPn"] = pn
			}
			m.emit(rt, "label.chat", d)
		}
	case *events.LabelAssociationMessage:
		chat := e.JID.ToNonAD()
		labeled := e.Action.GetLabeled()
		if err := m.labels.SetLabelMessage(ctx, id, e.LabelID, chat.String(), e.MessageID, labeled); err != nil {
			m.log.Warn("labels: could not store a labeled message", "instance", id, "error", err)
		}
		if !e.FromFullSync {
			d := map[string]any{"labelId": e.LabelID, "chat": chat.String(), "messageId": e.MessageID, "labeled": labeled}
			if pn := phoneJID(ctx, lidsOf(cli), chat, types.JID{}); pn != "" && pn != chat.String() {
				d["chatPn"] = pn
			}
			m.emit(rt, "label.message", d)
		}
	case *events.AppStateSyncComplete:
		if e.Name == appstate.WAPatchRegular {
			if err := m.labels.MarkLabelsSynced(ctx, id); err != nil {
				m.log.Warn("labels: could not record the sync", "instance", id, "error", err)
			}
		}
	}
}

// maybeSyncLabels reads the labels of a number linked before the API kept them, once per run.
func (m *Manager) maybeSyncLabels(rt *runtime, cli *whatsmeow.Client) {
	if m.labels == nil || !rt.labelCheck.CompareAndSwap(false, true) {
		return
	}
	go func() {
		time.Sleep(labelSyncDelay)
		rt.mu.Lock()
		same := rt.client == cli
		rt.mu.Unlock()
		if !same || !cli.IsConnected() {
			rt.labelCheck.Store(false) // try again on the next connection
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if at, err := m.labels.LabelsSynced(ctx, rt.rec.ID); err != nil || at != nil {
			return
		}
		if err := m.resyncLabels(ctx, rt, cli); err != nil {
			m.log.Warn("labels: sync failed", "instance", rt.rec.ID, "error", err)
			rt.labelCheck.Store(false)
			return
		}
		m.log.Info("labels synced", "instance", rt.rec.ID)
	}()
}

// resyncLabels reads the whole app state again, which brings every label back as events.
func (m *Manager) resyncLabels(ctx context.Context, rt *runtime, cli *whatsmeow.Client) error {
	if err := m.labels.ClearLabels(ctx, rt.rec.ID); err != nil {
		return err
	}
	return cli.FetchAppState(ctx, appstate.WAPatchRegular, true, false)
}

// forgetLabels drops the labels of a number that was unlinked.
func (m *Manager) forgetLabels(id string) {
	if m.labels == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.labels.ClearLabels(ctx, id); err != nil {
		m.log.Warn("labels: could not clear", "instance", id, "error", err)
	}
}

// ── Reading ─────────────────────────────────────────────────────────────────

// Labels lists an instance's labels. It works while the number is offline, from the copy.
func (m *Manager) Labels(ctx context.Context, id string) (LabelList, error) {
	if _, err := m.get(id); err != nil {
		return LabelList{}, err
	}
	if m.labels == nil {
		return LabelList{}, errNoLabelStorage
	}
	stored, err := m.labels.Labels(ctx, id)
	if err != nil {
		return LabelList{}, err
	}
	synced, err := m.labels.LabelsSynced(ctx, id)
	if err != nil {
		return LabelList{}, err
	}
	out := LabelList{Labels: make([]Label, 0, len(stored)), SyncedAt: synced}
	for _, l := range stored {
		out.Labels = append(out.Labels, publicLabel(l))
	}
	return out, nil
}

func (m *Manager) label(ctx context.Context, id, labelID string) (store.Label, error) {
	if !validLabelID(labelID) {
		return store.Label{}, ErrLabelNotFound
	}
	if m.labels == nil {
		return store.Label{}, errNoLabelStorage
	}
	return m.labels.GetLabel(ctx, id, labelID)
}

// LabelChats lists the chats that carry a label.
func (m *Manager) LabelChats(ctx context.Context, id, labelID string) ([]LabeledChat, error) {
	rt, err := m.get(id)
	if err != nil {
		return nil, err
	}
	if _, err := m.label(ctx, id, labelID); err != nil {
		return nil, err
	}
	chats, err := m.labels.LabelChats(ctx, id, labelID)
	if err != nil {
		return nil, err
	}
	rt.mu.Lock()
	cli := rt.client
	rt.mu.Unlock()
	out := make([]LabeledChat, 0, len(chats))
	for _, c := range chats {
		lc := LabeledChat{Chat: c}
		if jid, err := types.ParseJID(c); err == nil {
			if pn := phoneJID(ctx, lidsOf(cli), jid, types.JID{}); pn != "" && pn != c {
				lc.ChatPn = pn
			}
		}
		out = append(out, lc)
	}
	return out, nil
}

// ChatLabels lists the labels of one chat. A phone number matches with and without the
// Brazilian ninth digit, and under the account's LID when WhatsApp knows it.
func (m *Manager) ChatLabels(ctx context.Context, id, chat string) ([]Label, error) {
	jid, err := ParseRecipient(chat)
	if err != nil {
		return nil, err
	}
	rt, err := m.get(id)
	if err != nil {
		return nil, err
	}
	if m.labels == nil {
		return nil, errNoLabelStorage
	}
	rt.mu.Lock()
	cli := rt.client
	rt.mu.Unlock()
	forms := labelChatForms(ctx, cli, jid)
	ids, err := m.labels.ChatLabels(ctx, id, forms...)
	if err != nil {
		return nil, err
	}
	all, err := m.labels.Labels(ctx, id)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, l := range ids {
		want[l] = true
	}
	out := []Label{}
	for _, l := range all {
		if want[l.ID] {
			out = append(out, publicLabel(l))
		}
	}
	return out, nil
}

// labelChatForms are the ways the same chat may be written in the labels: the JID as given, the
// phone number with and without the ninth digit, and the matching LID or phone JID.
func labelChatForms(ctx context.Context, cli *whatsmeow.Client, jid types.JID) []string {
	jid = jid.ToNonAD()
	forms := []string{jid.String()}
	var pns []types.JID
	switch jid.Server {
	case types.DefaultUserServer:
		for _, v := range phoneVariants(jid.User) {
			pns = append(pns, types.NewJID(v, types.DefaultUserServer))
		}
	case types.HiddenUserServer:
		if cli != nil && cli.Store != nil && cli.Store.LIDs != nil {
			if pn, err := cli.Store.LIDs.GetPNForLID(ctx, jid); err == nil && !pn.IsEmpty() {
				pns = append(pns, pn.ToNonAD())
			}
		}
	}
	for _, pn := range pns {
		forms = append(forms, pn.String())
		if cli != nil && cli.Store != nil && cli.Store.LIDs != nil {
			if lid, err := cli.Store.LIDs.GetLIDForPN(ctx, pn); err == nil && !lid.IsEmpty() {
				forms = append(forms, lid.ToNonAD().String())
			}
		}
	}
	seen := map[string]bool{}
	out := forms[:0]
	for _, f := range forms {
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

// ── Changing ────────────────────────────────────────────────────────────────

// connectedSynced is connected() for label changes, which also need the labels read first:
// a new label takes the next free id, and an id already in use would overwrite a label.
func (m *Manager) connectedSynced(ctx context.Context, id string) (*runtime, *whatsmeow.Client, error) {
	rt, cli, err := m.connected(id)
	if err != nil {
		return nil, nil, err
	}
	if m.labels == nil {
		return nil, nil, errNoLabelStorage
	}
	at, err := m.labels.LabelsSynced(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if at == nil {
		m.maybeSyncLabels(rt, cli)
		return nil, nil, ErrLabelsSyncing
	}
	return rt, cli, nil
}

// CreateLabel adds a label to the account.
func (m *Manager) CreateLabel(ctx context.Context, id, name string, color int) (Label, error) {
	name, err := checkLabelName(name)
	if err != nil {
		return Label{}, err
	}
	if err := checkLabelColor(color); err != nil {
		return Label{}, err
	}
	_, cli, err := m.connectedSynced(ctx, id)
	if err != nil {
		return Label{}, err
	}
	all, err := m.labels.Labels(ctx, id)
	if err != nil {
		return Label{}, err
	}
	l := store.Label{ID: nextLabelID(all), Name: name, Color: color}
	if err := cli.SendAppState(ctx, labelEditPatch(l.ID, editAction(l, false))); err != nil {
		return Label{}, err
	}
	if err := m.labels.PutLabel(ctx, id, l); err != nil {
		return Label{}, err
	}
	l.UpdatedAt = time.Now().UTC()
	return publicLabel(l), nil
}

// EditLabel renames or recolors a label (nil leaves a field as it is).
func (m *Manager) EditLabel(ctx context.Context, id, labelID string, name *string, color *int) (Label, error) {
	if name != nil {
		n, err := checkLabelName(*name)
		if err != nil {
			return Label{}, err
		}
		name = &n
	}
	if color != nil {
		if err := checkLabelColor(*color); err != nil {
			return Label{}, err
		}
	}
	_, cli, err := m.connectedSynced(ctx, id)
	if err != nil {
		return Label{}, err
	}
	l, err := m.label(ctx, id, labelID)
	if err != nil {
		return Label{}, err
	}
	if name != nil {
		l.Name = *name
	}
	if color != nil {
		l.Color = *color
	}
	if err := cli.SendAppState(ctx, labelEditPatch(l.ID, editAction(l, false))); err != nil {
		return Label{}, err
	}
	if err := m.labels.PutLabel(ctx, id, l); err != nil {
		return Label{}, err
	}
	l.UpdatedAt = time.Now().UTC()
	return publicLabel(l), nil
}

// DeleteLabel removes a label from the account and from every chat and message.
func (m *Manager) DeleteLabel(ctx context.Context, id, labelID string) error {
	_, cli, err := m.connectedSynced(ctx, id)
	if err != nil {
		return err
	}
	l, err := m.label(ctx, id, labelID)
	if err != nil {
		return err
	}
	if err := cli.SendAppState(ctx, labelEditPatch(l.ID, editAction(l, true))); err != nil {
		return err
	}
	return m.labels.RemoveLabel(ctx, id, l.ID)
}

// labelTarget is the chat as WhatsApp keeps it in the labels.
func (m *Manager) labelTarget(ctx context.Context, rt *runtime, cli *whatsmeow.Client, chat string) (types.JID, error) {
	return m.appStateTarget(ctx, rt, cli, chat, "labels go on private chats and groups")
}

// appStateTarget is a chat as WhatsApp keeps it in the app state (labels, archive, pin, mute):
// the account as WhatsApp has it (ninth digit), and its LID once the account's chats moved to
// LIDs. refused is the error message for a chat that is not private nor a group.
func (m *Manager) appStateTarget(ctx context.Context, rt *runtime, cli *whatsmeow.Client, chat, refused string) (types.JID, error) {
	jid, err := ParseRecipient(chat)
	if err != nil {
		return jid, err
	}
	switch jid.Server {
	case types.DefaultUserServer, types.HiddenUserServer, types.GroupServer:
	default:
		return jid, fmt.Errorf("%w: %s", ErrInvalidRecipient, refused)
	}
	if jid, err = m.recipient(ctx, rt, cli, jid.ToNonAD()); err != nil {
		return jid, err
	}
	if jid.Server == types.DefaultUserServer && cli.Store != nil && cli.Store.LIDMigrationTimestamp > 0 && cli.Store.LIDs != nil {
		if lid, err := cli.Store.LIDs.GetLIDForPN(ctx, jid); err == nil && !lid.IsEmpty() {
			return lid.ToNonAD(), nil
		}
	}
	return jid, nil
}

// LabelChat puts a label on a chat or takes it off.
func (m *Manager) LabelChat(ctx context.Context, id, labelID, chat string, labeled bool) (LabeledChat, error) {
	rt, cli, err := m.connectedSynced(ctx, id)
	if err != nil {
		return LabeledChat{}, err
	}
	l, err := m.label(ctx, id, labelID)
	if err != nil {
		return LabeledChat{}, err
	}
	target, err := m.labelTarget(ctx, rt, cli, chat)
	if err != nil {
		return LabeledChat{}, err
	}
	if err := cli.SendAppState(ctx, appstate.BuildLabelChat(target, l.ID, labeled)); err != nil {
		return LabeledChat{}, err
	}
	if err := m.labels.SetLabelChat(ctx, id, l.ID, target.String(), labeled); err != nil {
		return LabeledChat{}, err
	}
	out := LabeledChat{Chat: target.String()}
	if pn := phoneJID(ctx, lidsOf(cli), target, types.JID{}); pn != "" && pn != out.Chat {
		out.ChatPn = pn
	}
	return out, nil
}

// LabelMessage puts a label on a message or takes it off.
func (m *Manager) LabelMessage(ctx context.Context, id, labelID, chat, messageID string, labeled bool) (LabeledChat, error) {
	messageID = strings.TrimSpace(messageID)
	if !validMessageID(messageID) {
		return LabeledChat{}, fmt.Errorf("%w: messageId is invalid", ErrInvalidMessageRef)
	}
	rt, cli, err := m.connectedSynced(ctx, id)
	if err != nil {
		return LabeledChat{}, err
	}
	l, err := m.label(ctx, id, labelID)
	if err != nil {
		return LabeledChat{}, err
	}
	target, err := m.labelTarget(ctx, rt, cli, chat)
	if err != nil {
		return LabeledChat{}, err
	}
	if err := cli.SendAppState(ctx, appstate.BuildLabelMessage(target, l.ID, messageID, labeled)); err != nil {
		return LabeledChat{}, err
	}
	if err := m.labels.SetLabelMessage(ctx, id, l.ID, target.String(), messageID, labeled); err != nil {
		return LabeledChat{}, err
	}
	out := LabeledChat{Chat: target.String()}
	if pn := phoneJID(ctx, lidsOf(cli), target, types.JID{}); pn != "" && pn != out.Chat {
		out.ChatPn = pn
	}
	return out, nil
}

// SyncLabels reads every label again from WhatsApp, replacing the copy.
func (m *Manager) SyncLabels(ctx context.Context, id string) (LabelList, error) {
	rt, cli, err := m.connected(id)
	if err != nil {
		return LabelList{}, err
	}
	if m.labels == nil {
		return LabelList{}, errNoLabelStorage
	}
	if err := m.resyncLabels(ctx, rt, cli); err != nil {
		return LabelList{}, err
	}
	return m.Labels(ctx, id)
}
