package providers

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Options are the transport settings every real adapter accepts.
type Options struct {
	// BaseURL overrides the provider's default API origin (self-hosted GitLab,
	// tests). Its host must be in the provider allowlist or ExtraAllowedHosts.
	BaseURL string
	// ExtraAllowedHosts are additional hosts the platform operator trusts
	// (never tenant supplied).
	ExtraAllowedHosts []string
	Timeout           time.Duration // per attempt, default 15s
	MaxRetries        int           // retries after the first attempt, default 3; negative disables
	BaseBackoff       time.Duration // default 200ms, full jitter
	MaxRetryAfter     time.Duration // longest Retry-After honoured inline, default 5s
	MaxResponseBytes  int64         // default 1 MiB
	BreakerThreshold  int           // consecutive failures to open, default 5
	BreakerCooldown   time.Duration // default 30s
	Now               func() time.Time

	// test hooks (unexported on purpose; tests live in-package)
	allowPrivate bool
	tlsConfig    *tls.Config
	lookup       func(ctx context.Context, host string) ([]netipAddr, error)
	dial         func(ctx context.Context, network, addr string) (net.Conn, error)
	sleep        func(ctx context.Context, d time.Duration) error
}

func (o Options) withDefaults() Options {
	if o.Timeout <= 0 {
		o.Timeout = 15 * time.Second
	}
	if o.MaxRetries == 0 {
		o.MaxRetries = 3
	} else if o.MaxRetries < 0 {
		o.MaxRetries = 0
	}
	if o.BaseBackoff <= 0 {
		o.BaseBackoff = 200 * time.Millisecond
	}
	if o.MaxRetryAfter <= 0 {
		o.MaxRetryAfter = 5 * time.Second
	}
	if o.MaxResponseBytes <= 0 {
		o.MaxResponseBytes = 1 << 20
	}
	if o.BreakerThreshold <= 0 {
		o.BreakerThreshold = 5
	}
	if o.BreakerCooldown <= 0 {
		o.BreakerCooldown = 30 * time.Second
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.sleep == nil {
		o.sleep = sleepCtx
	}
	return o
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// ---- circuit breaker ----

type breaker struct {
	mu        sync.Mutex
	threshold int
	cooldown  time.Duration
	now       func() time.Time
	fails     int
	openUntil time.Time
	probing   bool
}

func (b *breaker) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.openUntil.IsZero() {
		return true
	}
	if b.now().Before(b.openUntil) {
		return false
	}
	if b.probing { // half-open: one trial at a time
		return false
	}
	b.probing = true
	return true
}

func (b *breaker) success() {
	b.mu.Lock()
	b.fails, b.openUntil, b.probing = 0, time.Time{}, false
	b.mu.Unlock()
}

func (b *breaker) failure() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fails++
	if b.probing || b.fails >= b.threshold {
		b.openUntil = b.now().Add(b.cooldown)
		b.probing = false
	}
}

// ---- redaction ----

