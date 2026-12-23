package instance

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

// ErrInvalidProfile is a profile change that cannot be made.
var ErrInvalidProfile = errors.New("invalid profile")

// Limits of WhatsApp's profile fields.
const (
	maxProfileName    = 25
	maxProfileAbout   = 139
	maxBusinessDesc   = 512
	maxBusinessAddr   = 256
	maxBusinessEmail  = 128
	maxBusinessSite   = 256
	maxBusinessSites  = 2
	maxProfileVertLen = 32
)

var verticalRe = regexp.MustCompile(`^[A-Z_]+$`)

// Profile is the public profile of the instance's own number.
type Profile struct {
	Phone    string           `json:"phone,omitempty"`
	Name     string           `json:"name"`
	About    string           `json:"about,omitempty"`
	Photo    string           `json:"photo,omitempty"` // URL of the profile photo (expires after a while)
	Business *BusinessProfile `json:"business,omitempty"`
}

// BusinessProfile is the business part of a profile. In Web mode it is read-only (change it in
// the WhatsApp Business app); in Cloud API mode it is changed through the API.
type BusinessProfile struct {
	Description string   `json:"description,omitempty"`
	Address     string   `json:"address,omitempty"`
	Email       string   `json:"email,omitempty"`
	Websites    []string `json:"websites,omitempty"`
	Vertical    string   `json:"vertical,omitempty"`   // Cloud API: the business category, e.g. RETAIL
	Categories  []string `json:"categories,omitempty"` // Web mode: the categories set in the app
}

// ProfileUpdate changes some profile fields; nil fields keep their value.
type ProfileUpdate struct {
	Name        *string
	About       *string
	Description *string
	Address     *string
	Email       *string
	Websites    *[]string
	Vertical    *string
}

func (u ProfileUpdate) business() bool {
	return u.Description != nil || u.Address != nil || u.Email != nil || u.Websites != nil || u.Vertical != nil
}

func trimLimit(field string, p *string, max int) error {
	if p == nil {
		return nil
	}
	*p = strings.TrimSpace(*p)
	if utf8.RuneCountInString(*p) > max {
		return fmt.Errorf("%w: %s takes up to %d characters", ErrInvalidProfile, field, max)
	}
	return nil
}

// checkProfile validates and trims an update.
func checkProfile(u *ProfileUpdate) error {
	if u.Name == nil && u.About == nil && !u.business() {
		return fmt.Errorf("%w: nothing to change", ErrInvalidProfile)
	}
	if err := trimLimit("name", u.Name, maxProfileName); err != nil {
		return err
	}
	if u.Name != nil && *u.Name == "" {
		return fmt.Errorf("%w: name cannot be empty", ErrInvalidProfile)
	}
	for _, f := range []struct {
		name string
		p    *string
		max  int
	}{{"description", u.Description, maxBusinessDesc},
		{"address", u.Address, maxBusinessAddr}, {"email", u.Email, maxBusinessEmail}, {"vertical", u.Vertical, maxProfileVertLen}} {
		if err := trimLimit(f.name, f.p, f.max); err != nil {
			return err
		}
	}
	// The about text goes as written: WhatsApp keeps spaces (a single space is how some people
	// leave it blank, since it refuses an empty one).
	if u.About != nil && utf8.RuneCountInString(*u.About) > maxProfileAbout {
		return fmt.Errorf("%w: about takes up to %d characters", ErrInvalidProfile, maxProfileAbout)
	}
	if u.Email != nil && *u.Email != "" {
		if a, err := mail.ParseAddress(*u.Email); err != nil || a.Address != *u.Email {
			return fmt.Errorf("%w: email is not a valid address", ErrInvalidProfile)
		}
	}
	if u.Vertical != nil {
		*u.Vertical = strings.ToUpper(*u.Vertical)
		if *u.Vertical != "" && !verticalRe.MatchString(*u.Vertical) {
			return fmt.Errorf("%w: vertical is one of Meta's categories, such as RETAIL or PROF_SERVICES", ErrInvalidProfile)
		}
	}
	if u.Websites != nil {
		sites := []string{}
		for _, w := range *u.Websites {
			if w = strings.TrimSpace(w); w == "" {
				continue
			}
			pu, err := url.Parse(w)
			if err != nil || (pu.Scheme != "http" && pu.Scheme != "https") || pu.Host == "" || len(w) > maxBusinessSite {
				return fmt.Errorf("%w: each website must be an http or https address of up to %d characters", ErrInvalidProfile, maxBusinessSite)
			}
			sites = append(sites, w)
		}
		if len(sites) > maxBusinessSites {
			return fmt.Errorf("%w: up to %d websites", ErrInvalidProfile, maxBusinessSites)
		}
		*u.Websites = sites
	}
	return nil
}

