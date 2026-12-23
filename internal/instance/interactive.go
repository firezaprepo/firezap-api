package instance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Reply buttons and lists (Cloud API mode). They are official on the Cloud API; linked devices
// do not get them (WhatsApp hides them outside the official API), so Web mode refuses them.
// The person's choice arrives as a button_reply or list_reply message, with the id given here.

// ErrInvalidInteractive is a button or list message that cannot work.
var ErrInvalidInteractive = errors.New("invalid interactive message")

// Meta's limits, in characters.
const (
	maxInteractiveBody   = 1024
	maxInteractiveHeader = 60
	maxInteractiveFooter = 60
	maxButtons           = 3
	maxButtonTitle       = 20
	maxButtonID          = 256
	maxListButton        = 20
	maxListSections      = 10
	maxListRows          = 10
	maxRowTitle          = 24
	maxRowDescription    = 72
	maxRowID             = 200
	maxSectionTitle      = 24
)

// Button is a reply button.
type Button struct {
	ID    string // comes back in the reply; up to 256 characters
	Title string // shown on the button; up to 20 characters
}

// ButtonsMessage is a text with up to three reply buttons.
type ButtonsMessage struct {
	Header  string // optional, up to 60 characters
	Text    string // required, up to 1024 characters
	Footer  string // optional, up to 60 characters
	Buttons []Button
	Quote   *Quote
}

// ListRow is an option of a list.
type ListRow struct {
	ID          string // comes back in the reply; up to 200 characters
	Title       string // up to 24 characters
	Description string // optional, up to 72 characters
}

// ListSection groups options of a list.
type ListSection struct {
	Title string // required when there is more than one section; up to 24 characters
	Rows  []ListRow
}

// ListMessage is a text with a button that opens a list of up to ten options.
type ListMessage struct {
	Header   string
	Text     string
	Footer   string
	Button   string // label of the button that opens the list; up to 20 characters
	Sections []ListSection
	Quote    *Quote
}

func badInteractive(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalidInteractive}, args...)...)
}

func checkText(name, s string, max int, required bool) error {
	n := utf8.RuneCountInString(s)
	switch {
	case required && strings.TrimSpace(s) == "":
		return badInteractive("%s is required", name)
	case n > max:
		return badInteractive("%s has %d characters; WhatsApp allows %d", name, n, max)
	}
	return nil
}

// frame builds the parts every interactive message has.
func frame(kind, header, text, footer string) (map[string]any, error) {
	if err := checkText("text", text, maxInteractiveBody, true); err != nil {
		return nil, err
	}
	if err := checkText("header", header, maxInteractiveHeader, false); err != nil {
		return nil, err
	}
	if err := checkText("footer", footer, maxInteractiveFooter, false); err != nil {
		return nil, err
	}
	in := map[string]any{"type": kind, "body": map[string]any{"text": text}}
	if strings.TrimSpace(header) != "" {
		in["header"] = map[string]any{"type": "text", "text": header}
	}
	if strings.TrimSpace(footer) != "" {
		in["footer"] = map[string]any{"text": footer}
	}
	return in, nil
}

func buttonsPayload(b ButtonsMessage) (map[string]any, error) {
	in, err := frame("button", b.Header, b.Text, b.Footer)
	if err != nil {
		return nil, err
	}
	if len(b.Buttons) == 0 || len(b.Buttons) > maxButtons {
		return nil, badInteractive("send 1 to %d buttons", maxButtons)
	}
	seen := map[string]bool{}
	list := make([]map[string]any, 0, len(b.Buttons))
	for n, btn := range b.Buttons {
		if err := checkText(fmt.Sprintf("buttons[%d].id", n), btn.ID, maxButtonID, true); err != nil {
			return nil, err
		}
		if err := checkText(fmt.Sprintf("buttons[%d].title", n), btn.Title, maxButtonTitle, true); err != nil {
			return nil, err
		}
		if seen[btn.ID] {
			return nil, badInteractive("button ids must be different (%q repeats)", btn.ID)
		}
		seen[btn.ID] = true
		list = append(list, map[string]any{"type": "reply", "reply": map[string]any{"id": btn.ID, "title": btn.Title}})
	}
	in["action"] = map[string]any{"buttons": list}
	return in, nil
}

