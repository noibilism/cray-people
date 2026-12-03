package ledger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Environment variables read by FromEnv.
const (
	EnvURL   = "LEDGERTRACK_URL"
	EnvToken = "LEDGERTRACK_TOKEN"
)

// exponent returns the number of decimal places of a currency (asset precision).
func exponent(cur string) int {
	switch cur {
	case "JPY", "KRW", "UGX", "RWF", "XOF", "XAF", "VND", "CLP":
		return 0
	case "KWD", "BHD", "OMR", "JOD", "TND":
		return 3
	}
	return 2
}

// Asset returns the LedgerTrack asset string for a currency, for example "NGN/2".
func Asset(currency string) string { return fmt.Sprintf("%s/%d", currency, exponent(currency)) }

// LedgerTrackProvider posts journals to a LedgerTrack (Formance Ledger v2 compatible) server:
// one ledger per entity named t-{tenant_slug}-e-{entity_code}, balanced postings, the journal's
// idempotency key sent as the Idempotency-Key header and as the transaction reference.
type LedgerTrackProvider struct {
	BaseURL string
	Token   string
	Client  *http.Client
}

// NewLedgerTrack builds the adapter. The base URL must be https, or http for localhost only: it is the
// single allowlisted host (SSRF guard) and redirects are never followed.
func NewLedgerTrack(baseURL, token string) (*LedgerTrackProvider, error) {
	if strings.TrimSpace(baseURL) == "" || strings.TrimSpace(token) == "" {
		return nil, ErrNotConfigured
	}
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("ledger: invalid %s", EnvURL)
	}
	if u.Scheme != "https" {
		host := u.Hostname()
		ip := net.ParseIP(host)
		if u.Scheme != "http" || !(host == "localhost" || (ip != nil && ip.IsLoopback())) {
			return nil, fmt.Errorf("ledger: %s must use https (http is allowed for localhost only)", EnvURL)
		}
	}
	return &LedgerTrackProvider{
		BaseURL: u.String(), Token: token,
		Client: &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// FromEnv returns the LedgerTrack provider when LEDGERTRACK_URL and LEDGERTRACK_TOKEN are set and valid,
// otherwise the NoopLedger. The second result explains a fallback ("" when LedgerTrack is active).
func FromEnv() (Provider, string) {
	u, t := os.Getenv(EnvURL), os.Getenv(EnvToken)
	if u == "" && t == "" {
		return NoopLedger{}, "LEDGERTRACK_URL not set"
	}
	p, err := NewLedgerTrack(u, t)
	if err != nil {
		return NoopLedger{}, err.Error()
	}
	return p, ""
}

// Name implements Provider.
func (*LedgerTrackProvider) Name() string { return "ledgertrack" }

type ltPosting struct {
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Amount      int64  `json:"amount"`
	Asset       string `json:"asset"`
}

// address converts a payroll account name to a LedgerTrack address (letters, digits, underscore, colon).
func address(account string) string { return strings.ReplaceAll(account, "-", "_") }

// ToPostings pairs debits (destination) with credits (source) per currency into source->destination
// postings. The pairing is deterministic (input order) and preserves each account total.
func ToPostings(j Journal) ([]ltPosting, error) {
	if err := j.Validate(); err != nil {
		return nil, err
	}
	type leg struct {
		account string
		amount  int64
	}
	byCur := map[string]*struct{ dr, cr []leg }{}
	var order []string
	for _, p := range j.Postings {
		c := byCur[p.Currency]
		if c == nil {
			c = &struct{ dr, cr []leg }{}
			byCur[p.Currency] = c
			order = append(order, p.Currency)
		}
		if p.Side == Debit {
			c.dr = append(c.dr, leg{address(p.Account), p.Amount})
		} else {
			c.cr = append(c.cr, leg{address(p.Account), p.Amount})
		}
	}
	var out []ltPosting
	for _, cur := range order {
		c := byCur[cur]
		i, k := 0, 0
		for i < len(c.dr) && k < len(c.cr) {
			n := c.dr[i].amount
			if c.cr[k].amount < n {
				n = c.cr[k].amount
			}
			if c.dr[i].account != c.cr[k].account {
				out = append(out, ltPosting{Source: c.cr[k].account, Destination: c.dr[i].account, Amount: n, Asset: Asset(cur)})
			}
			c.dr[i].amount -= n
			c.cr[k].amount -= n
			if c.dr[i].amount == 0 {
				i++
			}
			if c.cr[k].amount == 0 {
				k++
			}
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: nothing to post", ErrInvalidJournal)
	}
	return out, nil
}

type apiError struct {
	Status int
	Code   string
	Msg    string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("ledgertrack %d %s: %s", e.Status, e.Code, e.Msg)
}

func (e *apiError) permanent() bool {
	return e.Status >= 400 && e.Status < 500 && e.Status != 401 && e.Status != 403 && e.Status != 404 && e.Status != 408 && e.Status != 425 && e.Status != 429
}

// do sends a request and decodes {"data": ...} into out. Transient problems return plain errors, permanent
// ones wrap ErrRejected.
func (p *LedgerTrackProvider) do(ctx context.Context, method, path string, headers map[string]string, body any, out any) (http.Header, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.BaseURL+path, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.Token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ledgertrack request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("ledgertrack response: %w", err)
	}
	if resp.StatusCode >= 300 {
		ae := &apiError{Status: resp.StatusCode}
		var eb struct {
			ErrorCode    string `json:"errorCode"`
			ErrorMessage string `json:"errorMessage"`
		}
		if json.Unmarshal(raw, &eb) == nil {
			ae.Code, ae.Msg = eb.ErrorCode, eb.ErrorMessage
		}
		if len(ae.Msg) > 300 {
			ae.Msg = ae.Msg[:300]
		}
		if ae.permanent() {
			return resp.Header, fmt.Errorf("%w: %v", ErrRejected, ae)
		}
		return resp.Header, ae
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.Header, fmt.Errorf("ledgertrack response is not valid JSON: %w", err)
		}
	}
	return resp.Header, nil
}

