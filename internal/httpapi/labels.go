package httpapi

import (
	"context"
	"net/http"
	"time"
)

// WhatsApp Business labels (see instance/labels.go).

func (s *Server) listLabels(w http.ResponseWriter, r *http.Request) {
	list, err := s.manager.Labels(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	// A key limited to some chats sees how many of ITS chats carry each label: the total would
	// tell it about chats it cannot reach.
	if c := callerOf(r); !c.full && len(c.chats) > 0 {
		for i, l := range list.Labels {
			chats, err := s.manager.LabelChats(r.Context(), r.PathValue("id"), l.ID)
			if err != nil {
				s.fail(w, err)
				return
			}
			n := 0
			for _, ch := range chats {
				if c.allowsAny(ch.Chat, ch.ChatPn) {
					n++
				}
			}
			list.Labels[i].Chats = n
		}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) createLabel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  string `json:"name"`
		Color int    `json:"color"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := shortCtx(r)
	defer cancel()
	l, err := s.manager.CreateLabel(ctx, r.PathValue("id"), body.Name, body.Color)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, l)
}

func (s *Server) editLabel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  *string `json:"name"`
		Color *int    `json:"color"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Name == nil && body.Color == nil {
		writeError(w, http.StatusBadRequest, "send name, color or both")
		return
	}
	ctx, cancel := shortCtx(r)
	defer cancel()
	l, err := s.manager.EditLabel(ctx, r.PathValue("id"), r.PathValue("labelId"), body.Name, body.Color)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (s *Server) deleteLabel(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := shortCtx(r)
	defer cancel()
	if err := s.manager.DeleteLabel(ctx, r.PathValue("id"), r.PathValue("labelId")); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) syncLabels(w http.ResponseWriter, r *http.Request) {
	// Reading the whole account state again can take a while on a busy number.
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	list, err := s.manager.SyncLabels(ctx, r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) labelChats(w http.ResponseWriter, r *http.Request) {
	chats, err := s.manager.LabelChats(r.Context(), r.PathValue("id"), r.PathValue("labelId"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if c := callerOf(r); !c.full && len(c.chats) > 0 {
		kept := chats[:0]
		for _, ch := range chats {
			if c.allowsAny(ch.Chat, ch.ChatPn) {
				kept = append(kept, ch)
			}
		}
		chats = kept
	}
	writeJSON(w, http.StatusOK, map[string]any{"chats": chats})
}

func (s *Server) labelChat(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Chat    string `json:"chat"`
		Labeled *bool  `json:"labeled"`
	}
	if !decode(w, r, &body) {
		return
	}
	labeled := body.Labeled == nil || *body.Labeled
	ctx, cancel := shortCtx(r)
	defer cancel()
	res, err := s.manager.LabelChat(ctx, r.PathValue("id"), r.PathValue("labelId"), body.Chat, labeled)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := map[string]any{"labelId": r.PathValue("labelId"), "chat": res.Chat, "labeled": labeled}
	if res.ChatPn != "" {
		out["chatPn"] = res.ChatPn
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) labelMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Chat      string `json:"chat"`
		MessageID string `json:"messageId"`
		Labeled   *bool  `json:"labeled"`
	}
	if !decode(w, r, &body) {
		return
	}
	labeled := body.Labeled == nil || *body.Labeled
	ctx, cancel := shortCtx(r)
	defer cancel()
	res, err := s.manager.LabelMessage(ctx, r.PathValue("id"), r.PathValue("labelId"), body.Chat, body.MessageID, labeled)
	if err != nil {
		s.fail(w, err)
		return
	}
	out := map[string]any{"labelId": r.PathValue("labelId"), "chat": res.Chat, "messageId": body.MessageID, "labeled": labeled}
	if res.ChatPn != "" {
		out["chatPn"] = res.ChatPn
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) chatLabels(w http.ResponseWriter, r *http.Request) {
	ls, err := s.manager.ChatLabels(r.Context(), r.PathValue("id"), r.PathValue("jid"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"labels": ls})
}
