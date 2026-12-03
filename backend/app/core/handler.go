package core

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
)

// NewHandler wraps the router (Goravel's ServeHTTP) with the platform HTTP layer:
// panic recovery, request id and per-request state, access log, security headers,
// CORS allowlist, per-IP rate limit, body size limits, gzip, /healthz and /readyz.
// cmd and tests both use it so they exercise the same stack.
func NewHandler(next http.Handler, cfg *Config) http.Handler {
	cors := newCORS(cfg)
	uploadLimit := int64(EnvInt("UPLOAD_LIMIT_MB", 25)) << 20
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r, st := withRequestState(r, r.Context())
		st.IP = ClientIP(r, cfg.TrustedHops)
		ctx, cancel := context.WithTimeout(r.Context(), cfg.RequestTimeout)
		defer cancel()
		r = r.WithContext(ctx)
		st.tx.base = ctx

		rw := &respWriter{ResponseWriter: w, gzipMin: cfg.GzipMinBytes, gzipOK: strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && r.Method != http.MethodHead}
		if !cfg.IsProd() {
			rw.queryCount = st.tx.queries.Load
		}
		rw.Header().Set("X-Request-ID", st.RequestID)
		setSecurityHeaders(rw.Header(), cfg)

		defer func() {
			if rec := recover(); rec != nil {
				Log().Error("panic", "request_id", st.RequestID, "panic", fmt.Sprint(rec), "stack", string(debug.Stack()))
				_ = st.closeTx(false)
				if !rw.wrote {
					writeErrorHTTP(rw, st.RequestID, ErrInternal(fmt.Errorf("panic: %v", rec)))
				}
			}
			rw.finish()
			_ = st.closeTx(rw.status > 0 && rw.status < 400) // anything left open
			accessLog(st, r, rw)
		}()

		switch r.URL.Path {
		case "/healthz":
			rw.Header().Set("Content-Type", "application/json")
			_, _ = rw.Write([]byte(`{"status":"ok"}`))
			return
		case "/readyz":
			serveReady(rw, r)
			return
		}

		if !cors.apply(rw, r) {
			return // preflight answered or rejected
		}

		if r.Method == http.MethodOptions {
			// No route handles OPTIONS: answer without hitting the router.
			rw.WriteHeader(http.StatusNoContent)
			return
		}

		if cfg.RateLimitIP > 0 {
			if err := CheckRate(ctx, "ip:"+st.IP, cfg.RateLimitIP, time.Minute); err != nil {
				writeErrorHTTP(rw, st.RequestID, err)
				return
			}
		}

		limit := cfg.BodyLimitBytes
		if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
			limit = uploadLimit
		}
		if r.ContentLength > limit {
			rw.Header().Set("Connection", "close")
			writeErrorHTTP(rw, st.RequestID, ErrPayloadTooLarge())
			return
		}
		if r.Body != nil && r.Body != http.NoBody {
			r.Body = http.MaxBytesReader(rw, r.Body, limit)
		}
		next.ServeHTTP(rw, r)
	})
}

func serveReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	status := http.StatusOK
	body := map[string]string{"status": "ready"}
	if p := Pool(); p == nil || p.PingContext(ctx) != nil {
		status, body = http.StatusServiceUnavailable, map[string]string{"status": "not_ready"}
	} else if n, err := PendingMigrations(ctx); err != nil || n > 0 {
		status, body = http.StatusServiceUnavailable, map[string]string{"status": "not_ready"}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func accessLog(st *ReqState, r *http.Request, rw *respWriter) {
	attrs := []any{"request_id", st.RequestID, "method", r.Method, "path", r.URL.Path, "status", rw.status,
		"bytes", rw.bytes, "ms", time.Since(st.Started).Milliseconds(), "ip", st.IP}
	if st.TenantID.String() != zeroUUID {
		attrs = append(attrs, "tenant_id", st.TenantID.String())
	}
	if st.Principal != nil {
		attrs = append(attrs, "user_id", st.Principal.UserID.String())
	}
	if st.Platform != nil {
		attrs = append(attrs, "platform_admin_id", st.Platform.AdminID.String())
	}
	lvl := Log().Info
	if rw.status >= 500 {
		lvl = Log().Error
	}
	if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
		return
	}
	lvl("http", attrs...)
}

// ClientIP returns the client address. X-Forwarded-For is trusted only when
// TRUSTED_PROXY_HOPS > 0, and then only the entry that many hops from the right
// (so a client-supplied prefix cannot spoof the address used for rate limiting).
func ClientIP(r *http.Request, hops int) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if hops > 0 {
		var parts []string
		for _, h := range r.Header.Values("X-Forwarded-For") {
			for _, p := range strings.Split(h, ",") {
				if p = strings.TrimSpace(p); p != "" {
					parts = append(parts, p)
				}
			}
		}
		if len(parts) >= hops {
			if ip := net.ParseIP(parts[len(parts)-hops]); ip != nil {
				return ip.String()
			}
		}
	}
	return host
}

