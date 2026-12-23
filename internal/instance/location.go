package instance

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"unicode/utf8"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

// ErrInvalidLocation is a location that cannot be sent.
var ErrInvalidLocation = errors.New("invalid location")

// Location is a place to send: a pin on the map, with an optional name and address.
type Location struct {
	Latitude  float64
	Longitude float64
	Name      string
	Address   string
	URL       string // Web mode only: a link shown under the place
	Quote     *Quote
}

const maxLocationText = 1000

func checkLocation(l *Location) error {
	if math.IsNaN(l.Latitude) || math.IsNaN(l.Longitude) || l.Latitude < -90 || l.Latitude > 90 || l.Longitude < -180 || l.Longitude > 180 {
		return fmt.Errorf("%w: latitude must be between -90 and 90 and longitude between -180 and 180", ErrInvalidLocation)
	}
	l.Name, l.Address, l.URL = strings.TrimSpace(l.Name), strings.TrimSpace(l.Address), strings.TrimSpace(l.URL)
	if utf8.RuneCountInString(l.Name) > maxLocationText || utf8.RuneCountInString(l.Address) > maxLocationText {
		return fmt.Errorf("%w: name and address take up to %d characters", ErrInvalidLocation, maxLocationText)
	}
	if l.URL != "" {
		u, err := url.Parse(l.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(l.URL) > 2000 {
			return fmt.Errorf("%w: url must be an http or https address", ErrInvalidLocation)
		}
	}
	return nil
}

// SendLocation sends a location, optionally as a reply.
func (m *Manager) SendLocation(ctx context.Context, id, to string, l Location) (Sent, error) {
	if err := checkLocation(&l); err != nil {
		return Sent{}, err
	}
	if rt, ok := m.cloudRuntime(id); ok {
		return m.cloudLocation(ctx, rt, to, l)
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
	ci, err := quoteContext(cli, jid, l.Quote)
	if err != nil {
		return Sent{}, err
	}
	loc := &waE2E.LocationMessage{DegreesLatitude: proto.Float64(l.Latitude), DegreesLongitude: proto.Float64(l.Longitude)}
	if l.Name != "" {
		loc.Name = proto.String(l.Name)
	}
	if l.Address != "" {
		loc.Address = proto.String(l.Address)
	}
	if l.URL != "" {
		loc.URL = proto.String(l.URL)
	}
	msgID, err := m.pacedNew(ctx, rt, cli, jid, withContext(&waE2E.Message{LocationMessage: loc}, ci))
	return Sent{ID: msgID, To: jid.String()}, err
}

func (m *Manager) cloudLocation(ctx context.Context, rt *runtime, to string, l Location) (Sent, error) {
	if l.URL != "" {
		return Sent{}, fmt.Errorf("%w: url is not available in Cloud API mode", ErrInvalidLocation)
	}
	digits, err := cloudTarget(to)
	if err != nil {
		return Sent{}, err
	}
	loc := map[string]any{"latitude": l.Latitude, "longitude": l.Longitude}
	if l.Name != "" {
		loc["name"] = l.Name
	}
	if l.Address != "" {
		loc["address"] = l.Address
	}
	payload := map[string]any{"type": "location", "location": loc}
	if err := cloudContext(payload, l.Quote); err != nil {
		return Sent{}, err
	}
	return m.cloudSend(ctx, rt, digits, payload, true, true)
}
