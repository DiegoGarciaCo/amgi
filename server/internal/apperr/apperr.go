// Package apperr carries client-facing errors out of the service packages, so
// handlers can map them to a status without knowing every rule.
package apperr

import (
	"errors"
	"fmt"
	"net/http"
)

// Error is a mistake the client made; Msg is safe to show to the user.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

func newf(status int, format string, a ...any) error {
	return &Error{Status: status, Msg: fmt.Sprintf(format, a...)}
}

func BadRequest(format string, a ...any) error { return newf(http.StatusBadRequest, format, a...) }
func Forbidden(format string, a ...any) error  { return newf(http.StatusForbidden, format, a...) }
func NotFound(format string, a ...any) error   { return newf(http.StatusNotFound, format, a...) }
func Conflict(format string, a ...any) error   { return newf(http.StatusConflict, format, a...) }
func TooMany(format string, a ...any) error    { return newf(http.StatusTooManyRequests, format, a...) }

// As reports whether err is (or wraps) an *Error.
func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// Is404 reports whether err is a NotFound error.
func Is404(err error) bool {
	e, ok := As(err)
	return ok && e.Status == http.StatusNotFound
}
