package instance

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

// ErrInvalidStatus is a status (story) that cannot be posted.
var ErrInvalidStatus = errors.New("invalid status")

const (
	maxStatusText     = 700
	defaultStatusBack = "#1E3A5F"
)

// StatusPost is a status (WhatsApp's 24-hour stories) to post: a text on a colored background,
// or an image or video with an optional caption (Media.Kind "image" or "video").
type StatusPost struct {
	Text       string
	Background string // "#RRGGBB", text statuses
	Font       int    // text statuses: one of WhatsApp's fonts (0 = default)
	Media      *OutgoingMedia
}

// parseColor reads "#RRGGBB" as an opaque ARGB value.
func parseColor(s string) (uint32, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, false
	}
	return 0xFF000000 | uint32(v), true
}

// statusMessage builds the message of a text status.
func statusMessage(p StatusPost) (*waE2E.Message, error) {
	text := strings.TrimSpace(p.Text)
	if text == "" || utf8.RuneCountInString(text) > maxStatusText {
		return nil, fmt.Errorf("%w: a text status takes 1 to %d characters", ErrInvalidStatus, maxStatusText)
	}
	back := p.Background
	if back == "" {
		back = defaultStatusBack
	}
	argb, ok := parseColor(back)
	if !ok {
		return nil, fmt.Errorf("%w: backgroundColor must look like #1E3A5F", ErrInvalidStatus)
	}
	if _, ok := waE2E.ExtendedTextMessage_FontType_name[int32(p.Font)]; !ok {
		return nil, fmt.Errorf("%w: font must be one of WhatsApp's fonts (0 to 10, except 3 to 5)", ErrInvalidStatus)
	}
	return &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
		Text:           proto.String(text),
		BackgroundArgb: proto.Uint32(argb),
		TextArgb:       proto.Uint32(0xFFFFFFFF),
		Font:           waE2E.ExtendedTextMessage_FontType(p.Font).Enum(),
	}}, nil
}

// PostStatus posts a status (Web mode). WhatsApp shows it for 24 hours to the contacts allowed
// by the phone's status privacy. It goes through the sending limits as one message.
func (m *Manager) PostStatus(ctx context.Context, id string, p StatusPost) (Sent, error) {
	var msg *waE2E.Message
	if p.Media == nil {
		var err error
		if msg, err = statusMessage(p); err != nil {
			return Sent{}, err
		}
	} else {
		if p.Media.Kind != "image" && p.Media.Kind != "video" {
			return Sent{}, fmt.Errorf("%w: type must be text, image or video", ErrInvalidStatus)
		}
		if utf8.RuneCountInString(p.Media.Caption) > maxStatusText {
			return Sent{}, fmt.Errorf("%w: a caption takes up to %d characters", ErrInvalidStatus, maxStatusText)
		}
		if err := prepareOutgoing(p.Media); err != nil {
			return Sent{}, err
		}
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return Sent{}, err
	}
	if p.Media != nil {
		up, err := cli.Upload(ctx, p.Media.Data, mediaTypes[p.Media.Kind])
		if err != nil {
			return Sent{}, fmt.Errorf("%w: media upload failed: %v", ErrSendFailed, err)
		}
		msg = buildMediaMessage(*p.Media, up)
	}
	msgID, err := m.paced(ctx, rt, cli, types.StatusBroadcastJID, msg)
	return Sent{ID: msgID, To: types.StatusBroadcastJID.String()}, err
}

// DeleteStatus removes a status this number posted.
func (m *Manager) DeleteStatus(ctx context.Context, id, messageID string) error {
	if !validMessageID(messageID) {
		return fmt.Errorf("%w: the status id is missing or invalid", ErrInvalidMessageRef)
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return err
	}
	_, err = m.paced(ctx, rt, cli, types.StatusBroadcastJID, cli.BuildRevoke(types.StatusBroadcastJID, types.EmptyJID, messageID))
	return err
}
