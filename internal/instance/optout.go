package instance

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"go.mau.fi/whatsmeow/types"

	"github.com/firezaprepo/firezap-api/internal/store"
)

// Opt-out: contacts who asked a number not to message them again. The list always applies: a
// new message (text, media, contact, location, template, buttons…) to someone on it is refused
// with ErrOptedOut before anything is sent. Reactions, edits and deletions are not new messages
// and still work, and so do groups. With Settings.OptOut on, a contact who sends a stop word
// alone joins the list by themselves, and an opt-in word takes them off.

var (
	// ErrOptedOut is returned for a new message to a contact on the opt-out list.
	ErrOptedOut = errors.New("the contact opted out")
	// ErrInvalidOptOut is returned for opt-out settings or requests that cannot work.
	ErrInvalidOptOut = errors.New("invalid opt-out request")
	// ErrNotOptedOut is returned when removing a contact who is not on the list.
	ErrNotOptedOut = errors.New("the contact is not on the opt-out list")
)

// Default words, compared after normalizeWord. "cancelar" and the like are left out on purpose:
// "cancelar" alone usually means an order, not the messages.
var (
	defaultOptOutWords = []string{"parar", "pare", "sair", "stop", "descadastrar", "unsubscribe"}
	defaultOptInWords  = []string{"voltar", "start"}
)

const (
	maxOptWords   = 20
	maxOptWordLen = 40
	maxOptReply   = 1000
)

// OptOut is a contact on the opt-out list.
type OptOut = store.OptOut

// optOutStore keeps the opt-out list (store.Store).
type optOutStore interface {
	OptOuts(ctx context.Context, id string) ([]store.OptOut, error)
	AddOptOut(ctx context.Context, id string, o store.OptOut) error
	RemoveOptOut(ctx context.Context, id string, forms []string) (int64, error)
}

var accents = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c", "ñ", "n")

// normalizeWord makes "  Parar!! " and "PARAR" the same word: lower case, no accents, no
// punctuation or emoji around it, single spaces inside.
func normalizeWord(s string) string {
	s = accents.Replace(strings.ToLower(s))
	s = strings.TrimFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return strings.Join(strings.Fields(s), " ")
}

