package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/firezaprepo/firezap-api/internal/cloud"
	"github.com/firezaprepo/firezap-api/internal/instance"
	"github.com/firezaprepo/firezap-api/internal/store"
)

func errorBody(t *testing.T, w *httptest.ResponseRecorder) (string, string) {
	t.Helper()
	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body is not JSON: %q", w.Body.String())
	}
	return body.Error, body.Code
}

func TestFailCodes(t *testing.T) {
	s := &Server{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{fmt.Errorf("x: %w", store.ErrNotFound), 404, codeInstanceNotFound},
		{fmt.Errorf("%w: x", instance.ErrNotConnected), 409, codeNotConnected},
		{instance.ErrAlreadyLinked, 409, codeAlreadyLinked},
		{instance.ErrExists, 409, codeInstanceExists},
		{fmt.Errorf("%w: x", instance.ErrOptedOut), 409, codeOptedOut},
		{instance.ErrCloudLocked, 409, codeCloudLocked},
		{instance.ErrCloudUnsupported, 409, codeCloudUnsupported},
		{instance.ErrNotCloud, 409, codeCloudOnly},
		{instance.ErrSendLogOff, 409, codeSendLogOff},
		{instance.ErrLabelsSyncing, 409, codeLabelsSyncing},
		{fmt.Errorf("%w: x", instance.ErrInvalidMedia), 400, codeInvalidRequest},
		{fmt.Errorf("%w: %w — x", instance.ErrInvalidMessageRef, instance.ErrMessageNotRemembered), 400, codeMessageNotRemembered},
		{fmt.Errorf("%w: %w — x", instance.ErrInvalidCall, instance.ErrCallNotRemembered), 400, codeCallNotRemembered},
		{instance.ErrLabelNotFound, 404, codeLabelNotFound},
		{instance.ErrNotOptedOut, 404, codeNotOptedOut},
		{instance.ErrNoPhoto, 404, codeNoPhoto},
		{instance.ErrPhotoHidden, 403, codePhotoHidden},
		{instance.ErrNotOnWhatsApp, 422, codeNotOnWhatsApp},
		{instance.ErrOutsideWindow, 422, codeOutsideWindow},
		{instance.ErrMediaTooLarge, 413, codeTooLarge},
		{fmt.Errorf("%w: x", instance.ErrSendFailed), 502, codeSendFailed},
		{instance.ErrMediaGone, 410, codeMediaGone},
		{&instance.RateLimitError{Reason: "slow"}, 429, codeRateLimited},
		{&cloud.Error{Status: 401, Code: 190, Message: "expired"}, 502, codeMetaTokenInvalid},
		{&cloud.Error{Status: 400, Code: 131047, Message: "window"}, 422, codeOutsideWindow},
		{&cloud.Error{Status: 400, Code: 130429, Message: "rate"}, 429, codeWhatsAppLimited},
		{&cloud.Error{Status: 400, Code: 132001, Message: "template"}, 400, codeMetaError},
		{io.ErrUnexpectedEOF, 500, codeInternal},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		s.fail(w, c.err)
		msg, code := errorBody(t, w)
		if w.Code != c.status || code != c.code || msg == "" {
			t.Errorf("%v: %d %q %q, want %d %q", c.err, w.Code, code, msg, c.status, c.code)
		}
	}
}

func TestStatusCodeCoversEveryErrorStatus(t *testing.T) {
	for _, st := range []int{400, 401, 403, 404, 405, 409, 410, 413, 422, 429, 500, 502, 503, 504} {
		if !slices.Contains(errorCodes, statusCode(st)) {
			t.Errorf("status %d has code %q, which is not in errorCodes", st, statusCode(st))
		}
	}
}

// TestErrorCodesAreDocumented keeps errorCodes, the constants and the ErrorCode enum of
// openapi.json the same list.
func TestErrorCodesAreDocumented(t *testing.T) {
	src, err := os.ReadFile("errors.go")
	if err != nil {
		t.Fatal(err)
	}
	consts := regexp.MustCompile(`(?m)^\s+code\w+\s+= "([a-z_]+)"`).FindAllStringSubmatch(string(src), -1)
	if len(consts) != len(errorCodes) {
		t.Errorf("%d code constants, but errorCodes has %d", len(consts), len(errorCodes))
	}
	seen := map[string]bool{}
	for _, c := range errorCodes {
		if seen[c] {
			t.Errorf("code %q is listed twice", c)
		}
		seen[c] = true
	}
	raw, err := os.ReadFile("../docsite/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Components struct {
			Schemas map[string]struct {
				Enum []string `json:"enum"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	enum := spec.Components.Schemas["ErrorCode"].Enum
	for _, c := range errorCodes {
		if !slices.Contains(enum, c) {
			t.Errorf("code %q is not in the ErrorCode enum of openapi.json", c)
		}
	}
	for _, c := range enum {
		if !seen[c] {
			t.Errorf("openapi.json documents %q, which the server never sends", c)
		}
	}
}

func TestUnknownRoutesAnswerJSON(t *testing.T) {
	srv, _ := testServer(t)
	cases := []struct {
		method, path string
		status       int
		code         string
	}{
		{"GET", "/nope", 404, codeNotFound},
		{"GET", "/instances/x/nope", 404, codeNotFound},
		{"PATCH", "/health", 405, codeMethodNotAllowed},
	}
	for _, c := range cases {
		resp := do(t, c.method, srv.URL+c.path, "", "")
		var body struct{ Error, Code string }
		_ = json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		if resp.StatusCode != c.status || body.Code != c.code || body.Error == "" {
			t.Errorf("%s %s: %d %+v, want %d %q", c.method, c.path, resp.StatusCode, body, c.status, c.code)
		}
		if c.status == 405 && resp.Header.Get("Allow") == "" {
			t.Errorf("%s %s: 405 without Allow", c.method, c.path)
		}
	}
	// A known route still answers as before, and errors of the handlers carry their code too.
	resp := do(t, "GET", srv.URL+"/health", "", "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET /health = %d", resp.StatusCode)
	}
	resp = do(t, "GET", srv.URL+"/instances", "wrong", "")
	var body struct{ Code string }
	_ = json.NewDecoder(resp.Body).Decode(&body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || body.Code != codeUnauthorized {
		t.Errorf("wrong admin key: %d %q", resp.StatusCode, body.Code)
	}
}

func TestJSONProblemNamesTheField(t *testing.T) {
	var body struct {
		To    string   `json:"to"`
		Delay int      `json:"delay"`
		IDs   []string `json:"ids"`
	}
	cases := map[string]string{
		``:                     "the body is empty",
		`{"to": "x",`:          "malformed JSON",
		`{"to": 5}`:            `"to" must be a string`,
		`{"delay": "soon"}`:    `"delay" must be a whole number`,
		`{"ids": "a"}`:         `"ids" must be a list`,
		`{"texto": "x"}`:       `unknown field "texto"`,
		`["x"]`:                "the body must be an object",
		`{"to": "x"} trailing`: "",
	}
	for in, want := range cases {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", strings.NewReader(in))
		ok := decode(w, r, &body)
		if want == "" {
			continue
		}
		msg, code := errorBody(t, w)
		if ok || code != codeInvalidRequest || !strings.Contains(msg, want) {
			t.Errorf("%q: ok=%v %q %q, want %q", in, ok, code, msg, want)
		}
	}
}
