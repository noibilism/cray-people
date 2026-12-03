package core

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
)

// Error codes (ARCHITECTURE.md section 4).
const (
	CodeBadRequest      = "bad_request"
	CodeUnauthenticated = "unauthenticated"
	CodeForbidden       = "forbidden"
	CodeNotFound        = "not_found"
	CodeConflict        = "conflict"
	CodeValidation      = "validation_failed"
	CodeRateLimited     = "rate_limited"
	CodeInternal        = "internal"
)

// AppError is the only error type that is rendered to clients verbatim.
// Anything else is logged and rendered as a generic internal error.
type AppError struct {
	Status     int
	Code       string
	Message    string
	Details    map[string]any
	RetryAfter int // seconds, for rate limiting
	Err        error
}

func (e *AppError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Err)
	}
	return e.Code + ": " + e.Message
}

func (e *AppError) Unwrap() error { return e.Err }

// WithDetail returns a copy carrying one more detail entry.
func (e *AppError) WithDetail(k string, v any) *AppError {
	c := *e
	c.Details = map[string]any{}
	for kk, vv := range e.Details {
		c.Details[kk] = vv
	}
	c.Details[k] = v
	return &c
}

func newErr(status int, code, msg string) *AppError {
	return &AppError{Status: status, Code: code, Message: msg}
}

func ErrBadRequest(msg string) *AppError { return newErr(http.StatusBadRequest, CodeBadRequest, msg) }
func ErrUnauthenticated(msg string) *AppError {
	if msg == "" {
		msg = "Authentication required"
	}
	return newErr(http.StatusUnauthorized, CodeUnauthenticated, msg)
}
func ErrForbidden(msg string) *AppError {
	if msg == "" {
		msg = "You do not have permission to do this"
	}
	return newErr(http.StatusForbidden, CodeForbidden, msg)
}
func ErrNotFound(what string) *AppError {
	if what == "" {
		what = "Resource"
	}
	return newErr(http.StatusNotFound, CodeNotFound, what+" not found")
}
func ErrConflict(msg string) *AppError { return newErr(http.StatusConflict, CodeConflict, msg) }
func ErrPayloadTooLarge() *AppError {
	return newErr(http.StatusRequestEntityTooLarge, CodeBadRequest, "Request body too large")
}
func ErrUnsupportedMedia() *AppError {
	return newErr(http.StatusUnsupportedMediaType, CodeBadRequest, "Content-Type must be application/json")
}

// ErrValidation builds a 422 with per-field messages in details.fields.
func ErrValidation(fields map[string]string) *AppError {
	e := newErr(http.StatusUnprocessableEntity, CodeValidation, "Validation failed")
	e.Details = map[string]any{"fields": fields}
	return e
}

func ErrRateLimited(retryAfterSeconds int) *AppError {
	e := newErr(http.StatusTooManyRequests, CodeRateLimited, "Too many requests, slow down")
	e.RetryAfter = retryAfterSeconds
	return e
}

// ErrInternal wraps an unexpected error. The cause is logged, never returned.
func ErrInternal(err error) *AppError {
	e := newErr(http.StatusInternalServerError, CodeInternal, "Something went wrong")
	e.Err = err
	return e
}

// AsAppError converts any error to an AppError (unknown errors become internal).
func AsAppError(err error) *AppError {
	var ae *AppError
	if errors.As(err, &ae) {
		return ae
	}
	return ErrInternal(err)
}

func (e *AppError) retryHeader() string { return strconv.Itoa(e.RetryAfter) }

// errorBody is the JSON error envelope.
type errorBody struct {
	Error errorInner `json:"error"`
}

type errorInner struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Details   map[string]any `json:"details,omitempty"`
	RequestID string         `json:"request_id,omitempty"`
}
