package instance

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/types"
)

func bp(v bool) *bool { return &v }
func ip(v int) *int   { return &v }

func TestCheckChatChange(t *testing.T) {
	for _, c := range []ChatChange{
		{Archived: bp(true)},
		{Pinned: bp(false), Unread: bp(true)},
		{Muted: bp(true), MuteHours: ip(8)},
		{Muted: bp(false)},
		{Archived: bp(false), Pinned: bp(true)},
	} {
		if err := checkChatChange(c); err != nil {
			t.Errorf("%+v must pass: %v", c, err)
		}
	}
	for _, c := range []ChatChange{
		{},
		{MuteHours: ip(8)},
		{Muted: bp(false), MuteHours: ip(8)},
		{Muted: bp(true), MuteHours: ip(0)},
		{Muted: bp(true), MuteHours: ip(maxMuteHours + 1)},
		{Archived: bp(true), Pinned: bp(true)},
	} {
		if err := checkChatChange(c); !errors.Is(err, ErrInvalidChatChange) {
			t.Errorf("%+v must be refused: %v", c, err)
		}
	}
}

func TestChatPatches(t *testing.T) {
	target := types.NewJID("5511900000002", types.DefaultUserServer)
	ps := chatPatches(target, ChatChange{Unread: bp(true), Muted: bp(true), MuteHours: ip(1), Pinned: bp(true), Archived: bp(false)})
	if len(ps) != 4 {
		t.Fatalf("%d patches", len(ps))
	}
	// Archive first (it unpins), then pin, mute and the unread mark.
	want := []string{appstate.IndexArchive, appstate.IndexPin, appstate.IndexMute, appstate.IndexMarkChatAsRead}
	for i, p := range ps {
		if idx := p.Mutations[0].Index; idx[0] != want[i] || idx[1] != target.String() {
			t.Errorf("patch %d: %v", i, idx)
		}
	}
	if ps[3].Mutations[0].Value.MarkChatAsReadAction.GetRead() {
		t.Error("unread: true must send read: false")
	}
	end := ps[2].Mutations[0].Value.MuteAction.GetMuteEndTimestamp()
	if d := time.Until(time.UnixMilli(end)); d < 59*time.Minute || d > 61*time.Minute {
		t.Errorf("mute end in %v", d)
	}
	forever := chatPatches(target, ChatChange{Muted: bp(true)})
	if forever[0].Mutations[0].Value.MuteAction.GetMuteEndTimestamp() != -1 {
		t.Error("a mute without hours is forever (-1)")
	}
	archive := chatPatches(target, ChatChange{Archived: bp(true)})
	if len(archive[0].Mutations) != 2 {
		t.Error("archiving also unpins")
	}
}

func TestMutedState(t *testing.T) {
	now := time.Now()
	if m, u := mutedState(time.Time{}, now); m || u != nil {
		t.Error("zero: not muted")
	}
	if m, _ := mutedState(now.Add(-time.Hour), now); m {
		t.Error("a mute that ended")
	}
	if m, u := mutedState(now.Add(time.Hour), now); !m || u == nil {
		t.Error("a timed mute")
	}
	if m, u := mutedState(time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC), now); !m || u != nil {
		t.Error("forever")
	}
	if muteEnd(-1) != nil || muteEnd(0) != nil || muteEnd(now.Add(time.Hour).UnixMilli()) == nil {
		t.Error("muteEnd")
	}
}

func TestCheckPrivacy(t *testing.T) {
	fields, values, err := checkPrivacy(PrivacyChange{"readReceipts": "none", "lastSeen": "contacts", "callAdd": "known"})
	if err != nil {
		t.Fatal(err)
	}
	// In the fixed order of privacyFields, whatever the order asked.
	if len(fields) != 3 || fields[0].name != "lastSeen" || fields[1].name != "readReceipts" || fields[2].name != "callAdd" ||
		values[0] != types.PrivacySettingContacts || values[1] != types.PrivacySettingNone || values[2] != types.PrivacySettingKnown {
		t.Errorf("%v %v", fields, values)
	}
	for _, c := range []PrivacyChange{
		{},
		{"lastseen": "all"},
		{"readReceipts": "contacts"},
		{"online": "none"},
		{"callAdd": "contacts"},
		{"about": ""},
	} {
		if _, _, err := checkPrivacy(c); !errors.Is(err, ErrInvalidPrivacy) {
			t.Errorf("%v must be refused: %v", c, err)
		}
	}
}

func TestPublicPrivacy(t *testing.T) {
	p := publicPrivacy(types.PrivacySettings{LastSeen: "contacts", Online: "match_last_seen", Profile: "all", Status: "none",
		ReadReceipts: "all", GroupAdd: "contact_blacklist", CallAdd: "known"})
	if p.LastSeen != "contacts" || p.Online != "match_last_seen" || p.ProfilePhoto != "all" || p.About != "none" ||
		p.ReadReceipts != "all" || p.GroupAdd != "contact_blacklist" || p.CallAdd != "known" {
		t.Errorf("%+v", p)
	}
}

func TestChatJID(t *testing.T) {
	for _, ok := range []string{"5511900000002", "120363000000000001@g.us", "123456789012345@lid"} {
		if _, err := chatJID(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	if _, err := chatJID("120363000000000001@newsletter"); !errors.Is(err, ErrInvalidRecipient) {
		t.Errorf("channels are not organized: %v", err)
	}
}

func TestCloudChatsBlockPrivacy(t *testing.T) {
	m, _, _, _ := cloudManager(t)
	configured(t, m)
	ctx := context.Background()
	if _, err := m.UpdateChat(ctx, "x", "5511900000002", ChatChange{Archived: bp(true)}); !errors.Is(err, ErrCloudUnsupported) {
		t.Errorf("archive: %v", err)
	}
	if _, err := m.ChatState(ctx, "x", "5511900000002"); !errors.Is(err, ErrCloudUnsupported) {
		t.Errorf("chat state: %v", err)
	}
	if _, err := m.SetBlocked(ctx, "x", "5511900000002", true); !errors.Is(err, ErrCloudUnsupported) {
		t.Errorf("block: %v", err)
	}
	if _, err := m.GetPrivacy(ctx, "x"); !errors.Is(err, ErrCloudUnsupported) {
		t.Errorf("privacy: %v", err)
	}
	if _, err := m.SetBlocked(ctx, "x", "120363000000000001@g.us", true); !errors.Is(err, ErrInvalidRecipient) {
		t.Errorf("groups cannot be blocked: %v", err)
	}
}

func TestBlockBook(t *testing.T) {
	var b blockBook
	a := BlockedContact{Chat: "100000000000001@lid", ChatPn: "5511900000001@s.whatsapp.net"}
	c := BlockedContact{Chat: "100000000000002@lid"}
	if _, _, known := b.replace([]BlockedContact{a}); known {
		t.Error("the first list has nothing to compare with")
	}
	added, removed, known := b.replace([]BlockedContact{c})
	if !known || len(added) != 1 || added[0] != c || len(removed) != 1 || removed[0] != a {
		t.Errorf("added %v removed %v known %v", added, removed, known)
	}
	b.set(a, true) // blocked through the API: the notice that follows is not news
	if added, removed, _ := b.replace([]BlockedContact{c, a}); len(added) != 0 || len(removed) != 0 {
		t.Errorf("a change already recorded: %v %v", added, removed)
	}
	b.forget()
	if _, _, known := b.replace(nil); known {
		t.Error("forgotten on unlink")
	}
}
