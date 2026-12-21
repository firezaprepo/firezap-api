package instance

import (
	"context"
	"errors"
	"fmt"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
)

// ErrInvalidMention is returned for mentions that cannot work.
var ErrInvalidMention = errors.New("invalid mentions")

// maxMentionNumbers bounds an explicit list of people to mention.
const maxMentionNumbers = 256

// Mentions are the group members a text or media message notifies. The text does not need to
// carry "@number" for them: WhatsApp notifies everyone listed (the phone only highlights the
// ones written in the text).
type Mentions struct {
	All     bool     // every member of the group, except this number
	Numbers []string // phone numbers or LIDs of members
}

func (x Mentions) empty() bool { return !x.All && len(x.Numbers) == 0 }

// mentionList picks the accounts to mention among the members of a group, in the form the
// group uses (phone number or LID). own are this number's own accounts, never mentioned.
func mentionList(info *types.GroupInfo, own []types.JID, x Mentions) ([]string, error) {
	if len(x.Numbers) > maxMentionNumbers {
		return nil, fmt.Errorf("%w: at most %d numbers", ErrInvalidMention, maxMentionNumbers)
	}
	isOwn := func(p types.GroupParticipant) bool {
		for _, o := range own {
			if o.IsEmpty() {
				continue
			}
			if p.JID.User == o.User || p.PhoneNumber.User == o.User || p.LID.User == o.User {
				return true
			}
		}
		return false
	}
	seen := map[string]bool{}
	var out []string
	add := func(j types.JID) {
		s := j.ToNonAD().String()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if x.All {
		for _, p := range info.Participants {
			if !isOwn(p) && !p.JID.IsEmpty() {
				add(p.JID)
			}
		}
	}
	for _, n := range x.Numbers {
		j, err := ParseRecipient(n)
		if err != nil || (j.Server != types.DefaultUserServer && j.Server != types.HiddenUserServer) {
			return nil, fmt.Errorf("%w: %q is not a phone number or LID", ErrInvalidMention, n)
		}
		p, ok := findMember(info, j)
		if !ok {
			return nil, fmt.Errorf("%w: %q is not a member of the group", ErrInvalidMention, n)
		}
		add(p.JID)
	}
	return out, nil
}

// findMember finds a group member by phone number (with or without the Brazilian ninth digit)
// or by LID.
func findMember(info *types.GroupInfo, j types.JID) (types.GroupParticipant, bool) {
	users := []string{j.User}
	if j.Server == types.DefaultUserServer {
		users = phoneVariants(j.User)
	}
	for _, p := range info.Participants {
		for _, u := range users {
			switch j.Server {
			case types.HiddenUserServer:
				if p.LID.User == u || (p.JID.Server == types.HiddenUserServer && p.JID.User == u) {
					return p, true
				}
			default:
				if p.PhoneNumber.User == u || (p.JID.Server == types.DefaultUserServer && p.JID.User == u) {
					return p, true
				}
			}
		}
	}
	return types.GroupParticipant{}, false
}

// withMentions adds the mentions to a message's context (creating it when there is none).
func (m *Manager) withMentions(ctx context.Context, cli *whatsmeow.Client, chat types.JID, ci *waE2E.ContextInfo, x Mentions) (*waE2E.ContextInfo, error) {
	if x.empty() {
		return ci, nil
	}
	if chat.Server != types.GroupServer {
		return nil, fmt.Errorf("%w: mentions only work in groups", ErrInvalidMention)
	}
	info, err := cli.GetGroupInfo(ctx, chat)
	if err != nil {
		return nil, err
	}
	var own []types.JID
	if cli.Store != nil && cli.Store.ID != nil {
		own = []types.JID{*cli.Store.ID, cli.Store.LID}
	}
	list, err := mentionList(info, own, x)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return ci, nil
	}
	if ci == nil {
		ci = &waE2E.ContextInfo{}
	}
	ci.MentionedJID = list
	return ci, nil
}
