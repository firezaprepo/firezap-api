// Package cloud talks to Meta's WhatsApp Cloud API (the official WhatsApp Business Platform):
// it sends messages and media through the Graph API and reads the webhooks Meta sends.
//
// It knows nothing about instances: the caller passes the Account of the number on every call.
package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
)

// DefaultVersion is the Graph API version used when none is configured.
const DefaultVersion = "v23.0"

// DefaultBaseURL is where the Graph API lives.
const DefaultBaseURL = "https://graph.facebook.com"

// maxResponse bounds what is read from a Graph API answer (media downloads excepted).
const maxResponse = 1 << 20

var (
	versionRe = regexp.MustCompile(`^v[0-9]{1,2}\.[0-9]$`)
	idRe      = regexp.MustCompile(`^[0-9]{5,30}$`)
)

// ValidVersion reports whether v looks like a Graph API version ("v23.0").
func ValidVersion(v string) bool { return versionRe.MatchString(v) }

// ValidID reports whether s looks like a Graph API object id (phone number, account or media id).
func ValidID(s string) bool { return idRe.MatchString(s) }

// Account is one phone number on the Cloud API.
type Account struct {
	PhoneNumberID string
	Token         string // a permanent (system user) or temporary access token
	Version       string // Graph API version; empty = the client's default
}

// Client calls the Graph API.
type Client struct {
	HTTP    *http.Client
	BaseURL string // DefaultBaseURL unless testing
	Version string // DefaultVersion unless configured
}

// Error is an error answered by the Graph API.
type Error struct {
	Status  int    // HTTP status of the answer
	Code    int    // Meta's error code (e.g. 131047: outside the 24-hour window)
	Subcode int    // error_subcode, when present
	Message string // Meta's message, with the details when it gave them
}

func (e *Error) Error() string {
	return fmt.Sprintf("WhatsApp Cloud API error %d: %s", e.Code, e.Message)
}

// TokenInvalid reports whether the access token was refused (expired, revoked or wrong).
func (e *Error) TokenInvalid() bool { return e.Code == 190 || e.Status == http.StatusUnauthorized }

func (c *Client) version(a Account) string {
	if a.Version != "" {
		return a.Version
	}
	if c.Version != "" {
		return c.Version
	}
	return DefaultVersion
}

func (c *Client) url(a Account, path string) string {
	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	return strings.TrimRight(base, "/") + "/" + c.version(a) + "/" + strings.TrimLeft(path, "/")
}

// do sends a request with the account's token and decodes a JSON answer into out (may be nil).
func (c *Client) do(ctx context.Context, a Account, method, path string, body io.Reader, contentType string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.url(a, path), body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		// The URL carries no secret (the token goes in a header), but keep the error short.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("could not reach the WhatsApp Cloud API: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return fmt.Errorf("reading the WhatsApp Cloud API answer: %w", err)
	}
	if resp.StatusCode >= 300 {
		return parseError(resp.StatusCode, raw)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("unexpected answer from the WhatsApp Cloud API: %w", err)
	}
	return nil
}

// parseError turns a Graph API error answer into an *Error.
func parseError(status int, raw []byte) error {
	var body struct {
		Error struct {
			Message   string `json:"message"`
			Code      int    `json:"code"`
			Subcode   int    `json:"error_subcode"`
			ErrorData struct {
				Details string `json:"details"`
			} `json:"error_data"`
		} `json:"error"`
	}
	e := &Error{Status: status}
	if json.Unmarshal(raw, &body) == nil && body.Error.Message != "" {
		e.Code, e.Subcode, e.Message = body.Error.Code, body.Error.Subcode, body.Error.Message
		if d := strings.TrimSpace(body.Error.ErrorData.Details); d != "" && d != e.Message {
			e.Message += " — " + d
		}
	} else {
		e.Message = http.StatusText(status)
	}
	return e
}

