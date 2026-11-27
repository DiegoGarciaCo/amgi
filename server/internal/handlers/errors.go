package handlers

import (
	"log/slog"
	"net/http"

	"github.com/DiegoGarciaCo/amgi/server/internal/apperr"
)

func badRequest(format string, a ...any) error { return apperr.BadRequest(format, a...) }
func notFound(format string, a ...any) error   { return apperr.NotFound(format, a...) }
func forbidden(format string, a ...any) error  { return apperr.Forbidden(format, a...) }

// respondError maps a client error to its status and everything else to 500.
func respondError(w http.ResponseWriter, r *http.Request, err error) {
	if ae, ok := apperr.As(err); ok {
		respondWithError(w, ae.Status, ae.Msg)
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
		"request_id", RequestIDFromContext(r.Context()),
		"err", err)
	respondWithJSON(w, http.StatusInternalServerError, errorBody{Error: "internal error"})
}
