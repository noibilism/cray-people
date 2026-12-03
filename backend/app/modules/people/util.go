package people

import (
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

const dateLayout = "2006-01-02"

var (
	phoneRe = regexp.MustCompile(`^\+?[0-9][0-9 ()\-]{5,30}$`)
	emailRe = regexp.MustCompile(`^[A-Za-z0-9._%+\-']+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}$`)
	digitRe = regexp.MustCompile(`^[0-9]{6,20}$`)
)

// routeUUID parses a path id; a malformed id is a 404 so ids cannot be probed.
func routeUUID(ctx contractshttp.Context, name, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Request().Route(name))
	if err != nil {
		return uuid.Nil, core.ErrNotFound(what)
	}
	return id, nil
}

func parseDate(field, s string) (time.Time, error) {
	t, err := time.Parse(dateLayout, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, core.ErrValidation(map[string]string{field: "must be a date in YYYY-MM-DD format"})
	}
	return t, nil
}

func today() time.Time {
	n := time.Now().UTC()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func dateStr(t time.Time) string { return t.UTC().Format(dateLayout) }

func dateStrPtr(t sql.NullTime) *string {
	if !t.Valid {
		return nil
	}
	s := dateStr(t.Time)
	return &s
}

func nullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}

func nullUUIDPtr(n uuid.NullUUID) *uuid.UUID {
	if !n.Valid {
		return nil
	}
	u := n.UUID
	return &u
}

func uuidStrPtr(n uuid.NullUUID) *string {
	if !n.Valid {
		return nil
	}
	s := n.UUID.String()
	return &s
}

func nilIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.TrimSpace(s)
}

func strOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// cleanText trims, strips control characters and caps the length (in runes).
func cleanText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) > max {
		r = r[:max]
	}
	return string(r)
}

func slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('_')
				dash = true
			}
		}
	}
	return strings.Trim(b.String(), "_")
}

func validEmail(s string) bool { return len(s) <= 254 && emailRe.MatchString(s) }

func validPhone(s string) bool { return phoneRe.MatchString(s) }

func last4(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= 4 {
		return string(r)
	}
	return string(r[len(r)-4:])
}

func maskLast4(l4 string) string {
	if l4 == "" {
		return ""
	}
	return "****" + l4
}

func fullName(first, last string) string { return strings.TrimSpace(first + " " + last) }

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// internal wraps unexpected errors; AppErrors pass through.
func internal(err error) error {
	if err == nil {
		return nil
	}
	var ae *core.AppError
	if errors.As(err, &ae) {
		return err
	}
	return core.ErrInternal(err)
}

func uuidArray(ids []uuid.UUID) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = id.String()
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func trimSpace(s string) string { return strings.TrimSpace(s) }

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }
