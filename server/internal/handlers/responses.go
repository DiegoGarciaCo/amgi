package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// errorBody is the shape every error response takes, so clients can rely on it.
type errorBody struct {
	Error string `json:"error"`
}

// respondWithJSON writes a JSON response with the given status.
func respondWithJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		slog.Error("write json", "err", err)
	}
}

// respondWithError writes a JSON error. 5xx errors are logged; 4xx are not
// (they are client mistakes, not server problems).
func respondWithError(w http.ResponseWriter, status int, msg string) {
	if status >= 500 {
		slog.Error("request error", "status", status, "error", msg)
	}
	respondWithJSON(w, status, errorBody{Error: msg})
}
