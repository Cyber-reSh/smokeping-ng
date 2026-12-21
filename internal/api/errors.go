package api

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/brightcolor/spng/internal/apperr"
)

// statusByCode maps the stable error codes to HTTP statuses. Codes that are not listed answer 422.
var statusByCode = map[string]int{
	"not_found":              http.StatusNotFound,
	"setup_closed":           http.StatusNotFound,
	"unknown_setting":        http.StatusNotFound,
	"no_check":               http.StatusNotFound,
	"check_not_found":        http.StatusNotFound,
	"not_in_trash":           http.StatusNotFound,
	"restore_blocked":        http.StatusConflict,
	"restore_replaced":       http.StatusConflict,
	"trace_not_found":        http.StatusNotFound,
	"trace_disabled":         http.StatusConflict,
	"trace_busy":             http.StatusTooManyRequests,
	"trace_no_permission":    http.StatusServiceUnavailable,
	"duplicate_name":         http.StatusConflict,
	"too_many_checks":        http.StatusConflict,
	"cycle":                  http.StatusConflict,
	"parent_not_folder":      http.StatusConflict,
	"target_not_host":        http.StatusConflict,
	"unauthenticated":        http.StatusUnauthorized,
	"invalid_credentials":    http.StatusUnauthorized,
	"totp_required":          http.StatusUnauthorized,
	"invalid_totp":           http.StatusUnauthorized,
	"totp_used":              http.StatusUnauthorized,
	"wrong_password":         http.StatusForbidden,
	"totp_already_on":        http.StatusConflict,
	"totp_off":               http.StatusConflict,
	"totp_no_setup":          http.StatusConflict,
	"totp_setup_expired":     http.StatusConflict,
	"totp_unavailable":       http.StatusServiceUnavailable,
	"totp_key_unreadable":    http.StatusServiceUnavailable,
	"account_locked":         http.StatusTooManyRequests,
	"too_many_attempts":      http.StatusTooManyRequests,
	"too_many_tests":         http.StatusTooManyRequests,
	"bad_setup_code":         http.StatusForbidden,
	"network_not_allowed":    http.StatusForbidden,
	"invalid_json":           http.StatusBadRequest,
	"invalid_port":           http.StatusBadRequest,
	"invalid_check":          http.StatusBadRequest,
	"invalid_dns_name":       http.StatusBadRequest,
	"invalid_header":         http.StatusBadRequest,
	"header_value_missing":   http.StatusBadRequest,
	"password_missing":       http.StatusBadRequest,
	"password_unreadable":    http.StatusBadRequest,
	"unknown_check_kind":     http.StatusBadRequest,
	"body_needs_method":      http.StatusBadRequest,
	"invalid_body":           http.StatusBadRequest,
	"body_type_needs_body":   http.StatusBadRequest,
	"http2_needs_tls":        http.StatusBadRequest,
	"invalid_pattern":        http.StatusBadRequest,
	"copy_kind_mismatch":     http.StatusBadRequest,
	"invalid_source_address": http.StatusBadRequest,
	"invalid_path_kind":      http.StatusBadRequest,
	"path_not_found":         http.StatusNotFound,
	"agent_unauthorized":     http.StatusUnauthorized,
	"agents_disabled":        http.StatusServiceUnavailable,
	"not_an_agent":           http.StatusConflict,
	"clock_skew":             http.StatusUnprocessableEntity,
	"path_group_not_found":   http.StatusNotFound,
	"path_in_use":            http.StatusConflict,
	"path_builtin":           http.StatusConflict,
	"path_check_readonly":    http.StatusConflict,
	"check_inherited":        http.StatusConflict,
	"invalid_selection":      http.StatusBadRequest,
	"invalid_index":          http.StatusBadRequest,
	"request_too_large":      http.StatusRequestEntityTooLarge,
	"unsupported_media_type": http.StatusUnsupportedMediaType,
	"method_not_allowed":     http.StatusMethodNotAllowed,
}

type errorBody struct {
	Error *apperr.Error `json:"error"`
}

// writeJSON sends a JSON body with the given status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError answers with the readable error. Errors that carry no message for people are logged and
// replaced by a general message, so technical details never reach the browser.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "problem", err.Error())
		ae = apperr.New("internal_error", "Something went wrong inside Smokeping-ng.",
			"Try again in a moment. If it keeps happening, look at the server log and report the problem.")
		writeJSON(w, http.StatusInternalServerError, errorBody{ae})
		return
	}
	status, ok := statusByCode[ae.Code]
	if !ok {
		status = http.StatusUnprocessableEntity
	}
	writeJSON(w, status, errorBody{ae})
}

func notFound(what string) *apperr.Error {
	return apperr.New("not_found", what, "Check the address, or reload the page.")
}
