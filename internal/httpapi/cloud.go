package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/firezaprepo/firezap-api/internal/cloud"
	"github.com/firezaprepo/firezap-api/internal/instance"
)

// maxCloudWebhook bounds a webhook body from Meta (a batch of messages and statuses).
const maxCloudWebhook = 4 << 20

// cloudView is the Cloud API configuration with the full callback URL to paste in the Meta app.
type cloudView struct {
	instance.CloudView
	WebhookURL string `json:"webhookUrl"`
}

func (s *Server) withCallback(r *http.Request, v instance.CloudView) cloudView {
	base := s.publicURL
	if base == "" {
		scheme := "https"
		if r.TLS == nil && r.Header.Get("X-Forwarded-Proto") == "http" {
			scheme = "http"
		}
		base = scheme + "://" + r.Host
	}
	return cloudView{CloudView: v, WebhookURL: base + v.WebhookPath}
}

func (s *Server) getCloud(w http.ResponseWriter, r *http.Request) {
	v, err := s.manager.CloudConfig(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.withCallback(r, v))
}

func (s *Server) putCloud(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PhoneNumberID string `json:"phoneNumberId"`
		WabaID        string `json:"wabaId"`
		AccessToken   string `json:"accessToken"`
		AppSecret     string `json:"appSecret"`
		GraphVersion  string `json:"graphVersion"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	v, err := s.manager.ConfigureCloud(ctx, r.PathValue("id"), instance.CloudSetup{
		PhoneNumberID: body.PhoneNumberID, WabaID: body.WabaID, AccessToken: body.AccessToken,
		AppSecret: body.AppSecret, GraphVersion: body.GraphVersion,
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.withCallback(r, v))
}

func (s *Server) deleteCloud(w http.ResponseWriter, r *http.Request) {
	if err := s.manager.RemoveCloud(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) sendTemplate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To         string          `json:"to"`
		Name       string          `json:"name"`
		Language   string          `json:"language"`
		Components json.RawMessage `json:"components"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	sent, err := s.manager.SendTemplate(ctx, r.PathValue("id"), body.To, instance.Template{
		Name: body.Name, Language: body.Language, Components: body.Components,
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sent)
}

// cloudVerify answers the check Meta makes when the callback URL is saved in the app.
func (s *Server) cloudVerify(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	challenge := q.Get("hub.challenge")
	if !s.manager.CloudVerify(r.PathValue("id"), q.Get("hub.mode"), q.Get("hub.verify_token")) ||
		challenge == "" || len(challenge) > 256 {
		writeError(w, http.StatusForbidden, "verification failed")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, challenge)
}

// cloudWebhook receives messages and statuses from Meta.
func (s *Server) cloudWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCloudWebhook))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
		return
	}
	// The same answer for an unknown instance and a wrong signature.
	if err := s.manager.CloudWebhook(r.PathValue("id"), body, r.Header.Get("X-Hub-Signature-256")); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid signature")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// cloudFail answers an error of the Graph API and reports whether it was one. Meta's code goes
// along, so an integration can tell, for example, an expired token from a closed window.
func (s *Server) cloudFail(w http.ResponseWriter, err error) bool {
	var ce *cloud.Error
	if !errors.As(err, &ce) {
		return false
	}
	status := http.StatusBadGateway
	msg := "WhatsApp Cloud API: " + ce.Message
	switch c := ce.Code; {
	case ce.TokenInvalid() || c == 0 || c == 3 || c == 10 || (c >= 200 && c <= 299):
		msg = "Meta refused the access token or its permissions: " + ce.Message
	case c == 4 || c == 80007 || c == 130429 || c == 131048 || c == 131056:
		w.Header().Set("Retry-After", strconv.Itoa(whatsappRetryAfter))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": msg, "metaCode": c, "retryAfter": whatsappRetryAfter})
		return true
	case c == 131047:
		status, msg = http.StatusUnprocessableEntity, "outside the 24-hour customer service window: only a template can be delivered — "+ce.Message
	case c == 131026 || c == 131021 || c == 131030 || c == 131042 || c == 131051 || c == 131052 || c == 131053:
		status = http.StatusUnprocessableEntity
	case c == 133010:
		status = http.StatusConflict
	case c == 100 || c == 131008 || c == 131009 || (c >= 132000 && c < 133000) || c == 135000:
		status = http.StatusBadRequest
	case ce.Status == http.StatusBadRequest && c != 131000 && c != 1 && c != 2:
		status = http.StatusBadRequest
	}
	if status == http.StatusBadGateway {
		s.log.Warn("cloud api request failed", "code", ce.Code, "status", ce.Status)
	}
	if strings.TrimSpace(ce.Message) == "" {
		msg = ce.Error()
	}
	writeJSON(w, status, map[string]any{"error": msg, "metaCode": ce.Code})
	return true
}