func setSecurityHeaders(h http.Header, cfg *Config) {
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=()")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-site")
	h.Set("Cache-Control", "no-store")
	h.Set("Pragma", "no-cache")
	if cfg.CookieSecure || cfg.IsProd() {
		h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
	}
}

// ---- CORS ----

type corsPolicy struct{ allowed map[string]bool }

func newCORS(cfg *Config) *corsPolicy {
	p := &corsPolicy{allowed: map[string]bool{}}
	for _, o := range cfg.CORSOrigins {
		if o != "*" {
			p.allowed[strings.TrimRight(strings.ToLower(o), "/")] = true
		}
	}
	return p
}

// OriginAllowed reports whether origin is on the CORS allowlist.
func OriginAllowed(origin string) bool {
	cfg := AppConfig()
	if cfg == nil {
		return false
	}
	for _, o := range cfg.CORSOrigins {
		if strings.EqualFold(strings.TrimRight(o, "/"), strings.TrimRight(origin, "/")) && o != "*" {
			return true
		}
	}
	return false
}

// apply sets CORS headers; it returns false when it has already written the response.
func (p *corsPolicy) apply(w http.ResponseWriter, r *http.Request) bool {
	origin := strings.ToLower(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	h := w.Header()
	h.Add("Vary", "Origin")
	allowed := p.allowed[strings.TrimRight(origin, "/")]
	preflight := r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != ""
	if !allowed {
		if preflight {
			writeErrorHTTP(w, w.Header().Get("X-Request-ID"), ErrForbidden("Origin not allowed"))
			return false
		}
		return true // no CORS headers: the browser blocks the response
	}
	h.Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
	h.Set("Access-Control-Allow-Credentials", "true")
	h.Set("Access-Control-Expose-Headers", "X-Request-ID, Retry-After, Idempotent-Replayed")
	if preflight {
		h.Add("Vary", "Access-Control-Request-Method")
		h.Add("Vary", "Access-Control-Request-Headers")
		h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-CSRF-Token, Idempotency-Key, X-Tenant, X-Request-ID")
		h.Set("Access-Control-Max-Age", "600")
		w.WriteHeader(http.StatusNoContent)
		return false
	}
	return true
}

// ---- response writer: status capture + gzip ----

var gzPool = sync.Pool{New: func() any { w, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed); return w }}

type respWriter struct {
	http.ResponseWriter
	status     int
	bytes      int
	wrote      bool
	gz         *gzip.Writer
	gzipOK     bool
	gzipMin    int
	decided    bool
	queryCount func() int64 // non-nil outside production: emits X-DB-Query-Count
}

func (w *respWriter) WriteHeader(code int) {
	if w.wrote {
		return
	}
	w.status = code
	w.wrote = true
	if code == http.StatusNoContent || code == http.StatusNotModified || code < 200 {
		w.decided = true
		w.ResponseWriter.WriteHeader(code)
	}
	// Otherwise the real WriteHeader is deferred until the first Write decides on gzip.
}

func compressible(ct string) bool {
	ct = strings.ToLower(ct)
	return strings.HasPrefix(ct, "application/json") || strings.HasPrefix(ct, "text/") || strings.Contains(ct, "csv") ||
		strings.Contains(ct, "xml") || strings.Contains(ct, "svg") || strings.Contains(ct, "javascript")
}

func (w *respWriter) decide(first int) {
	if w.decided {
		return
	}
	w.decided = true
	if !w.wrote {
		w.wrote = true
		w.status = http.StatusOK
	}
	h := w.Header()
	if w.queryCount != nil {
		h.Set("X-DB-Query-Count", strconv.FormatInt(w.queryCount(), 10))
	}
	if w.gzipOK && first >= w.gzipMin && h.Get("Content-Encoding") == "" && h.Get("Content-Range") == "" && compressible(h.Get("Content-Type")) {
		h.Set("Content-Encoding", "gzip")
		h.Add("Vary", "Accept-Encoding")
		h.Del("Content-Length")
		gz := gzPool.Get().(*gzip.Writer)
		gz.Reset(w.ResponseWriter)
		w.gz = gz
	} else if w.gzipOK {
		h.Add("Vary", "Accept-Encoding")
	}
	w.ResponseWriter.WriteHeader(w.status)
}

func (w *respWriter) Write(p []byte) (int, error) {
	w.decide(len(p))
	w.bytes += len(p)
	if w.gz != nil {
		return w.gz.Write(p)
	}
	return w.ResponseWriter.Write(p)
}

func (w *respWriter) finish() {
	if !w.decided && w.wrote {
		w.decide(0)
	}
	if w.gz != nil {
		_ = w.gz.Close()
		gzPool.Put(w.gz)
		w.gz = nil
	}
}

// Flush implements http.Flusher.
func (w *respWriter) Flush() {
	w.decide(1 << 30)
	if w.gz != nil {
		_ = w.gz.Flush()
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack implements http.Hijacker when the underlying writer does.
func (w *respWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := w.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, errors.New("hijack not supported")
}

// Unwrap exposes the underlying writer to http.ResponseController.
func (w *respWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

var _ = strconv.Itoa