func (p *LedgerTrackProvider) ensureLedger(ctx context.Context, name string) error {
	_, err := p.do(ctx, http.MethodPost, "/v2/"+url.PathEscape(name), nil, map[string]any{}, nil)
	var ae *apiError
	if errors.As(err, &ae) && ae.Status == http.StatusConflict {
		return nil // already exists
	}
	if err != nil && strings.Contains(err.Error(), "LEDGER_ALREADY_EXISTS") {
		return nil
	}
	return err
}

type txResponse struct {
	Data struct {
		ID json.Number `json:"id"`
	} `json:"data"`
}

// PostJournal creates a transaction. A 404 (ledger missing) creates the ledger once and retries.
func (p *LedgerTrackProvider) PostJournal(ctx context.Context, ref Ref, j Journal) (PostResult, error) {
	posts, err := ToPostings(j)
	if err != nil {
		return PostResult{}, fmt.Errorf("%w: %v", ErrRejected, err)
	}
	name := ref.LedgerName()
	date := j.Date
	if date.IsZero() {
		date = time.Now()
	}
	meta := map[string]string{"source": "cray-people", "tenant": ref.TenantSlug, "entity": ref.EntityCode, "reference": j.Reference}
	for k, v := range j.Metadata {
		meta[k] = v
	}
	if j.Description != "" {
		meta["description"] = j.Description
	}
	body := map[string]any{"postings": posts, "reference": j.IdempotencyKey, "metadata": meta, "timestamp": date.UTC().Format(time.RFC3339)}
	var tx txResponse
	send := func() (http.Header, error) {
		return p.do(ctx, http.MethodPost, "/v2/"+url.PathEscape(name)+"/transactions", map[string]string{"Idempotency-Key": j.IdempotencyKey}, body, &tx)
	}
	h, err := send()
	var ae *apiError
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		if cerr := p.ensureLedger(ctx, name); cerr != nil {
			return PostResult{}, cerr
		}
		h, err = send()
	}
	if err != nil {
		return PostResult{}, err
	}
	id := tx.Data.ID.String()
	if id == "" {
		return PostResult{}, errors.New("ledgertrack response has no transaction id")
	}
	return PostResult{ID: id, Replayed: strings.EqualFold(h.Get("Idempotency-Hit"), "true")}, nil
}

// GetBalance reads the volumes of one account for one currency.
func (p *LedgerTrackProvider) GetBalance(ctx context.Context, ref Ref, account, currency string) (Balance, error) {
	var out struct {
		Data struct {
			Volumes map[string]struct {
				Input   json.Number `json:"input"`
				Output  json.Number `json:"output"`
				Balance json.Number `json:"balance"`
			} `json:"volumes"`
		} `json:"data"`
	}
	path := "/v2/" + url.PathEscape(ref.LedgerName()) + "/accounts/" + url.PathEscape(address(account)) + "?expand=volumes"
	if _, err := p.do(ctx, http.MethodGet, path, nil, nil, &out); err != nil {
		var ae *apiError
		if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
			return Balance{Account: account, Currency: currency}, nil // account never posted to
		}
		return Balance{}, err
	}
	v, ok := out.Data.Volumes[Asset(currency)]
	if !ok {
		return Balance{Account: account, Currency: currency}, nil
	}
	num := func(n json.Number) int64 { i, _ := strconv.ParseInt(n.String(), 10, 64); return i }
	return Balance{Account: account, Currency: currency, Input: num(v.Input), Output: num(v.Output), Balance: num(v.Balance)}, nil
}

// Reverse reverts a previously posted transaction by id.
func (p *LedgerTrackProvider) Reverse(ctx context.Context, ref Ref, journalID, idempotencyKey string) (PostResult, error) {
	if strings.TrimSpace(journalID) == "" || strings.TrimSpace(idempotencyKey) == "" {
		return PostResult{}, fmt.Errorf("%w: journal id and idempotency key required", ErrRejected)
	}
	for _, r := range journalID {
		if r < '0' || r > '9' {
			return PostResult{}, fmt.Errorf("%w: journal id must be numeric", ErrRejected)
		}
	}
	var tx txResponse
	h, err := p.do(ctx, http.MethodPost, "/v2/"+url.PathEscape(ref.LedgerName())+"/transactions/"+journalID+"/revert",
		map[string]string{"Idempotency-Key": idempotencyKey}, map[string]any{}, &tx)
	if err != nil {
		return PostResult{}, err
	}
	return PostResult{ID: tx.Data.ID.String(), Replayed: strings.EqualFold(h.Get("Idempotency-Hit"), "true")}, nil
}

var _ Provider = (*LedgerTrackProvider)(nil)
