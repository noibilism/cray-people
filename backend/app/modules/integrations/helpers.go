package integrations

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// pathUUID parses a UUID route parameter; a malformed id is a plain 404 (never reveals existence).
func pathUUID(ctx contractshttp.Context, name, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Request().Route(name))
	if err != nil {
		return uuid.Nil, core.ErrNotFound(what)
	}
	return id, nil
}

// bindOptional binds a JSON body when one is present and leaves dst untouched when the body is empty.
func bindOptional(ctx contractshttp.Context, dst any) error {
	r := ctx.Request().Origin()
	if r.Body == nil || r.Body == http.NoBody {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, core.MaxJSONBytes+2))
	if err != nil {
		return core.ErrBadRequest("Could not read request body")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	return core.Bind(ctx, dst)
}

// escapeLike escapes LIKE metacharacters so user text is matched literally (ESCAPE '\').
func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	return strings.ReplaceAll(s, `_`, `\_`)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// cut on a rune boundary
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

// parseDay reads a YYYY-MM-DD (or RFC3339) date as a calendar day.
func parseDay(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// parseTime reads an RFC3339 timestamp or a plain date.
func parseTime(s string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	if t, ok := parseDay(s); ok {
		return t, true
	}
	return time.Time{}, false
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func itoa(n int) string { return strconv.Itoa(n) }

func asErr[T any](err error, target *T) bool { return errors.As(err, target) }
