package core

import (
	"encoding/base64"
	"encoding/json"
	"strconv"

	contractshttp "github.com/goravel/framework/contracts/http"
)

// Pagination limits (ARCHITECTURE.md section 4).
const (
	DefaultLimit = 25
	MaxLimit     = 100
	maxPage      = 100000
)

// PageInfo is the "page" member of list responses.
type PageInfo struct {
	NextCursor string `json:"next_cursor,omitempty"`
	Total      *int64 `json:"total,omitempty"`
	Page       int    `json:"page,omitempty"`
	Limit      int    `json:"limit"`
}

// PageQuery is the parsed pagination request.
type PageQuery struct {
	Limit  int
	Cursor []string // decoded cursor values, nil for the first page
	Page   int      // 1-based, only when ?page= was given
	Offset int
}

// ParsePage reads ?limit=, ?cursor= and ?page=. Invalid values are errors,
// never silently ignored.
func ParsePage(ctx contractshttp.Context) (PageQuery, error) {
	r := ctx.Request().Origin()
	q := r.URL.Query()
	pq := PageQuery{Limit: DefaultLimit}
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return pq, ErrValidation(map[string]string{"limit": "must be a positive integer"})
		}
		if n > MaxLimit {
			n = MaxLimit
		}
		pq.Limit = n
	}
	if s := q.Get("page"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxPage {
			return pq, ErrValidation(map[string]string{"page": "must be a positive integer"})
		}
		pq.Page = n
		pq.Offset = (n - 1) * pq.Limit
	}
	if s := q.Get("cursor"); s != "" {
		vals, err := DecodeCursor(s)
		if err != nil {
			return pq, ErrValidation(map[string]string{"cursor": "is invalid"})
		}
		pq.Cursor = vals
	}
	return pq, nil
}

// EncodeCursor makes an opaque, tamper-evident cursor from key values.
func EncodeCursor(vals ...string) string {
	b, _ := json.Marshal(vals)
	mac := HMACSHA256(cursorKey(), b)[:12]
	return base64.RawURLEncoding.EncodeToString(append(mac, b...))
}

// DecodeCursor reverses EncodeCursor and rejects tampered values.
func DecodeCursor(s string) ([]string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(raw) < 14 {
		return nil, ErrBadRequest("invalid cursor")
	}
	mac, body := raw[:12], raw[12:]
	if !ConstantTimeEqualBytes(mac, HMACSHA256(cursorKey(), body)[:12]) {
		return nil, ErrBadRequest("invalid cursor")
	}
	var vals []string
	if err := json.Unmarshal(body, &vals); err != nil {
		return nil, ErrBadRequest("invalid cursor")
	}
	return vals, nil
}

func cursorKey() []byte {
	if c := AppConfig(); c != nil {
		return DeriveKey(c.JWTSecret, "cursor")
	}
	return []byte("cursor-fallback-key")
}

// Total is a helper to take the address of a count.
func Total(n int64) *int64 { return &n }
