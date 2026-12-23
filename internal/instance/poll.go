package instance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/firezaprepo/firezap-api/internal/store"
)

// ErrInvalidPoll is a poll that cannot be sent.
var ErrInvalidPoll = errors.New("invalid poll")

// Limits of WhatsApp's poll form.
const (
	maxPollName    = 255
	maxPollOption  = 100
	minPollOptions = 2
	maxPollOptions = 12
	// pollDays is how long a poll is remembered to tell its votes by option name.
	pollDays = 30
)

// Poll is a poll to send. Multiple lets each person pick any number of options; otherwise one.
type Poll struct {
	Name     string
	Options  []string
	Multiple bool
}

// pollStore keeps the polls a number saw, to name the options of a vote.
type pollStore interface {
	SavePoll(ctx context.Context, id string, p store.Poll) error
	PollByID(ctx context.Context, id, messageID string) (store.Poll, bool, error)
	PrunePolls(ctx context.Context, before time.Time) (int64, error)
}

func checkPoll(p *Poll) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || utf8.RuneCountInString(p.Name) > maxPollName {
		return fmt.Errorf("%w: name is required (up to %d characters)", ErrInvalidPoll, maxPollName)
	}
	if len(p.Options) < minPollOptions || len(p.Options) > maxPollOptions {
		return fmt.Errorf("%w: a poll has %d to %d options", ErrInvalidPoll, minPollOptions, maxPollOptions)
	}
	seen := map[string]bool{}
	for i, o := range p.Options {
		o = strings.TrimSpace(o)
		if o == "" || utf8.RuneCountInString(o) > maxPollOption || strings.ContainsAny(o, "\r\n") {
			return fmt.Errorf("%w: each option takes 1 to %d characters on one line", ErrInvalidPoll, maxPollOption)
		}
		if seen[o] {
			return fmt.Errorf("%w: options must be different (%q twice): votes are told apart by the option text", ErrInvalidPoll, o)
		}
		seen[o] = true
		p.Options[i] = o
	}
	return nil
}

// SendPoll sends a poll to a person or a group (Web mode). Votes arrive as poll.vote events.
func (m *Manager) SendPoll(ctx context.Context, id, to string, p Poll) (Sent, error) {
	if err := checkPoll(&p); err != nil {
		return Sent{}, err
	}
	jid, err := ParseRecipient(to)
	if err != nil {
		return Sent{}, err
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return Sent{}, err
	}
	if jid.Server == types.NewsletterServer {
		return Sent{}, fmt.Errorf("%w: polls go to people and groups, not channels", ErrInvalidPoll)
	}
	if jid, err = m.recipient(ctx, rt, cli, jid); err != nil {
		return Sent{}, err
	}
	selectable := 1
	if p.Multiple {
		selectable = 0
	}
	msgID, err := m.pacedNew(ctx, rt, cli, jid, cli.BuildPollCreation(p.Name, p.Options, selectable))
	if err == nil {
		m.savePoll(rt, store.Poll{MessageID: msgID, Chat: jid.String(), Name: p.Name, Options: p.Options})
	}
	return Sent{ID: msgID, To: jid.String()}, err
}

// savePoll remembers a poll; failures only cost the option names of its votes.
func (m *Manager) savePoll(rt *runtime, p store.Poll) {
	if m.polls == nil || p.MessageID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.polls.SavePoll(ctx, rt.rec.ID, p); err != nil {
		m.log.Error("poll: record", "instance", rt.rec.ID, "error", err)
	}
}

// pollVote decrypts a vote (any poll this number received or sent: the poll's secret travels
// with it) and emits poll.vote with the options chosen. A vote replaces the voter's earlier one;
// an empty selection means the vote was taken back.
func (m *Manager) pollVote(rt *runtime, cli *whatsmeow.Client, e *events.Message) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	vote, err := cli.DecryptPollVote(ctx, e)
	if err != nil {
		m.log.Debug("poll: vote not decrypted", "instance", rt.rec.ID, "error", err)
		return
	}
	pollID := e.Message.GetPollUpdateMessage().GetPollCreationMessageKey().GetID()
	lids := lidsOf(cli)
	data := map[string]any{
		"pollId":    pollID,
		"chat":      e.Info.Chat.String(),
		"voter":     e.Info.Sender.String(),
		"voterPn":   phoneJID(ctx, lids, e.Info.Sender, e.Info.SenderAlt),
		"fromMe":    e.Info.IsFromMe,
		"timestamp": e.Info.Timestamp.UTC(),
		"selected":  []string{},
	}
	if ChatType(e.Info.Chat) == "private" {
		alt := e.Info.SenderAlt
		if e.Info.IsFromMe {
			alt = e.Info.RecipientAlt
		}
		data["chatPn"] = phoneJID(ctx, lids, e.Info.Chat, alt)
	}
	hashes := vote.GetSelectedOptions()
	known := false
	if m.polls != nil {
		p, ok, err := m.polls.PollByID(ctx, rt.rec.ID, pollID)
		if err != nil {
			m.log.Error("poll: read", "instance", rt.rec.ID, "error", err)
		}
		if ok {
			known = true
			data["name"] = p.Name
			data["selected"] = matchOptions(p.Options, hashes)
		}
	}
	if !known && len(hashes) > 0 {
		hx := make([]string, len(hashes))
		for i, h := range hashes {
			hx[i] = hex.EncodeToString(h)
		}
		data["selectedHashes"] = hx // SHA-256 of each option's text
	}
	m.emit(rt, "poll.vote", data)
}

// matchOptions names the options whose SHA-256 is among the hashes, in the poll's order.
func matchOptions(options []string, hashes [][]byte) []string {
	out := []string{}
	for _, o := range options {
		sum := sha256.Sum256([]byte(o))
		for _, h := range hashes {
			if bytes.Equal(sum[:], h) {
				out = append(out, o)
				break
			}
		}
	}
	return out
}

// prunePolls forgets polls older than pollDays, every hour.
func (m *Manager) prunePolls() {
	if m.polls == nil {
		return
	}
	prune := func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := m.polls.PrunePolls(ctx, time.Now().Add(-pollDays*24*time.Hour)); err != nil {
			m.log.Error("poll: prune", "error", err)
		}
	}
	prune()
	for range time.Tick(time.Hour) {
		prune()
	}
}