// GetProfile reads the profile of the instance's own number.
func (m *Manager) GetProfile(ctx context.Context, id string) (Profile, error) {
	if rt, ok := m.cloudRuntime(id); ok {
		return m.cloudProfile(ctx, rt)
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return Profile{}, err
	}
	own := cli.Store.ID.ToNonAD()
	p := Profile{Phone: own.User, Name: cli.Store.PushName}
	if info, err := cli.GetUserInfo(ctx, []types.JID{own}); err == nil {
		p.About = info[own].Status
	} else {
		m.log.Warn("profile: read about", "instance", rt.rec.ID, "error", err)
	}
	if ph, err := m.Photo(ctx, id, own.String(), false); err == nil {
		p.Photo = ph.URL
	}
	if cli.Store.BusinessName != "" {
		if bp, err := cli.GetBusinessProfile(ctx, own); err == nil && bp != nil {
			b := &BusinessProfile{Address: bp.Address, Email: bp.Email}
			for _, c := range bp.Categories {
				b.Categories = append(b.Categories, c.Name)
			}
			p.Business = b
		}
	}
	return p, nil
}

func (m *Manager) cloudProfile(ctx context.Context, rt *runtime) (Profile, error) {
	acct, err := rt.account()
	if err != nil {
		return Profile{}, err
	}
	bp, err := m.cloudAPI.BusinessProfile(ctx, acct)
	if err != nil {
		m.noteCloudError(rt, err)
		return Profile{}, err
	}
	p := Profile{About: bp.About, Photo: bp.ProfilePictureURL, Business: &BusinessProfile{
		Description: bp.Description, Address: bp.Address, Email: bp.Email, Websites: bp.Websites, Vertical: bp.Vertical}}
	if info, err := m.cloudAPI.PhoneNumber(ctx, acct); err == nil {
		p.Name = info.VerifiedName
		p.Phone = onlyDigits(info.DisplayPhoneNumber)
	}
	return p, nil
}

// UpdateProfile changes the profile of the instance's own number. Web mode changes the name and
// the about text; Cloud API mode the about text and the business fields (the display name is
// changed in WhatsApp Manager, where Meta reviews it).
func (m *Manager) UpdateProfile(ctx context.Context, id string, u ProfileUpdate) error {
	if err := checkProfile(&u); err != nil {
		return err
	}
	if rt, ok := m.cloudRuntime(id); ok {
		return m.cloudUpdateProfile(ctx, rt, u)
	}
	if u.business() {
		return fmt.Errorf("%w: in Web mode the business profile is changed in the WhatsApp Business app", ErrNotCloud)
	}
	if u.About != nil && *u.About == "" {
		return fmt.Errorf("%w: WhatsApp refuses an empty about text (a single space leaves it blank)", ErrInvalidProfile)
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return err
	}
	return m.throttled(ctx, rt, 1, func() error {
		if u.Name != nil {
			if err := cli.SendAppState(ctx, appstate.BuildSettingPushName(*u.Name)); err != nil {
				return fmt.Errorf("%w: WhatsApp refused the name: %v", ErrSendFailed, err)
			}
			cli.Store.PushName = *u.Name
		}
		if u.About != nil {
			// The "status" query the phone apps use. whatsmeow's SetStatusMessage (a GraphQL
			// mutation) was refused by WhatsApp with 400 when tried on 23/12/2026.
			_, err := cli.DangerousInternals().SendIQ(ctx, whatsmeow.DangerousInfoQuery{
				Namespace: "status", Type: "set", To: types.ServerJID,
				Content: []waBinary.Node{{Tag: "status", Content: []byte(*u.About)}},
			})
			if err != nil {
				return fmt.Errorf("%w: WhatsApp refused the about text: %v", ErrSendFailed, err)
			}
		}
		return nil
	})
}

func (m *Manager) cloudUpdateProfile(ctx context.Context, rt *runtime, u ProfileUpdate) error {
	if u.Name != nil {
		return fmt.Errorf("%w: the display name of an official number is changed in WhatsApp Manager, where Meta reviews it", ErrCloudUnsupported)
	}
	acct, err := rt.account()
	if err != nil {
		return err
	}
	fields := map[string]any{}
	for k, v := range map[string]*string{"about": u.About, "description": u.Description, "address": u.Address, "email": u.Email, "vertical": u.Vertical} {
		if v != nil {
			fields[k] = *v
		}
	}
	if u.Websites != nil {
		fields["websites"] = *u.Websites
	}
	if err := m.cloudAPI.SetBusinessProfile(ctx, acct, fields); err != nil {
		m.noteCloudError(rt, err)
		return err
	}
	return nil
}

// SetProfilePhoto changes (data nil removes) the photo of the instance's own number (Web mode).
func (m *Manager) SetProfilePhoto(ctx context.Context, id string, data []byte) error {
	if _, ok := m.cloudRuntime(id); ok {
		return fmt.Errorf("%w: the photo of an official number is changed in WhatsApp Manager", ErrCloudUnsupported)
	}
	var photo []byte
	if data != nil {
		var err error
		if photo, err = squarePhoto(data); err != nil {
			return err
		}
	}
	rt, cli, err := m.connected(id)
	if err != nil {
		return err
	}
	err = m.throttled(ctx, rt, 1, func() error {
		_, err := cli.SetGroupPhoto(ctx, types.EmptyJID, photo) // no target: the own profile
		return err
	})
	if err == nil {
		own := cli.Store.ID.ToNonAD()
		rt.photos.drop(fmt.Sprintf("%s|%t", own, true))
		rt.photos.drop(fmt.Sprintf("%s|%t", own, false))
	}
	return err
}