var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(bearer|basic|zoho-oauthtoken)\s+[A-Za-z0-9._~+/=\-]{6,}`),
	regexp.MustCompile(`xox[abprs]-[A-Za-z0-9-]{6,}`),
	regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{10,}`),
	regexp.MustCompile(`glpat-[A-Za-z0-9_\-]{10,}`),
	regexp.MustCompile(`eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}\.?[A-Za-z0-9_\-]*`),
	regexp.MustCompile(`(?i)(client_secret|refresh_token|access_token|assertion|password|private_key)["'=: ]+[^\s"'&,}]{4,}`),
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(-----END [A-Z ]*PRIVATE KEY-----|$)`),
}

func redactGeneric(s string) string {
	for _, re := range secretPatterns {
		s = re.ReplaceAllString(s, "[REDACTED]")
	}
	return s
}

func redactWith(s string, secrets []string) string {
	for _, sec := range secrets {
		if len(sec) >= 4 {
			s = strings.ReplaceAll(s, sec, "[REDACTED]")
		}
	}
	return redactGeneric(s)
}

// ---- client ----

type client struct {
	provider string
	allow    hostAllow
	hc       *http.Client
	opt      Options
	br       *breaker
	secrets  []string
	rndMu    sync.Mutex
	secMu    sync.RWMutex
	// auth returns the Authorization-style header for requests; may be nil.
	auth func(ctx context.Context) (name, value string, err error)
	// onUnauthorized lets token sources drop a cached token before one retry.
	onUnauthorized func()
}

type netipAddr = netip.Addr

func newClient(provider string, defaultHosts []string, opt Options, secrets ...string) (*client, error) {
	o := opt.withDefaults()
	hosts := append(append([]string{}, defaultHosts...), o.ExtraAllowedHosts...)
	allow := newHostAllow(hosts...)
	d := newSSRFDialer(o.allowPrivate)
	if o.lookup != nil {
		d.lookup = o.lookup
	}
	if o.dial != nil {
		d.dial = o.dial
	}
	c := &client{provider: provider, allow: allow, opt: o, secrets: secrets}
	c.br = &breaker{threshold: o.BreakerThreshold, cooldown: o.BreakerCooldown, now: o.Now}
	c.hc = &http.Client{Transport: newTransport(d, o.tlsConfig), CheckRedirect: sameHostRedirect}
	return c, nil
}

// origin resolves the API origin: the override (validated) or the default.
func (c *client) origin(def string) (string, error) {
	base := def
	if c.opt.BaseURL != "" {
		base = c.opt.BaseURL
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", newErr(ErrInvalid, c.provider, "config", "bad base url")
	}
	if err := validateURL(u, c.allow, c.opt.allowPrivate); err != nil {
		return "", withOp(err, c.provider, "config")
	}
	return strings.TrimRight(base, "/"), nil
}

type request struct {
	op      string
	method  string
	url     string // absolute
	headers map[string]string
	body    []byte
	noAuth  bool
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func (r *response) ok() bool { return r.status >= 200 && r.status < 300 }

func (r *response) decode(v any) error {
	if v == nil || len(r.body) == 0 {
		return nil
	}
	if err := json.Unmarshal(r.body, v); err != nil {
		return newErr(ErrInvalid, "", "decode", "malformed json response")
	}
	return nil
}

func parseRetryAfter(h string, now time.Time) time.Duration {
	h = strings.TrimSpace(h)
	if h == "" {
		return 0
	}
	if n, err := strconv.ParseFloat(h, 64); err == nil {
		if math.IsNaN(n) || n < 0 {
			return 0
		}
		if n > 86400 {
			n = 86400
		}
		return time.Duration(n * float64(time.Second))
	}
	if t, err := http.ParseTime(h); err == nil {
		if d := t.Sub(now); d > 0 {
			if d > 24*time.Hour {
				d = 24 * time.Hour
			}
			return d
		}
	}
	return 0
}

func (c *client) jitter(attempt int) time.Duration {
	max := c.opt.BaseBackoff << uint(attempt)
	if max > 10*time.Second || max <= 0 {
		max = 10 * time.Second
	}
	var b [8]byte
	c.rndMu.Lock()
	_, _ = rand.Read(b[:])
	c.rndMu.Unlock()
	return time.Duration(binary.BigEndian.Uint64(b[:]) % uint64(max+1)) // #nosec G115 -- modulus is max+1 where max is a non-negative duration bound, result fits int64
}

// do executes a request with SSRF checks, auth, retries (with jitter),
// circuit breaking and a bounded body read. 5xx/429/network failures surface as
// errors; other statuses are returned for the adapter to classify.
func (c *client) do(ctx context.Context, r request) (*response, error) {
	u, err := url.Parse(r.url)
	if err != nil {
		return nil, newErr(ErrInvalid, c.provider, r.op, "bad url")
	}
	if err := validateURL(u, c.allow, c.opt.allowPrivate); err != nil {
		return nil, withOp(err, c.provider, r.op)
	}
	unauthRetried := false
	var lastErr error
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, withOp(&Error{Kind: ErrTransient, Msg: "context: " + err.Error()}, c.provider, r.op)
		}
		if !c.br.allow() {
			return nil, newErr(ErrTransient, c.provider, r.op, "circuit open")
		}
		resp, err := c.once(ctx, r)
		switch {
		case err == nil && resp.status == http.StatusUnauthorized && c.onUnauthorized != nil && !unauthRetried && !r.noAuth:
			unauthRetried = true
			c.onUnauthorized()
			c.br.success()
			attempt--
			continue
		case err == nil && resp.status != 429 && resp.status < 500:
			c.br.success()
			return resp, nil
		case err == nil && resp.status == 429:
			ra := parseRetryAfter(resp.header.Get("Retry-After"), c.opt.Now())
			lastErr = &Error{Kind: ErrRateLimited, Provider: c.provider, Op: r.op, HTTPStatus: 429, RetryAfter: ra, Msg: c.snippet(resp.body)}
			if ra > c.opt.MaxRetryAfter || attempt >= c.opt.MaxRetries {
				return nil, lastErr
			}
			if serr := c.opt.sleep(ctx, ra+c.jitter(0)/4); serr != nil {
				return nil, withOp(&Error{Kind: ErrTransient, Msg: "context: " + serr.Error()}, c.provider, r.op)
			}
			continue
		case err == nil: // 5xx
			c.br.failure()
			lastErr = &Error{Kind: ErrTransient, Provider: c.provider, Op: r.op, HTTPStatus: resp.status, Msg: c.snippet(resp.body)}
			if resp.status == http.StatusNotImplemented {
				return nil, &Error{Kind: ErrUnsupported, Provider: c.provider, Op: r.op, HTTPStatus: 501}
			}
		default:
			var e *Error
			if errors.As(err, &e) { // already normalized (blocked, invalid, auth/token errors)
				return nil, withOp(err, c.provider, r.op)
			}
			if ctx.Err() != nil {
				return nil, withOp(&Error{Kind: ErrTransient, Msg: "context: " + ctx.Err().Error()}, c.provider, r.op)
			}
			c.br.failure()
			lastErr = &Error{Kind: ErrTransient, Provider: c.provider, Op: r.op, Msg: c.redactErr(err)}
		}
		if attempt >= c.opt.MaxRetries {
			return nil, lastErr
		}
		if serr := c.opt.sleep(ctx, c.jitter(attempt)); serr != nil {
			return nil, withOp(&Error{Kind: ErrTransient, Msg: "context: " + serr.Error()}, c.provider, r.op)
		}
	}
}

func (c *client) once(ctx context.Context, r request) (*response, error) {
	cctx, cancel := context.WithTimeout(ctx, c.opt.Timeout)
	defer cancel()
	var body io.Reader
	if r.body != nil {
		body = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(cctx, r.method, r.url, body)
	if err != nil {
		return nil, newErr(ErrInvalid, c.provider, r.op, "bad request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "cray-people-provisioner/1")
	for k, v := range r.headers {
		req.Header.Set(k, v)
	}
	if !r.noAuth && c.auth != nil {
		n, v, aerr := c.auth(cctx)
		if aerr != nil {
			return nil, aerr
		}
		if n != "" {
			req.Header.Set(n, v)
		}
	}
	res, err := c.hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			var pe *Error
			if errors.As(ue.Err, &pe) {
				return nil, pe
			}
		}
		return nil, err
	}
	defer res.Body.Close()
	limit := c.opt.MaxResponseBytes
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, newErr(ErrInvalid, c.provider, r.op, "response body exceeds size limit")
	}
	return &response{status: res.StatusCode, header: res.Header, body: data}, nil
}

func (c *client) redactErr(err error) string {
	s := err.Error()
	return redactWith(s, c.secretList())
}

func (c *client) snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return redactWith(s, c.secretList())
}

func (c *client) secretList() []string {
	c.secMu.RLock()
	defer c.secMu.RUnlock()
	return append([]string(nil), c.secrets...)
}

func (c *client) addSecret(v string) {
	c.secMu.Lock()
	c.secrets = appendUnique(c.secrets, v)
	c.secMu.Unlock()
}

// classify maps a non-2xx status to the taxonomy.
func (c *client) classify(op string, r *response) error {
	if r.ok() {
		return nil
	}
	kind := ErrInvalid
	switch {
	case r.status == 401 || r.status == 403:
		kind = ErrAuth
	case r.status == 404 || r.status == 410:
		kind = ErrNotFound
	case r.status == 409:
		kind = ErrConflict
	case r.status == 429:
		kind = ErrRateLimited
	case r.status == 405 || r.status == 501:
		kind = ErrUnsupported
	case r.status >= 500:
		kind = ErrTransient
	}
	return &Error{Kind: kind, Provider: c.provider, Op: op, HTTPStatus: r.status, Msg: c.snippet(r.body)}
}

// jsonReq builds a JSON request.
func jsonReq(op, method, u string, in any) (request, error) {
	r := request{op: op, method: method, url: u, headers: map[string]string{}}
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return r, newErr(ErrInvalid, "", op, "cannot encode request")
		}
		r.body = b
		r.headers["Content-Type"] = "application/json"
	}
	return r, nil
}

// call performs a JSON request, classifies errors and decodes into out.
func (c *client) call(ctx context.Context, op, method, u string, in, out any) (*response, error) {
	r, err := jsonReq(op, method, u, in)
	if err != nil {
		return nil, err
	}
	return c.callReq(ctx, r, out)
}

func (c *client) callReq(ctx context.Context, r request, out any) (*response, error) {
	resp, err := c.do(ctx, r)
	if err != nil {
		return nil, err
	}
	if err := c.classify(r.op, resp); err != nil {
		return resp, err
	}
	if out != nil {
		if err := resp.decode(out); err != nil {
			return resp, withOp(err, c.provider, r.op)
		}
	}
	return resp, nil
}

// tokenSource caches OAuth access tokens.
type tokenSource struct {
	mu      sync.Mutex
	tok     string
	expires time.Time
	now     func() time.Time
	fetch   func(ctx context.Context) (token string, ttl time.Duration, err error)
}

func (t *tokenSource) token(ctx context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tok != "" && t.now().Before(t.expires.Add(-30*time.Second)) {
		return t.tok, nil
	}
	tok, ttl, err := t.fetch(ctx)
	if err != nil {
		return "", err
	}
	if ttl <= 0 {
		ttl = 55 * time.Minute
	}
	t.tok, t.expires = tok, t.now().Add(ttl)
	return tok, nil
}

func (t *tokenSource) invalidate() {
	t.mu.Lock()
	t.tok = ""
	t.mu.Unlock()
}

func (c *client) useTokens(ts *tokenSource, header func(tok string) (string, string)) {
	c.auth = func(ctx context.Context) (string, string, error) {
		tok, err := ts.token(ctx)
		if err != nil {
			return "", "", err
		}
		n, v := header(tok)
		return n, v, nil
	}
	c.onUnauthorized = ts.invalidate
}

func esc(s string) string { return url.PathEscape(s) }

func requireSecret(provider string, m map[string]string, keys ...string) error {
	for _, k := range keys {
		if strings.TrimSpace(m[k]) == "" {
			return newErr(ErrAuth, provider, "config", "missing secret "+k)
		}
	}
	return nil
}