// cleanWords validates a list of opt-out or opt-in words; an empty list means the defaults.
func cleanWords(field string, list []string) ([]string, error) {
	out := []string{}
	for _, w := range list {
		n := normalizeWord(w)
		if n == "" {
			continue
		}
		if utf8.RuneCountInString(n) > maxOptWordLen {
			return nil, fmt.Errorf("%w: %s: %q is too long (max %d characters)", ErrInvalidOptOut, field, w, maxOptWordLen)
		}
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	if len(out) > maxOptWords {
		return nil, fmt.Errorf("%w: %s: at most %d words", ErrInvalidOptOut, field, maxOptWords)
	}
	return out, nil
}

// cleanOptSettings validates the opt-out part of the settings.
func cleanOptSettings(s *Settings) error {
	var err error
	if s.OptOutWords, err = cleanWords("optOutWords", s.OptOutWords); err != nil {
		return err
	}
	if s.OptInWords, err = cleanWords("optInWords", s.OptInWords); err != nil {
		return err
	}
	// The defaults are kept as "none set", so a later change of the defaults reaches them.
	if slices.Equal(s.OptOutWords, defaultOptOutWords) {
		s.OptOutWords = nil
	}
	if slices.Equal(s.OptInWords, defaultOptInWords) {
		s.OptInWords = nil
	}
	in := s.OptInWords
	if len(in) == 0 {
		in = defaultOptInWords
	}
	for _, w := range s.OptOutWords {
		if slices.Contains(in, w) {
			return fmt.Errorf("%w: %q cannot be both an opt-out and an opt-in word", ErrInvalidOptOut, w)
		}
	}
	s.OptOutReply, s.OptInReply = strings.TrimSpace(s.OptOutReply), strings.TrimSpace(s.OptInReply)
	if utf8.RuneCountInString(s.OptOutReply) > maxOptReply || utf8.RuneCountInString(s.OptInReply) > maxOptReply {
		return fmt.Errorf("%w: optOutReply and optInReply have at most %d characters", ErrInvalidOptOut, maxOptReply)
	}
	return nil
}

// withDefaultWords shows the words in effect: the defaults when none were set.
func withDefaultWords(s Settings) Settings {
	if len(s.OptOutWords) == 0 {
		s.OptOutWords = slices.Clone(defaultOptOutWords)
	}
	if len(s.OptInWords) == 0 {
		s.OptInWords = slices.Clone(defaultOptInWords)
	}
	return s
}

// optKeys returns the strings under which a form of a person is indexed: a phone-number JID in
// both forms of the Brazilian ninth digit, a LID as it is.
func optKeys(form string) []string {
	jid, err := types.ParseJID(form)
	if err != nil || jid.User == "" {
		return nil
	}
	jid = jid.ToNonAD()
	if jid.Server != types.DefaultUserServer {
		return []string{jid.String()}
	}
	var out []string
	for _, v := range phoneVariants(jid.User) {
		out = append(out, v+"@"+types.DefaultUserServer)
	}
	return out
}

// optIndex returns the instance's opt-out index (form → chat of the record), loading it once.
func (m *Manager) optIndex(ctx context.Context, rt *runtime) map[string]string {
	rt.mu.Lock()
	if rt.optLoaded {
		idx := rt.optouts
		rt.mu.Unlock()
		return idx
	}
	rt.mu.Unlock()
	idx := map[string]string{}
	if m.optDB != nil {
		list, err := m.optDB.OptOuts(ctx, rt.rec.ID)
		if err != nil {
			// Unsure: send rather than block every customer; try again on the next message.
			m.log.Error("opt-out: load the list", "instance", rt.rec.ID, "error", err)
			return idx
		}
		for _, o := range list {
			indexOptOut(idx, o)
		}
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if !rt.optLoaded {
		rt.optouts, rt.optLoaded = idx, true
	}
	return rt.optouts
}

func indexOptOut(idx map[string]string, o OptOut) {
	for _, f := range []string{o.Chat, o.Alt} {
		for _, k := range optKeys(f) {
			idx[k] = o.Chat
		}
	}
}

// optedOut tells whether any form of a person is on the opt-out list, and the chat it is under.
func (m *Manager) optedOut(ctx context.Context, rt *runtime, forms []string) (string, bool) {
	if len(forms) == 0 {
		return "", false
	}
	idx := m.optIndex(ctx, rt)
	rt.mu.Lock()
	defer rt.mu.Unlock()
	for _, f := range forms {
		for _, k := range optKeys(f) {
			if chat, ok := idx[k]; ok {
				return chat, true
			}
		}
	}
	return "", false
}

// checkOptOut refuses a new message to a contact on the list (automatic replies pass).
func (m *Manager) checkOptOut(ctx context.Context, rt *runtime, forms []string) error {
	if isAuto(ctx) {
		return nil
	}
	if chat, ok := m.optedOut(ctx, rt, forms); ok {
		return fmt.Errorf("%w: %s asked not to get messages from this number; they stay on the opt-out list until they send an opt-in word or are removed with DELETE /instances/{id}/optouts/{chat}",
			ErrOptedOut, chat)
	}
	return nil
}

// addOptOut records a contact on the list: in the database, then in memory.
func (m *Manager) addOptOut(ctx context.Context, rt *runtime, o OptOut) error {
	m.optIndex(ctx, rt)
	if m.optDB != nil {
		if err := m.optDB.AddOptOut(ctx, rt.rec.ID, o); err != nil {
			return err
		}
	}
	rt.mu.Lock()
	if rt.optouts == nil {
		rt.optouts = map[string]string{}
	}
	indexOptOut(rt.optouts, o)
	rt.mu.Unlock()
	return nil
}

// removeOptOut takes every record of a person off the list; false when there was none.
func (m *Manager) removeOptOut(ctx context.Context, rt *runtime, forms []string) (bool, error) {
	idx := m.optIndex(ctx, rt)
	rt.mu.Lock()
	chats := map[string]bool{}
	for _, f := range forms {
		for _, k := range optKeys(f) {
			if chat, ok := idx[k]; ok {
				chats[chat] = true
			}
		}
	}
	all := slices.Clone(forms)
	for k, chat := range idx {
		if chats[chat] {
			all = append(all, k)
		}
	}
	rt.mu.Unlock()
	if len(chats) == 0 {
		return false, nil
	}
	if m.optDB != nil {
		if _, err := m.optDB.RemoveOptOut(ctx, rt.rec.ID, all); err != nil {
			return false, err
		}
	}
	rt.mu.Lock()
	for k, chat := range rt.optouts {
		if chats[chat] {
			delete(rt.optouts, k)
		}
	}
	rt.mu.Unlock()
	return true, nil
}

// optTarget turns a phone number or a private-chat JID into the forms of that person.
func (m *Manager) optTarget(ctx context.Context, rt *runtime, chat string) (canonical, alt string, forms []string, err error) {
	if rt.isCloud() {
		digits, err := cloudTarget(chat)
		if err != nil {
			return "", "", nil, err
		}
		c := digits + "@" + types.DefaultUserServer
		return c, "", []string{c}, nil
	}
	jid, err := ParseRecipient(chat)
	if err != nil {
		return "", "", nil, err
	}
	jid = jid.ToNonAD()
	if jid.Server != types.DefaultUserServer && jid.Server != types.HiddenUserServer {
		return "", "", nil, fmt.Errorf("%w: chat must be a phone number or a private chat (groups and channels have no opt-out)", ErrInvalidOptOut)
	}
	rt.mu.Lock()
	cli := rt.client
	rt.mu.Unlock()
	forms = chatForms(ctx, cli, jid)
	canonical = jid.String()
	for _, f := range forms {
		if f == canonical {
			continue
		}
		if strings.HasSuffix(f, "@"+types.DefaultUserServer) && jid.Server == types.HiddenUserServer {
			canonical, alt = f, canonical // keep the phone number as the record, the LID as alt
		} else {
			alt = f
		}
	}
	return canonical, alt, forms, nil
}

// OptOuts returns the opt-out list of an instance, newest first.
func (m *Manager) OptOuts(ctx context.Context, id string) ([]OptOut, error) {
	rt, err := m.get(id)
	if err != nil {
		return nil, err
	}
	if m.optDB == nil {
		return []OptOut{}, nil
	}
	list, err := m.optDB.OptOuts(ctx, rt.rec.ID)
	if list == nil {
		list = []OptOut{}
	}
	return list, err
}

// AddOptOut puts a contact on the opt-out list by request (someone who asked by another channel).
func (m *Manager) AddOptOut(ctx context.Context, id, chat string) (OptOut, error) {
	rt, err := m.get(id)
	if err != nil {
		return OptOut{}, err
	}
	canonical, alt, forms, err := m.optTarget(ctx, rt, chat)
	if err != nil {
		return OptOut{}, err
	}
	if existing, ok := m.optedOut(ctx, rt, forms); ok {
		return OptOut{Chat: existing, Source: "api"}, nil
	}
	o := OptOut{Chat: canonical, Alt: alt, Source: "api", CreatedAt: time.Now().UTC()}
	if err := m.addOptOut(ctx, rt, o); err != nil {
		return OptOut{}, err
	}
	m.emitOptOut(rt, o, true)
	return o, nil
}

// RemoveOptOut takes a contact off the opt-out list.
func (m *Manager) RemoveOptOut(ctx context.Context, id, chat string) error {
	rt, err := m.get(id)
	if err != nil {
		return err
	}
	canonical, alt, forms, err := m.optTarget(ctx, rt, chat)
	if err != nil {
		return err
	}
	removed, err := m.removeOptOut(ctx, rt, forms)
	if err != nil {
		return err
	}
	if !removed {
		return ErrNotOptedOut
	}
	m.emitOptOut(rt, OptOut{Chat: canonical, Alt: alt, Source: "api"}, false)
	return nil
}

// emitOptOut sends the optout.update event.
func (m *Manager) emitOptOut(rt *runtime, o OptOut, optedOut bool) {
	data := map[string]any{"chat": o.Chat, "optedOut": optedOut, "source": o.Source}
	if strings.HasSuffix(o.Chat, "@"+types.DefaultUserServer) {
		data["chatPn"] = o.Chat
	}
	if o.Alt != "" {
		data["alt"] = o.Alt
	}
	if o.Word != "" {
		data["word"] = o.Word
	}
	m.emit(rt, "optout.update", data)
}

// A contact who keeps switching between the stop and opt-in words is still put on and taken off
// the list each time, but gets at most optReplyMax confirmations in optReplyWindow: each answer
// spends quota and exposes the number. Changing one's mind once (stop, then opt in) still gets
// both answers.
const (
	optReplyMax    = 3
	optReplyWindow = time.Hour
)

// replyGate remembers when each contact got its recent confirmations.
type replyGate struct {
	mu   sync.Mutex
	sent map[string][]time.Time
}

// allow reports whether a confirmation may go to a contact known by these forms (number, LID),
// and if so notes it as sent now.
func (g *replyGate) allow(now time.Time, forms ...string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.sent == nil {
		g.sent = map[string][]time.Time{}
	}
	recent := func(ts []time.Time) []time.Time {
		kept := ts[:0]
		for _, t := range ts {
			if now.Sub(t) < optReplyWindow {
				kept = append(kept, t)
			}
		}
		return kept
	}
	for _, f := range forms {
		g.sent[f] = recent(g.sent[f])
		if len(g.sent[f]) >= optReplyMax {
			return false
		}
	}
	if len(g.sent) >= 1000 {
		for f, ts := range g.sent {
			if len(recent(ts)) == 0 {
				delete(g.sent, f)
			}
		}
	}
	for _, f := range forms {
		g.sent[f] = append(g.sent[f], now)
	}
	return true
}

// stopWord looks at a text a contact sent in a private chat: a stop word alone puts them on the
// list, an opt-in word takes them off; reply sends the confirmation set in the settings.
func (m *Manager) stopWord(rt *runtime, chat, alt, text string, reply func(context.Context, string) error) {
	rt.mu.Lock()
	st := withDefaultWords(rt.rec.Settings)
	rt.mu.Unlock()
	if !st.OptOut {
		return
	}
	w := normalizeWord(text)
	if w == "" || utf8.RuneCountInString(w) > maxOptWordLen {
		return
	}
	stop, start := slices.Contains(st.OptOutWords, w), slices.Contains(st.OptInWords, w)
	if !stop && !start {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	forms := []string{chat}
	if alt != "" {
		forms = append(forms, alt)
	}
	_, already := m.optedOut(ctx, rt, forms)
	o := OptOut{Chat: chat, Alt: alt, Source: "keyword", Word: w, CreatedAt: time.Now().UTC()}
	var answer string
	switch {
	case stop && !already:
		if err := m.addOptOut(ctx, rt, o); err != nil {
			m.log.Error("opt-out: record", "instance", rt.rec.ID, "error", err)
			return
		}
		m.emitOptOut(rt, o, true)
		answer = st.OptOutReply
	case start && already:
		if _, err := m.removeOptOut(ctx, rt, forms); err != nil {
			m.log.Error("opt-out: remove", "instance", rt.rec.ID, "error", err)
			return
		}
		m.emitOptOut(rt, o, false)
		answer = st.OptInReply
	default:
		return
	}
	if answer != "" && reply != nil {
		if !rt.optReplies.allow(time.Now(), forms...) {
			m.log.Info("opt-out: confirmation skipped, this contact got several in the last hour", "instance", rt.rec.ID)
			return
		}
		if err := reply(autoSend(ctx), answer); err != nil {
			m.log.Warn("opt-out: confirmation not sent", "instance", rt.rec.ID, "error", err)
		}
	}
}
