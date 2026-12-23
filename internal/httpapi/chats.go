package httpapi

import (
	"net/http"

	"github.com/firezaprepo/firezap-api/internal/instance"
)

// Organizing chats, blocking and privacy (see instance/chats.go and instance/privacy.go).

func (s *Server) getChat(w http.ResponseWriter, r *http.Request) {
	st, err := s.manager.ChatState(r.Context(), r.PathValue("id"), r.PathValue("jid"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) updateChat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Archived  *bool `json:"archived"`
		Pinned    *bool `json:"pinned"`
		Muted     *bool `json:"muted"`
		MuteHours *int  `json:"muteHours"`
		Unread    *bool `json:"unread"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := shortCtx(r)
	defer cancel()
	st, err := s.manager.UpdateChat(ctx, r.PathValue("id"), r.PathValue("jid"), instance.ChatChange{
		Archived: body.Archived, Pinned: body.Pinned, Muted: body.Muted, MuteHours: body.MuteHours, Unread: body.Unread,
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) deleteChat(w http.ResponseWriter, r *http.Request) {
	media := r.URL.Query().Get("media")
	ctx, cancel := shortCtx(r)
	defer cancel()
	st, err := s.manager.DeleteChat(ctx, r.PathValue("id"), r.PathValue("jid"), media == "1" || media == "true")
	if err != nil {
		s.fail(w, err)
		return
	}
	out := map[string]any{"chat": st.Chat, "deleted": true}
	if st.ChatPn != "" {
		out["chatPn"] = st.ChatPn
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listBlocked(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := shortCtx(r)
	defer cancel()
	list, err := s.manager.Blocklist(ctx, r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if c := callerOf(r); !c.full && len(c.chats) > 0 {
		kept := list[:0]
		for _, b := range list {
			if c.allowsAny(b.Chat, b.ChatPn) {
				kept = append(kept, b)
			}
		}
		list = kept
	}
	writeJSON(w, http.StatusOK, map[string]any{"blocked": list})
}

func (s *Server) setBlocked(blocked bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := shortCtx(r)
		defer cancel()
		b, err := s.manager.SetBlocked(ctx, r.PathValue("id"), r.PathValue("jid"), blocked)
		if err != nil {
			s.fail(w, err)
			return
		}
		out := map[string]any{"chat": b.Chat, "blocked": blocked}
		if b.ChatPn != "" {
			out["chatPn"] = b.ChatPn
		}
		writeJSON(w, http.StatusOK, out)
	}
}

func (s *Server) getPrivacy(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := shortCtx(r)
	defer cancel()
	p, err := s.manager.GetPrivacy(ctx, r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) putPrivacy(w http.ResponseWriter, r *http.Request) {
	var body map[string]string
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := shortCtx(r)
	defer cancel()
	p, err := s.manager.SetPrivacy(ctx, r.PathValue("id"), instance.PrivacyChange(body))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}
