package httpapi

import (
	"context"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/firezaprepo/firezap-api/internal/instance"
)

// ── Location and poll ───────────────────────────────────────────────────────

func (s *Server) sendLocation(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To        string     `json:"to"`
		Latitude  *float64   `json:"latitude"`
		Longitude *float64   `json:"longitude"`
		Name      string     `json:"name"`
		Address   string     `json:"address"`
		URL       string     `json:"url"`
		ReplyTo   *replyBody `json:"replyTo"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Latitude == nil || body.Longitude == nil {
		writeError(w, http.StatusBadRequest, "latitude and longitude are required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	sent, err := s.manager.SendLocation(ctx, r.PathValue("id"), body.To, instance.Location{
		Latitude: *body.Latitude, Longitude: *body.Longitude, Name: body.Name, Address: body.Address,
		URL: body.URL, Quote: body.ReplyTo.quote(),
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sent)
}

func (s *Server) sendPoll(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To       string   `json:"to"`
		Name     string   `json:"name"`
		Options  []string `json:"options"`
		Multiple bool     `json:"multiple"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	sent, err := s.manager.SendPoll(ctx, r.PathValue("id"), body.To, instance.Poll{Name: body.Name, Options: body.Options, Multiple: body.Multiple})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sent)
}

// ── Status (stories) ────────────────────────────────────────────────────────

func (s *Server) postStatus(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Type            string `json:"type"`
		Text            string `json:"text"`
		BackgroundColor string `json:"backgroundColor"`
		Font            int    `json:"font"`
		URL             string `json:"url"`
		Base64          string `json:"base64"`
		Mimetype        string `json:"mimetype"`
		Caption         string `json:"caption"`
	}
	if !decodeLimit(w, r, &body, s.mediaMax*4/3+64<<10) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	post := instance.StatusPost{Text: body.Text, Background: body.BackgroundColor, Font: body.Font}
	switch kind := strings.ToLower(strings.TrimSpace(body.Type)); kind {
	case "", "text":
		if body.URL != "" || body.Base64 != "" {
			writeError(w, http.StatusBadRequest, "a text status has no file: set type to image or video")
			return
		}
	case "image", "video":
		data, ok := s.fileFromBody(ctx, w, body.URL, body.Base64)
		if !ok {
			return
		}
		mt := strings.TrimSpace(body.Mimetype)
		if base, _, err := mime.ParseMediaType(mt); err != nil || base == "application/octet-stream" {
			mt = http.DetectContentType(data)
		}
		post.Media = &instance.OutgoingMedia{Kind: kind, Data: data, Mimetype: mt, Caption: body.Caption}
	default:
		writeError(w, http.StatusBadRequest, "type must be text, image or video")
		return
	}
	sent, err := s.manager.PostStatus(ctx, r.PathValue("id"), post)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sent)
}

func (s *Server) deleteStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if err := s.manager.DeleteStatus(ctx, r.PathValue("id"), r.PathValue("messageId")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── Own profile ─────────────────────────────────────────────────────────────

func (s *Server) getProfile(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := shortCtx(r)
	defer cancel()
	p, err := s.manager.GetProfile(ctx, r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) putProfile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        *string   `json:"name"`
		About       *string   `json:"about"`
		Description *string   `json:"description"`
		Address     *string   `json:"address"`
		Email       *string   `json:"email"`
		Websites    *[]string `json:"websites"`
		Vertical    *string   `json:"vertical"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	id := r.PathValue("id")
	err := s.manager.UpdateProfile(ctx, id, instance.ProfileUpdate{Name: body.Name, About: body.About, Description: body.Description,
		Address: body.Address, Email: body.Email, Websites: body.Websites, Vertical: body.Vertical})
	if err != nil {
		s.fail(w, err)
		return
	}
	p, err := s.manager.GetProfile(ctx, id)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]bool{"updated": true})
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) profilePhoto(remove bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		var data []byte
		if !remove {
			var body struct {
				URL    string `json:"url"`
				Base64 string `json:"base64"`
			}
			if !decodeLimit(w, r, &body, s.mediaMax*4/3+64<<10) {
				return
			}
			var ok bool
			if data, ok = s.fileFromBody(ctx, w, body.URL, body.Base64); !ok {
				return
			}
		}
		if err := s.manager.SetProfilePhoto(ctx, r.PathValue("id"), data); err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"updated": true})
	}
}
