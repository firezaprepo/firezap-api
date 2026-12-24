package httpapi

import (
	"net/http"
	"net/http/httptest"
)

// Error codes. Every error body carries one in "code", next to the English message in "error".
// The codes are part of the API contract: an integration branches on the code, never on the
// message, which may be reworded in any version. New codes may be added; a code is never
// renamed or given another meaning. Keep this list and the ErrorCode enum of openapi.json equal.
const (
	codeInvalidRequest       = "invalid_request"
	codeMessageNotRemembered = "message_not_remembered"
	codeCallNotRemembered    = "call_not_remembered"
	codeUnauthorized         = "unauthorized"
	codeForbidden            = "forbidden"
	codeKeyScope             = "key_scope"
	codeNotFound             = "not_found"
	codeInstanceNotFound     = "instance_not_found"
	codeKeyNotFound          = "key_not_found"
	codeLabelNotFound        = "label_not_found"
	codeGroupNotFound        = "group_not_found"
	codeNotOptedOut          = "not_opted_out"
	codeNoPhoto              = "no_photo"
	codePhotoHidden          = "photo_hidden"
	codeMethodNotAllowed     = "method_not_allowed"
	codeConflict             = "conflict"
	codeInstanceExists       = "instance_exists"
	codeNotConnected         = "not_connected"
	codeAlreadyLinked        = "already_linked"
	codeCloudUnsupported     = "cloud_unsupported"
	codeCloudOnly            = "cloud_only"
	codeCloudLocked          = "cloud_locked"
	codeOptedOut             = "opted_out"
	codeSendLogOff           = "send_log_off"
	codeLabelsSyncing        = "labels_syncing"
	codeTooManyKeys          = "too_many_keys"
	codeGone                 = "gone"
	codeMediaGone            = "media_gone"
	codeInviteRevoked        = "invite_revoked"
	codeTooLarge             = "too_large"
	codeUnprocessable        = "unprocessable"
	codeNotOnWhatsApp        = "not_on_whatsapp"
	codeOutsideWindow        = "outside_window"
	codeRateLimited          = "rate_limited"
	codeWhatsAppLimited      = "whatsapp_rate_limited"
	codeTooManyStreams       = "too_many_streams"
	codeTooManyWrongKeys     = "too_many_wrong_keys"
	codeWhatsAppRefused      = "whatsapp_refused"
	codeMetaTokenInvalid     = "meta_token_invalid"
	codeMetaError            = "meta_error"
	codeSendFailed           = "send_failed"
	codeInternal             = "internal"
	codeBusy                 = "busy"
	codeTimeout              = "timeout"
)

// errorCodes lists every code, for the test that keeps openapi.json in step.
var errorCodes = []string{
	codeInvalidRequest, codeMessageNotRemembered, codeCallNotRemembered, codeUnauthorized, codeForbidden, codeKeyScope, codeNotFound,
	codeInstanceNotFound, codeKeyNotFound, codeLabelNotFound, codeGroupNotFound, codeNotOptedOut,
	codeNoPhoto, codePhotoHidden, codeMethodNotAllowed, codeConflict, codeInstanceExists,
	codeNotConnected, codeAlreadyLinked, codeCloudUnsupported, codeCloudOnly, codeCloudLocked,
	codeOptedOut, codeSendLogOff, codeLabelsSyncing, codeTooManyKeys, codeGone, codeMediaGone,
	codeInviteRevoked, codeTooLarge, codeUnprocessable, codeNotOnWhatsApp, codeOutsideWindow,
	codeRateLimited, codeWhatsAppLimited, codeTooManyStreams, codeTooManyWrongKeys,
	codeWhatsAppRefused, codeMetaTokenInvalid, codeMetaError, codeSendFailed, codeInternal,
	codeBusy, codeTimeout,
}

// statusCode is the code of an error that has no more specific one.
func statusCode(status int) string {
	switch status {
	case http.StatusBadRequest:
		return codeInvalidRequest
	case http.StatusUnauthorized:
		return codeUnauthorized
	case http.StatusForbidden:
		return codeForbidden
	case http.StatusNotFound:
		return codeNotFound
	case http.StatusMethodNotAllowed:
		return codeMethodNotAllowed
	case http.StatusConflict:
		return codeConflict
	case http.StatusGone:
		return codeGone
	case http.StatusRequestEntityTooLarge:
		return codeTooLarge
	case http.StatusUnprocessableEntity:
		return codeUnprocessable
	case http.StatusTooManyRequests:
		return codeRateLimited
	case http.StatusBadGateway:
		return codeSendFailed
	case http.StatusServiceUnavailable:
		return codeBusy
	case http.StatusGatewayTimeout:
		return codeTimeout
	}
	return codeInternal
}

// writeError answers an error with the code of its status.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeCode(w, status, statusCode(status), msg)
}

// writeCode answers an error with a specific code.
func writeCode(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": msg, "code": code})
}

// writeCodeWith answers an error with a specific code and more fields (retryAfter, metaCode).
func writeCodeWith(w http.ResponseWriter, status int, code, msg string, extra map[string]any) {
	body := map[string]any{"error": msg, "code": code}
	for k, v := range extra {
		body[k] = v
	}
	writeJSON(w, status, body)
}

// jsonFallback answers an unknown route (404) or a known route with another method (405) with
// the same JSON body as every other error, instead of the router's plain text.
func jsonFallback(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := mux.Handler(r)
		if pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code < 400 {
			for k, v := range rec.Header() {
				w.Header()[k] = v
			}
			w.WriteHeader(rec.Code)
			_, _ = w.Write(rec.Body.Bytes())
			return
		}
		if allow := rec.Header().Get("Allow"); allow != "" {
			w.Header().Set("Allow", allow)
		}
		if rec.Code == http.StatusMethodNotAllowed {
			writeError(w, rec.Code, "this route does not answer "+r.Method)
			return
		}
		writeError(w, rec.Code, "no such route: "+r.Method+" "+r.URL.Path)
	})
}
