package handlers

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
)

// apiError is an error the client caused; its message is safe to show.
type apiError struct {
	status int
	msg    string
}

func (e *apiError) Error() string { return e.msg }

func badRequest(format string, a ...any) error {
	return &apiError{http.StatusBadRequest, fmt.Sprintf(format, a...)}
}

func notFound(format string, a ...any) error {
	return &apiError{http.StatusNotFound, fmt.Sprintf(format, a...)}
}

// respondError maps a client error to its status and everything else to 500.
func respondError(w http.ResponseWriter, r *http.Request, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		respondWithError(w, ae.status, ae.msg)
		return
	}
	respondInternalError(w, r, err)
}

// respondInternalError logs the underlying error and sends a generic message.
// Never leak database or internal details to clients.
func respondInternalError(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("request failed",
		"method", r.Method,
		"path", r.URL.Path,
		"query", r.URL.RawQuery,
		"err", err)
	respondWithJSON(w, http.StatusInternalServerError, errorBody{Error: "internal error"})
}
