package handlers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/DiegoGarciaCo/amgi/server/internal/accounts"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
)

// ──────────────────────────────────────────────────────────────────────────────
// Middleware type + chaining
// ──────────────────────────────────────────────────────────────────────────────

// Middleware is a standard net/http middleware: takes a handler, returns one.
type Middleware func(http.Handler) http.Handler

// Chain applies middlewares to a handler. The first listed is the OUTERMOST
// (runs first on the way in, last on the way out):
//
//	Chain(h, Recovery, Logger) == Recovery(Logger(h))
func Chain(h http.Handler, mw ...Middleware) http.Handler {
	for i := len(mw) - 1; i >= 0; i-- {
		h = mw[i](h)
	}
	return h
}

// ──────────────────────────────────────────────────────────────────────────────
// Context keys
// ──────────────────────────────────────────────────────────────────────────────

type contextKey string

const requestIDKey contextKey = "requestID"

// RequestIDFromContext returns the per-request ID set by LoggerMiddleware.
func RequestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDKey).(string); ok {
		return v
	}
	return ""
}

// ──────────────────────────────────────────────────────────────────────────────
// responseWriter — captures status + bytes while forwarding optional interfaces.
// ──────────────────────────────────────────────────────────────────────────────

type responseWriter struct {
	http.ResponseWriter
	statusCode  int
	bytes       int
	wroteHeader bool
}

func (rw *responseWriter) WriteHeader(code int) {
	if rw.wroteHeader {
		return
	}
	rw.statusCode = code
	rw.wroteHeader = true
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	if !rw.wroteHeader {
		rw.WriteHeader(http.StatusOK)
	}
	n, err := rw.ResponseWriter.Write(b)
	rw.bytes += n
	return n, err
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (rw *responseWriter) Unwrap() http.ResponseWriter { return rw.ResponseWriter }

// ──────────────────────────────────────────────────────────────────────────────
// Recovery — catch panics so one bad request can't crash the server.
// ──────────────────────────────────────────────────────────────────────────────

func (cfg *apiCfg) RecoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Wrap the writer once, at the outermost layer, so every inner
		// middleware and handler shares the same status/bytes tracking.
		rw := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}

		defer func() {
			if rec := recover(); rec != nil {
				cfg.log.Error("recovered from panic",
					"panic", rec,
					"method", r.Method,
					"path", r.URL.Path,
					"request_id", RequestIDFromContext(r.Context()))

				if rw.wroteHeader {
					return
				}
				respondWithJSON(rw, http.StatusInternalServerError, errorBody{Error: "internal error"})
			}
		}()
		next.ServeHTTP(rw, r)
	})
}

// ──────────────────────────────────────────────────────────────────────────────
// Logger — request ID, timing, status, client IP.
// ──────────────────────────────────────────────────────────────────────────────

func (cfg *apiCfg) LoggerMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		rw, ok := w.(*responseWriter)
		if !ok {
			rw = &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
		}

		requestID := r.Header.Get("X-Request-Id")
		if requestID == "" {
			requestID = newRequestID()
		}
		rw.Header().Set("X-Request-Id", requestID)
		r = r.WithContext(context.WithValue(r.Context(), requestIDKey, requestID))

		next.ServeHTTP(rw, r)

		path := maskSecretPath(r.URL.Path)

		clientIP := r.Header.Get("X-Forwarded-For")
		if clientIP == "" {
			clientIP = r.Header.Get("X-Real-IP")
		}
		if clientIP == "" {
			clientIP = r.RemoteAddr
		}

		fields := []any{
			"request_id", requestID,
			"method", r.Method,
			"path", path,
			"query", r.URL.RawQuery,
			"status", rw.statusCode,
			"bytes", rw.bytes,
			"duration_ms", time.Since(start).Milliseconds(),
			"client_ip", clientIP,
		}
		switch {
		case rw.statusCode >= 500:
			cfg.log.Error("request failed", fields...)
		case rw.statusCode >= 400:
			cfg.log.Warn("request error", fields...)
		default:
			cfg.log.Info("request processed", fields...)
		}
	})
}

// ──────────────────────────────────────────────────────────────────────────────
// Auth — a session token from POST /v1/auth/*, sent as "Authorization: Bearer".
// ──────────────────────────────────────────────────────────────────────────────

const userKey contextKey = "user"

func (cfg *apiCfg) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		u, err := cfg.Accounts.Authenticate(r.Context(), token)
		if errors.Is(err, accounts.ErrUnauthorized) {
			respondWithError(w, http.StatusUnauthorized, "sign in again")
			return
		}
		if err != nil {
			respondInternalError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, u)))
	})
}

// currentUser is the signed-in user; only valid behind requireUser.
func currentUser(r *http.Request) database.User {
	u, _ := r.Context().Value(userKey).(database.User)
	return u
}

func newRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// maskSecretPath hides secret path segments (none yet; invite codes are sent in bodies).
func maskSecretPath(path string) string { return path }
