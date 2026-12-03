package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/google/uuid"
)

type stateKey struct{}

// ReqState is the mutable per-request (or per-job) security and transaction state.
// It is created by the HTTP entry layer (NewHandler) or by WithTx.
type ReqState struct {
	mu        sync.Mutex
	RequestID string
	TenantID  uuid.UUID
	Realm     string
	IP        string
	UserAgent string
	Method    string
	Path      string
	Started   time.Time

	// Authentication results (set by RequireAuth / platform auth).
	Principal     *Principal
	Platform      *PlatformPrincipal
	CookieAuthed  bool
	tx            *txState
	idem          *idemState
	auditMeta     map[string]any
	responseSent  bool
	statusWritten int
}

var reqIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{8,64}$`)

// NewRequestID returns a random 16 byte hex id.
func NewRequestID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newState(ctx context.Context) *ReqState {
	return &ReqState{RequestID: NewRequestID(), Started: time.Now(), Realm: RealmTenant}
}

func stateFrom(ctx context.Context) *ReqState {
	if ctx == nil {
		return nil
	}
	if st, ok := ctx.Value(stateKey{}).(*ReqState); ok {
		return st
	}
	return nil
}

// State returns the request state or nil.
func State(ctx context.Context) *ReqState { return stateFrom(ctx) }

// RequestIDFrom returns the request id of ctx ("" outside a request).
func RequestIDFrom(ctx context.Context) string {
	if st := stateFrom(ctx); st != nil {
		return st.RequestID
	}
	return ""
}

// setSecurity binds the tenant/realm/actor to the (not yet begun) transaction.
func (s *ReqState) setSecurity(tenant uuid.UUID, realm string, actor uuid.UUID, readOnly bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.TenantID = tenant
	s.Realm = realm
	if s.tx == nil {
		s.tx = &txState{base: context.Background()}
	}
	s.tx.mu.Lock()
	defer s.tx.mu.Unlock()
	if s.tx.begun {
		if s.tx.opts.TenantID != tenant || s.tx.opts.Realm != realm {
			return ErrNoTenantContext
		}
		return nil
	}
	s.tx.opts = TxOptions{TenantID: tenant, Realm: realm, ActorID: actor, ReadOnly: readOnly}
	return nil
}

// withRequestState installs a fresh state into r's context.
func withRequestState(r *http.Request, base context.Context) (*http.Request, *ReqState) {
	st := newState(base)
	st.Method = r.Method
	st.Path = r.URL.Path
	st.UserAgent = truncate(r.UserAgent(), 256)
	st.tx = &txState{base: r.Context()}
	if id := r.Header.Get("X-Request-ID"); reqIDRe.MatchString(id) {
		st.RequestID = id
	}
	ctx := context.WithValue(r.Context(), stateKey{}, st)
	return r.WithContext(ctx), st
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// TenantID returns the tenant of the current request context (uuid.Nil if none).
func TenantID(ctx context.Context) uuid.UUID {
	if st := stateFrom(ctx); st != nil {
		return st.TenantID
	}
	return uuid.Nil
}

// closeTx rolls back anything still open (called by the entry layer after the handler).
func (s *ReqState) closeTx(commit bool) error {
	if s.tx == nil {
		return nil
	}
	return s.tx.finish(commit)
}
