package providers

import (
	"errors"
	"fmt"
	"time"
)

// Normalized error taxonomy. Use errors.Is against these.
var (
	ErrAuth        = errors.New("auth failed")              // 401/403, bad or expired credentials, missing scope
	ErrRateLimited = errors.New("rate limited")             // 429; see RetryAfter
	ErrNotFound    = errors.New("not found")                // 404
	ErrConflict    = errors.New("conflict")                 // 409
	ErrTransient   = errors.New("transient failure")        // 5xx, network, timeout, circuit open
	ErrUnsupported = errors.New("unsupported operation")    // no API path
	ErrInvalid     = errors.New("invalid request")          // 400/422, bad input, oversize response
	ErrBlocked     = errors.New("blocked by egress policy") // SSRF protection
)

// Error carries provider context and a normalized kind. Messages are redacted.
type Error struct {
	Kind       error
	Provider   string
	Op         string
	HTTPStatus int
	RetryAfter time.Duration
	Msg        string
}

func (e *Error) Error() string {
	s := fmt.Sprintf("%s %s: %v", e.Provider, e.Op, e.Kind)
	if e.HTTPStatus != 0 {
		s += fmt.Sprintf(" (http %d)", e.HTTPStatus)
	}
	if e.Msg != "" {
		s += ": " + e.Msg
	}
	return s
}

// Unwrap lets errors.Is(err, ErrAuth) work.
func (e *Error) Unwrap() error { return e.Kind }

func newErr(kind error, provider, op, msg string) *Error {
	return &Error{Kind: kind, Provider: provider, Op: op, Msg: msg}
}

func isKind(err, kind error) bool { return errors.Is(err, kind) }

// RetryAfter extracts the retry delay from a rate limit error.
func RetryAfter(err error) (time.Duration, bool) {
	var e *Error
	if errors.As(err, &e) && errors.Is(e.Kind, ErrRateLimited) {
		return e.RetryAfter, true
	}
	return 0, false
}

// IsRetryable reports whether a job runner should retry later.
func IsRetryable(err error) bool {
	return errors.Is(err, ErrTransient) || errors.Is(err, ErrRateLimited)
}

// withOp stamps provider/op onto errors returned by lower layers.
func withOp(err error, provider, op string) error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		c := *e
		if c.Provider == "" {
			c.Provider = provider
		}
		if c.Op == "" {
			c.Op = op
		}
		return &c
	}
	for _, k := range []error{ErrAuth, ErrRateLimited, ErrNotFound, ErrConflict, ErrUnsupported, ErrInvalid, ErrBlocked} {
		if errors.Is(err, k) { // a bare sentinel (e.g. injected by a test double)
			return &Error{Kind: k, Provider: provider, Op: op}
		}
	}
	return &Error{Kind: ErrTransient, Provider: provider, Op: op, Msg: redactGeneric(err.Error())}
}
