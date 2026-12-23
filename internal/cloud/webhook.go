package cloud

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// VerifySignature checks the X-Hub-Signature-256 header Meta sends with every webhook: an
// HMAC-SHA256 of the raw body with the app secret.
func VerifySignature(body []byte, header, appSecret string) bool {
	if appSecret == "" {
		return false
	}
	got, ok := strings.CutPrefix(strings.TrimSpace(header), "sha256=")
	if !ok {
		return false
	}
	sig, err := hex.DecodeString(got)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write(body)
	return hmac.Equal(sig, mac.Sum(nil))
}

// Payload is the body of a webhook from Meta.
type Payload struct {
	Object string `json:"object"` // "whatsapp_business_account"
	Entry  []struct {
		ID      string `json:"id"` // WhatsApp Business Account id
		Changes []struct {
			Field string `json:"field"` // "messages" for messages and statuses
			Value Value  `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

// Value is one change of the "messages" field.
type Value struct {
	Metadata struct {
		DisplayPhoneNumber string `json:"display_phone_number"`
		PhoneNumberID      string `json:"phone_number_id"`
	} `json:"metadata"`
	Contacts []struct {
		WaID    string `json:"wa_id"`
		Profile struct {
			Name string `json:"name"`
		} `json:"profile"`
	} `json:"contacts"`
	Messages []Message `json:"messages"`
	Statuses []Status  `json:"statuses"`

	// Field "message_template_status_update": a template was approved, rejected, paused…
	Event                   string      `json:"event"`
	MessageTemplateID       json.Number `json:"message_template_id"`
	MessageTemplateName     string      `json:"message_template_name"`
	MessageTemplateLanguage string      `json:"message_template_language"`
	Reason                  string      `json:"reason"`
}

// Media is an attachment as the webhook describes it.
type Media struct {
	ID       string `json:"id"`
	MimeType string `json:"mime_type"`
	SHA256   string `json:"sha256"`
	Caption  string `json:"caption"`
	Filename string `json:"filename"`
	Voice    bool   `json:"voice"`    // audio recorded in WhatsApp (a voice note)
	Animated bool   `json:"animated"` // stickers
}

// Message is a received message.
type Message struct {
	From      string `json:"from"`
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"` // Unix seconds, as a string
	Type      string `json:"type"`
	Context   *struct {
		From string `json:"from"`
		ID   string `json:"id"`
	} `json:"context"`
	Text *struct {
		Body string `json:"body"`
	} `json:"text"`
	Image    *Media `json:"image"`
	Video    *Media `json:"video"`
	Audio    *Media `json:"audio"`
	Document *Media `json:"document"`
	Sticker  *Media `json:"sticker"`
	Reaction *struct {
		MessageID string `json:"message_id"`
		Emoji     string `json:"emoji"`
	} `json:"reaction"`
	Location *struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
		Name      string  `json:"name"`
		Address   string  `json:"address"`
		URL       string  `json:"url"`
	} `json:"location"`
	Contacts []Contact `json:"contacts"`
	Button   *struct {
		Text    string `json:"text"`
		Payload string `json:"payload"`
	} `json:"button"`
	Interactive *struct {
		Type        string `json:"type"`
		ButtonReply *struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"button_reply"`
		ListReply *struct {
			ID          string `json:"id"`
			Title       string `json:"title"`
			Description string `json:"description"`
		} `json:"list_reply"`
		NfmReply *struct {
			Name         string `json:"name"`
			Body         string `json:"body"`
			ResponseJSON string `json:"response_json"`
		} `json:"nfm_reply"`
	} `json:"interactive"`
	Referral json.RawMessage `json:"referral"` // the ad or post the person came from
	Errors   []ErrorInfo     `json:"errors"`
}

// Contact is a contact card in a received message.
type Contact struct {
	Name struct {
		FormattedName string `json:"formatted_name"`
		FirstName     string `json:"first_name"`
		LastName      string `json:"last_name"`
	} `json:"name"`
	Phones []struct {
		Phone string `json:"phone"`
		WaID  string `json:"wa_id"`
		Type  string `json:"type"`
	} `json:"phones"`
	Emails []struct {
		Email string `json:"email"`
	} `json:"emails"`
	Org struct {
		Company string `json:"company"`
	} `json:"org"`
}

// ErrorInfo is an error Meta reports in a webhook (a failed status or an unsupported message).
type ErrorInfo struct {
	Code      int    `json:"code"`
	Title     string `json:"title"`
	Message   string `json:"message"`
	ErrorData struct {
		Details string `json:"details"`
	} `json:"error_data"`
}

// Status is a delivery update of a message this number sent.
type Status struct {
	ID          string      `json:"id"`
	Status      string      `json:"status"` // sent, delivered, read or failed
	Timestamp   string      `json:"timestamp"`
	RecipientID string      `json:"recipient_id"`
	Errors      []ErrorInfo `json:"errors"`
}

// Time parses a webhook timestamp (Unix seconds); zero when it cannot.
func Time(ts string) time.Time {
	n, err := strconv.ParseInt(strings.TrimSpace(ts), 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	return time.Unix(n, 0).UTC()
}

// Media returns the attachment of a message and its kind, or nil.
func (m Message) Media() (string, *Media) {
	switch {
	case m.Image != nil:
		return "image", m.Image
	case m.Video != nil:
		return "video", m.Video
	case m.Audio != nil:
		return "audio", m.Audio
	case m.Document != nil:
		return "document", m.Document
	case m.Sticker != nil:
		return "sticker", m.Sticker
	}
	return "", nil
}

// VCard writes a contact card in the vCard 3.0 format the Web mode delivers, so integrations
// read contact cards the same way in both modes.
func (c Contact) VCard() string {
	name := c.Name.FormattedName
	if name == "" {
		name = strings.TrimSpace(c.Name.FirstName + " " + c.Name.LastName)
	}
	var b strings.Builder
	b.WriteString("BEGIN:VCARD\nVERSION:3.0\n")
	b.WriteString("N:" + vcardEscape(c.Name.LastName) + ";" + vcardEscape(c.Name.FirstName) + ";;;\n")
	b.WriteString("FN:" + vcardEscape(name) + "\n")
	if c.Org.Company != "" {
		b.WriteString("ORG:" + vcardEscape(c.Org.Company) + "\n")
	}
	for _, p := range c.Phones {
		if p.WaID != "" {
			b.WriteString("TEL;type=CELL;waid=" + p.WaID + ":" + vcardEscape(p.Phone) + "\n")
		} else if p.Phone != "" {
			b.WriteString("TEL;type=CELL:" + vcardEscape(p.Phone) + "\n")
		}
	}
	for _, e := range c.Emails {
		if e.Email != "" {
			b.WriteString("EMAIL:" + vcardEscape(e.Email) + "\n")
		}
	}
	b.WriteString("END:VCARD")
	return b.String()
}

// DisplayName is the name shown for a contact card.
func (c Contact) DisplayName() string {
	if c.Name.FormattedName != "" {
		return c.Name.FormattedName
	}
	return strings.TrimSpace(c.Name.FirstName + " " + c.Name.LastName)
}

func vcardEscape(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "\n", "\\n", "\r", "", ";", "\\;", ",", "\\,")
	return r.Replace(s)
}

// Describe returns the message's error, if Meta reported one.
func (e ErrorInfo) Describe() string {
	msg := e.Title
	if e.Message != "" && e.Message != e.Title {
		msg = strings.TrimSpace(msg + ": " + e.Message)
	}
	if d := e.ErrorData.Details; d != "" && !strings.Contains(msg, d) {
		msg = strings.TrimSpace(msg + " — " + d)
	}
	return msg
}