func listPayload(l ListMessage) (map[string]any, error) {
	in, err := frame("list", l.Header, l.Text, l.Footer)
	if err != nil {
		return nil, err
	}
	if err := checkText("button", l.Button, maxListButton, true); err != nil {
		return nil, err
	}
	if len(l.Sections) == 0 || len(l.Sections) > maxListSections {
		return nil, badInteractive("send 1 to %d sections", maxListSections)
	}
	seen, rows := map[string]bool{}, 0
	sections := make([]map[string]any, 0, len(l.Sections))
	for s, sec := range l.Sections {
		if err := checkText(fmt.Sprintf("sections[%d].title", s), sec.Title, maxSectionTitle, len(l.Sections) > 1); err != nil {
			return nil, err
		}
		if len(sec.Rows) == 0 {
			return nil, badInteractive("sections[%d] has no rows", s)
		}
		out := make([]map[string]any, 0, len(sec.Rows))
		for r, row := range sec.Rows {
			rows++
			at := fmt.Sprintf("sections[%d].rows[%d]", s, r)
			if err := checkText(at+".id", row.ID, maxRowID, true); err != nil {
				return nil, err
			}
			if err := checkText(at+".title", row.Title, maxRowTitle, true); err != nil {
				return nil, err
			}
			if err := checkText(at+".description", row.Description, maxRowDescription, false); err != nil {
				return nil, err
			}
			if seen[row.ID] {
				return nil, badInteractive("row ids must be different (%q repeats)", row.ID)
			}
			seen[row.ID] = true
			item := map[string]any{"id": row.ID, "title": row.Title}
			if row.Description != "" {
				item["description"] = row.Description
			}
			out = append(out, item)
		}
		sec := map[string]any{"rows": out}
		if strings.TrimSpace(l.Sections[s].Title) != "" {
			sec["title"] = l.Sections[s].Title
		}
		sections = append(sections, sec)
	}
	if rows > maxListRows {
		return nil, badInteractive("a list has at most %d rows in all its sections (got %d)", maxListRows, rows)
	}
	in["action"] = map[string]any{"button": l.Button, "sections": sections}
	return in, nil
}

// sendInteractive sends a button or list message built by build.
func (m *Manager) sendInteractive(ctx context.Context, id, to string, quote *Quote, build func() (map[string]any, error)) (Sent, error) {
	rt, err := m.get(id)
	if err != nil {
		return Sent{}, err
	}
	if !rt.isCloud() {
		return Sent{}, fmt.Errorf("%w: buttons and lists are official only on the Cloud API; WhatsApp does not show them on linked devices", ErrNotCloud)
	}
	digits, err := cloudTarget(to)
	if err != nil {
		return Sent{}, err
	}
	in, err := build()
	if err != nil {
		return Sent{}, err
	}
	payload := map[string]any{"type": "interactive", "interactive": in}
	if err := cloudContext(payload, quote); err != nil {
		return Sent{}, err
	}
	return m.cloudSend(ctx, rt, digits, payload, true, true)
}

// SendButtons sends a text with up to three reply buttons (Cloud API mode).
func (m *Manager) SendButtons(ctx context.Context, id, to string, b ButtonsMessage) (Sent, error) {
	return m.sendInteractive(ctx, id, to, b.Quote, func() (map[string]any, error) { return buttonsPayload(b) })
}

// SendList sends a text with a list of up to ten options (Cloud API mode).
func (m *Manager) SendList(ctx context.Context, id, to string, l ListMessage) (Sent, error) {
	return m.sendInteractive(ctx, id, to, l.Quote, func() (map[string]any, error) { return listPayload(l) })
}
