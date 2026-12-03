package lifecycle

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

type rowScanner interface{ Scan(dest ...any) error }

// pathUUID parses a UUID route parameter; a malformed id is a plain 404.
func pathUUID(ctx contractshttp.Context, name, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Request().Route(name))
	if err != nil {
		return uuid.Nil, core.ErrNotFound(what)
	}
	return id, nil
}

// bindOptional binds a JSON body when present and leaves dst untouched for an empty body.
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

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	return strings.ReplaceAll(s, `_`, `\_`)
}

func itoa(n int) string { return strconv.Itoa(n) }

const dayLayout = "2006-01-02"

// parseDay reads a strict YYYY-MM-DD calendar day.
func parseDay(s string) (time.Time, bool) {
	if len(s) != 10 {
		return time.Time{}, false
	}
	t, err := time.Parse(dayLayout, s)
	return t, err == nil
}

func today() time.Time {
	n := time.Now().UTC()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func payloadString(p map[string]any, k string) string {
	if s, ok := p[k].(string); ok {
		return s
	}
	return ""
}

func fmtDay(t time.Time) string { return t.Format(dayLayout) }
