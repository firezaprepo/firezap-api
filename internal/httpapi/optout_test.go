package httpapi

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/firezaprepo/firezap-api/internal/instance"
)

func TestOptOutErrors(t *testing.T) {
	s := &Server{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for err, status := range map[error]int{
		fmt.Errorf("%w: x", instance.ErrOptedOut):         http.StatusConflict,
		instance.ErrNotOptedOut:                           http.StatusNotFound,
		fmt.Errorf("%w: x", instance.ErrInvalidOptOut):    http.StatusBadRequest,
		fmt.Errorf("%w: x", instance.ErrInvalidSendQuery): http.StatusBadRequest,
		fmt.Errorf("%w: x", instance.ErrSendLogOff):       http.StatusConflict,
	} {
		w := httptest.NewRecorder()
		s.fail(w, err)
		if w.Code != status {
			t.Errorf("%v: status %d, want %d", err, w.Code, status)
		}
	}
}

func TestOptOutsAndSendsNeedTheInstanceKey(t *testing.T) {
	// A key limited to some chats must not see the others: the opt-out list and the send log
	// span every chat, so they are left to the instance key and the admin key.
	for _, r := range []string{"GET /instances/{id}/optouts", "POST /instances/{id}/optouts",
		"DELETE /instances/{id}/optouts/{chat}", "GET /instances/{id}/sends"} {
		if _, ok := routeAccess[r]; ok {
			t.Errorf("%s must not be open to limited keys", r)
		}
	}
}

func TestChatAndPrivacyErrors(t *testing.T) {
	s := &Server{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for _, err := range []error{fmt.Errorf("%w: x", instance.ErrInvalidChatChange), fmt.Errorf("%w: x", instance.ErrInvalidPrivacy)} {
		w := httptest.NewRecorder()
		s.fail(w, err)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%v: status %d, want 400", err, w.Code)
		}
	}
}
