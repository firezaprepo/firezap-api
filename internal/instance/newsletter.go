package instance

import (
	"context"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
)

// Newsletter is a WhatsApp channel this number follows or owns.
type Newsletter struct {
	JID         string `json:"jid"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Role is this number's role: owner, admin, subscriber or guest. Only owners and admins
	// can post.
	Role string `json:"role,omitempty"`
	// Subscribers is only told to owners and admins: absent for followers.
	Subscribers *int      `json:"subscribers,omitempty"`
	Verified    bool      `json:"verified"`
	Invite      string    `json:"invite,omitempty"` // https://whatsapp.com/channel/<code>
	Picture     string    `json:"picture,omitempty"`
	CreatedAt   time.Time `json:"createdAt,omitempty"`
}

func toNewsletter(n *types.NewsletterMetadata) Newsletter {
	t := n.ThreadMeta
	out := Newsletter{
		JID: n.ID.String(), Name: t.Name.Text, Description: t.Description.Text,
		Verified:  t.VerificationState == types.NewsletterVerificationStateVerified,
		CreatedAt: t.CreationTime.Time.UTC(),
	}
	if t.InviteCode != "" {
		out.Invite = "https://whatsapp.com/channel/" + t.InviteCode
	}
	if n.ViewerMeta != nil {
		out.Role = string(n.ViewerMeta.Role)
	}
	if out.Role == string(types.NewsletterRoleOwner) || out.Role == string(types.NewsletterRoleAdmin) {
		count := t.SubscriberCount
		out.Subscribers = &count
	}
	if t.Picture != nil && t.Picture.URL != "" {
		out.Picture = t.Picture.URL
	} else if t.Preview.URL != "" {
		out.Picture = t.Preview.URL
	}
	return out
}

// Newsletters lists the channels this number follows or owns.
func (m *Manager) Newsletters(ctx context.Context, id string) ([]Newsletter, error) {
	_, cli, err := m.connected(id)
	if err != nil {
		return nil, err
	}
	list, err := cli.GetSubscribedNewsletters(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Newsletter, 0, len(list))
	for _, n := range list {
		out = append(out, toNewsletter(n))
	}
	return out, nil
}

// newsletterMedia builds the message for an attachment posted to a channel. Channel media is
// not encrypted, so it has no media key; WhatsApp finds the upload by its handle instead.
func newsletterMedia(out OutgoingMedia, up whatsmeow.UploadResponse) *waE2E.Message {
	msg := buildMediaMessage(out, up)
	switch {
	case msg.ImageMessage != nil:
		msg.ImageMessage.MediaKey, msg.ImageMessage.FileEncSHA256 = nil, nil
	case msg.VideoMessage != nil:
		msg.VideoMessage.MediaKey, msg.VideoMessage.FileEncSHA256 = nil, nil
	case msg.AudioMessage != nil:
		msg.AudioMessage.MediaKey, msg.AudioMessage.FileEncSHA256 = nil, nil
	case msg.DocumentMessage != nil:
		msg.DocumentMessage.MediaKey, msg.DocumentMessage.FileEncSHA256 = nil, nil
	}
	return msg
}
