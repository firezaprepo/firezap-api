package instance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // decoder: group photos may be sent as PNG
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
)

// Photo errors returned to the HTTP layer.
var (
	ErrNoPhoto     = errors.New("no profile photo is set")
	ErrPhotoHidden = errors.New("the profile photo is hidden from this number by privacy settings")
)

const (
	photoSide    = 640 // WhatsApp shows profile photos as 640×640
	minPhotoSide = 192 // smaller images look blurry on the phone
	photoTTL     = time.Hour
	photoCache   = 5000
)

// ProfilePhoto is the address of a profile photo. WhatsApp's link expires after some days:
// download the file instead of storing the link.
type ProfilePhoto struct {
	URL  string `json:"url"`
	ID   string `json:"id"`
	Type string `json:"type"` // "image" (full size) or "preview" (thumbnail)
}

type photoEntry struct {
	photo *ProfilePhoto // nil: none, err says why
	err   error
	at    time.Time
}

// photoBook caches profile photo lookups: a contact list that shows avatars would otherwise ask
// WhatsApp again on every screen.
type photoBook struct {
	mu      sync.Mutex
	entries map[string]photoEntry
}

func (b *photoBook) get(key string, now time.Time) (photoEntry, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.entries[key]
	return e, ok && now.Sub(e.at) < photoTTL
}

func (b *photoBook) put(key string, e photoEntry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.entries == nil || len(b.entries) >= photoCache {
		b.entries = map[string]photoEntry{}
	}
	b.entries[key] = e
}

func (b *photoBook) drop(key string) {
	b.mu.Lock()
	delete(b.entries, key)
	b.mu.Unlock()
}

// Photo returns the profile photo of a contact, group or channel. preview asks for the
// thumbnail instead of the full image.
func (m *Manager) Photo(ctx context.Context, id, of string, preview bool) (ProfilePhoto, error) {
	jid, err := ParseRecipient(of)
	if err != nil {
		return ProfilePhoto{}, err
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return ProfilePhoto{}, err
	}
	if jid, err = m.recipient(ctx, rt, cli, jid); err != nil {
		return ProfilePhoto{}, err
	}
	jid = jid.ToNonAD()
	key := fmt.Sprintf("%s|%t", jid, preview)
	now := time.Now()
	if e, ok := rt.photos.get(key, now); ok {
		if e.photo == nil {
			return ProfilePhoto{}, e.err
		}
		return *e.photo, nil
	}
	info, err := cli.GetProfilePictureInfo(ctx, jid, &whatsmeow.GetProfilePictureParams{Preview: preview})
	switch {
	case errors.Is(err, whatsmeow.ErrProfilePictureNotSet), err == nil && info == nil:
		rt.photos.put(key, photoEntry{err: ErrNoPhoto, at: now})
		return ProfilePhoto{}, ErrNoPhoto
	case errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized):
		rt.photos.put(key, photoEntry{err: ErrPhotoHidden, at: now})
		return ProfilePhoto{}, ErrPhotoHidden
	case err != nil:
		return ProfilePhoto{}, err
	}
	p := &ProfilePhoto{URL: info.URL, ID: info.ID, Type: info.Type}
	rt.photos.put(key, photoEntry{photo: p, at: now})
	return *p, nil
}

// squarePhoto turns a JPEG or PNG into the square 640×640 JPEG WhatsApp expects: cropped to the
// center, scaled down by averaging (never up), with transparency on white.
func squarePhoto(data []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: the photo must be a JPEG or PNG image", ErrInvalidMedia)
	}
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	if side < minPhotoSide {
		return nil, fmt.Errorf("%w: the photo must be at least %d×%d pixels", ErrInvalidMedia, minPhotoSide, minPhotoSide)
	}
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	out := min(side, photoSide)
	dst := image.NewRGBA(image.Rect(0, 0, out, out))
	for y := 0; y < out; y++ {
		sy0, sy1 := y0+y*side/out, y0+(y+1)*side/out
		for x := 0; x < out; x++ {
			sx0, sx1 := x0+x*side/out, x0+(x+1)*side/out
			var r, g, bl, n uint64
			for sy := sy0; sy < max(sy1, sy0+1); sy++ {
				for sx := sx0; sx < max(sx1, sx0+1); sx++ {
					cr, cg, cb, ca := src.At(sx, sy).RGBA()
					// Composite on white: a transparent PNG would otherwise turn black.
					white := 0xffff - ca
					r += uint64(cr + white)
					g += uint64(cg + white)
					bl += uint64(cb + white)
					n++
				}
			}
			dst.Set(x, y, color.RGBA64{R: uint16(r / n), G: uint16(g / n), B: uint16(bl / n), A: 0xffff})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 88}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// SetGroupPhoto changes the photo of a group or community (data nil removes it). This number
// must be an admin when the group is locked.
func (m *Manager) SetGroupPhoto(ctx context.Context, id, group string, data []byte) error {
	jid, err := ParseGroupJID(group)
	if err != nil {
		return err
	}
	var photo []byte
	if data != nil {
		if photo, err = squarePhoto(data); err != nil {
			return err
		}
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return err
	}
	err = m.throttled(ctx, rt, 1, func() error {
		_, err := cli.SetGroupPhoto(ctx, jid, photo)
		return err
	})
	if err == nil {
		rt.photos.drop(fmt.Sprintf("%s|%t", jid, true))
		rt.photos.drop(fmt.Sprintf("%s|%t", jid, false))
	}
	return err
}
