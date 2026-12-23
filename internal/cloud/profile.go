package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
)

// BusinessProfile is the public profile of a Cloud API number.
type BusinessProfile struct {
	About             string   `json:"about"`
	Address           string   `json:"address"`
	Description       string   `json:"description"`
	Email             string   `json:"email"`
	ProfilePictureURL string   `json:"profile_picture_url"`
	Websites          []string `json:"websites"`
	Vertical          string   `json:"vertical"`
}

// BusinessProfile reads the number's business profile.
func (c *Client) BusinessProfile(ctx context.Context, a Account) (BusinessProfile, error) {
	var out struct {
		Data []BusinessProfile `json:"data"`
	}
	err := c.do(ctx, a, http.MethodGet, a.PhoneNumberID+"/whatsapp_business_profile?fields=about,address,description,email,profile_picture_url,websites,vertical", nil, "", &out)
	if err != nil || len(out.Data) == 0 {
		return BusinessProfile{}, err
	}
	return out.Data[0], nil
}

// SetBusinessProfile changes some fields of the number's business profile (about, address,
// description, email, websites, vertical); fields left out keep their value.
func (c *Client) SetBusinessProfile(ctx context.Context, a Account, fields map[string]any) error {
	fields["messaging_product"] = "whatsapp"
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return c.do(ctx, a, http.MethodPost, a.PhoneNumberID+"/whatsapp_business_profile", bytes.NewReader(raw), "application/json", nil)
}
