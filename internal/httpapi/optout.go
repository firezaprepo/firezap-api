package httpapi

import (
	"net/http"
	"strconv"

	"github.com/firezaprepo/firezap-api/internal/instance"
)

// ── Opt-out list and send log ───────────────────────────────────────────────

func (s *Server) listOptOuts(w http.ResponseWriter, r *http.Request) {
	list, err := s.manager.OptOuts(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"optOuts": list, "total": len(list)})
}

func (s *Server) addOptOut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Chat string `json:"chat"`
	}
	if !decode(w, r, &body) {
		return
	}
	o, err := s.manager.AddOptOut(r.Context(), r.PathValue("id"), body.Chat)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) removeOptOut(w http.ResponseWriter, r *http.Request) {
	if err := s.manager.RemoveOptOut(r.Context(), r.PathValue("id"), r.PathValue("chat")); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listSends(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 0
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a number from 1 to 200")
			return
		}
		limit = n
	}
	list, err := s.manager.Sends(r.Context(), r.PathValue("id"), instance.SendQuery{
		Status: q.Get("status"), Chat: q.Get("chat"), Before: q.Get("before"), Limit: limit,
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}