// PhoneInfo describes a phone number of the Cloud API.
type PhoneInfo struct {
	DisplayPhoneNumber string `json:"display_phone_number"` // "+55 11 90000-0001"
	VerifiedName       string `json:"verified_name"`
	QualityRating      string `json:"quality_rating"` // GREEN, YELLOW, RED or UNKNOWN
}

// PhoneNumber reads the number's details. It is also how an access token is checked.
func (c *Client) PhoneNumber(ctx context.Context, a Account) (PhoneInfo, error) {
	var info PhoneInfo
	err := c.do(ctx, a, http.MethodGet, a.PhoneNumberID+"?fields=display_phone_number,verified_name,quality_rating", nil, "", &info)
	return info, err
}

// SendResult is the answer to a message sent.
type SendResult struct {
	MessageID string // wamid
	WaID      string // the WhatsApp account the message went to (digits)
}

// Send posts a message (the "messages" endpoint). The payload is the message object without
// messaging_product, which is added here.
func (c *Client) Send(ctx context.Context, a Account, payload map[string]any) (SendResult, error) {
	payload["messaging_product"] = "whatsapp"
	raw, err := json.Marshal(payload)
	if err != nil {
		return SendResult{}, err
	}
	var out struct {
		Contacts []struct {
			WaID string `json:"wa_id"`
		} `json:"contacts"`
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
		Success bool `json:"success"` // answer to a read receipt
	}
	if err := c.do(ctx, a, http.MethodPost, a.PhoneNumberID+"/messages", bytes.NewReader(raw), "application/json", &out); err != nil {
		return SendResult{}, err
	}
	var res SendResult
	if len(out.Messages) > 0 {
		res.MessageID = out.Messages[0].ID
	}
	if len(out.Contacts) > 0 {
		res.WaID = out.Contacts[0].WaID
	}
	return res, nil
}

// Upload stores a file on Meta's servers and returns its media id, to send it by id.
func (c *Client) Upload(ctx context.Context, a Account, data []byte, mimetype, fileName string) (string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("messaging_product", "whatsapp")
	_ = w.WriteField("type", mimetype)
	if fileName == "" {
		fileName = "file"
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, sanitizeFileName(fileName)))
	h.Set("Content-Type", mimetype)
	part, err := w.CreatePart(h)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, a, http.MethodPost, a.PhoneNumberID+"/media", &buf, w.FormDataContentType(), &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("the WhatsApp Cloud API did not return a media id")
	}
	return out.ID, nil
}

// sanitizeFileName keeps a file name safe inside a multipart header.
func sanitizeFileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == '"' || r == '\\' || r == 0x7f {
			return '_'
		}
		return r
	}, s)
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// MediaInfo is where a received file can be downloaded from.
type MediaInfo struct {
	URL      string `json:"url"`
	MimeType string `json:"mime_type"`
	SHA256   string `json:"sha256"`
	FileSize int64  `json:"file_size"`
}

// Media looks a media id up. The URL it returns needs the same access token and expires in
// minutes.
func (c *Client) Media(ctx context.Context, a Account, mediaID string) (MediaInfo, error) {
	var info MediaInfo
	if !ValidID(mediaID) {
		return info, errors.New("invalid media id")
	}
	err := c.do(ctx, a, http.MethodGet, mediaID+"?phone_number_id="+url.QueryEscape(a.PhoneNumberID), nil, "", &info)
	return info, err
}

// ErrTooLarge is a download larger than the limit given.
var ErrTooLarge = errors.New("the file is larger than the limit")

// Download copies a file from a URL returned by Media into w, refusing more than max bytes.
func (c *Client) Download(ctx context.Context, a Account, rawURL string, w io.Writer, max int64) (int64, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" && !strings.HasPrefix(c.BaseURL, "http://") || u.Host == "" {
		return 0, errors.New("the WhatsApp Cloud API returned an invalid media URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, fmt.Errorf("could not download the media: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
		return 0, parseError(resp.StatusCode, raw)
	}
	if resp.ContentLength > max {
		return 0, ErrTooLarge
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, max+1))
	if err != nil {
		return n, err
	}
	if n > max {
		return n, ErrTooLarge
	}
	return n, nil
}
