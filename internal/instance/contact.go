package instance

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"unicode/utf8"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

// ErrInvalidContact is returned for a contact card that cannot be sent.
var ErrInvalidContact = errors.New("invalid contact")

const (
	maxContactsPerMessage = 10
	maxContactField       = 200
)

// ContactCard is one person in a contact message.
type ContactCard struct {
	Name         string `json:"name"`
	Phone        string `json:"phone"`
	Organization string `json:"organization,omitempty"`
	Email        string `json:"email,omitempty"`
}

// vcardEscape escapes a vCard 3.0 text value.
func vcardEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`)
	return r.Replace(strings.TrimSpace(s))
}

// formatPhone shows a number the way the phone's contact card displays it: "+" and the digits.
func formatPhone(digits string) string {
	return "+" + digits
}

// buildVCard writes the card WhatsApp's apps read: the waid parameter makes the "Message" and
// "Add contact" buttons point to the WhatsApp account of that number.
func buildVCard(c ContactCard, digits string) string {
	var b strings.Builder
	b.WriteString("BEGIN:VCARD\nVERSION:3.0\n")
	name := vcardEscape(c.Name)
	fmt.Fprintf(&b, "N:;%s;;;\nFN:%s\n", name, name)
	if c.Organization != "" {
		fmt.Fprintf(&b, "ORG:%s;\n", vcardEscape(c.Organization))
	}
	if c.Email != "" {
		fmt.Fprintf(&b, "EMAIL;type=INTERNET:%s\n", vcardEscape(c.Email))
	}
	fmt.Fprintf(&b, "TEL;type=CELL;type=VOICE;waid=%s:%s\n", digits, formatPhone(digits))
	b.WriteString("END:VCARD")
	return b.String()
}

// contactMessage checks the cards and builds the message: one card, or a list of up to 10.
func contactMessage(cards []ContactCard) (*waE2E.Message, error) {
	if len(cards) == 0 || len(cards) > maxContactsPerMessage {
		return nil, fmt.Errorf("%w: send 1 to %d contacts", ErrInvalidContact, maxContactsPerMessage)
	}
	built := make([]*waE2E.ContactMessage, 0, len(cards))
	for i, c := range cards {
		c.Name, c.Organization, c.Email = strings.TrimSpace(c.Name), strings.TrimSpace(c.Organization), strings.TrimSpace(c.Email)
		if c.Name == "" || utf8.RuneCountInString(c.Name) > maxContactField ||
			utf8.RuneCountInString(c.Organization) > maxContactField || len(c.Email) > maxContactField {
			return nil, fmt.Errorf("%w: contact %d needs a name (max %d characters per field)", ErrInvalidContact, i+1, maxContactField)
		}
		if c.Email != "" {
			if _, err := mail.ParseAddress(c.Email); err != nil {
				return nil, fmt.Errorf("%w: contact %d has an invalid email", ErrInvalidContact, i+1)
			}
		}
		jid, err := ParseRecipient(c.Phone)
		if err != nil || strings.Contains(c.Phone, "@") {
			return nil, fmt.Errorf("%w: contact %d needs a phone number with country code", ErrInvalidContact, i+1)
		}
		built = append(built, &waE2E.ContactMessage{DisplayName: proto.String(c.Name), Vcard: proto.String(buildVCard(c, jid.User))})
	}
	if len(built) == 1 {
		return &waE2E.Message{ContactMessage: built[0]}, nil
	}
	return &waE2E.Message{ContactsArrayMessage: &waE2E.ContactsArrayMessage{
		DisplayName: proto.String(fmt.Sprintf("%d contacts", len(built))),
		Contacts:    built,
	}}, nil
}

// SendContacts sends one or more contact cards, optionally as a reply.
func (m *Manager) SendContacts(ctx context.Context, id, to string, cards []ContactCard, quote *Quote) (Sent, error) {
	msg, err := contactMessage(cards)
	if err != nil {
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
	if jid, err = m.recipient(ctx, rt, cli, jid); err != nil {
		return Sent{}, err
	}
	ci, err := quoteContext(cli, jid, quote)
	if err != nil {
		return Sent{}, err
	}
	msgID, err := m.pacedNew(ctx, rt, cli, jid, withContext(msg, ci))
	return Sent{ID: msgID, To: jid.String()}, err
}
