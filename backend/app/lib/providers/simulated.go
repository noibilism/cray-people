package providers

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"
)

// SimConfig configures deterministic failure injection for the simulator.
type SimConfig struct {
	Provider       string
	RateLimitEvery int           // every Nth call fails with ErrRateLimited (0 = never)
	FlakyEvery     int           // every Nth call fails with ErrTransient (0 = never)
	AuthFail       bool          // every call fails with ErrAuth
	RetryAfter     time.Duration // default 30s for injected rate limits
}

// SimUser is the simulator's view of an account.
type SimUser struct {
	ExternalID string
	Email      string
	Suspended  bool
	Deleted    bool
	Groups     []string
}

// Simulated is an in-memory, deterministic provider used in dev and E2E tests.
type Simulated struct {
	cfg    SimConfig
	caps   Capabilities
	manual *ManualTaskProvider

	mu      sync.Mutex
	calls   int
	queue   []error
	users   map[string]*SimUser // lower email
	groups  map[string]GroupRef
	members map[string]map[string]bool // group id -> email set
}

// NewSimulated returns a simulated provider for any provider name.
func NewSimulated(cfg SimConfig) *Simulated {
	if cfg.RetryAfter <= 0 {
		cfg.RetryAfter = 30 * time.Second
	}
	s := &Simulated{cfg: cfg, users: map[string]*SimUser{}, groups: map[string]GroupRef{}, members: map[string]map[string]bool{}}
	s.caps = DefaultCapabilities[cfg.Provider]
	if def, ok := manualDefs[cfg.Provider]; ok {
		s.manual = NewManual(cfg.Provider, def[0], def[1])
	} else if !s.caps.API {
		s.caps = Full()
		if cfg.Provider == "zoho" {
			s.caps.Groups, s.caps.ListGroup = false, false
		}
	}
	for _, g := range []string{"all-staff", "engineering", "finance", "operations"} {
		s.groups[g] = GroupRef{ID: simID(cfg.Provider, "group:"+g, "g"), Name: g, Kind: "group"}
	}
	return s
}

func (s *Simulated) Name() string               { return s.cfg.Provider }
func (s *Simulated) Capabilities() Capabilities { return s.caps }

// SetAuthFail toggles credential failure.
func (s *Simulated) SetAuthFail(v bool) { s.mu.Lock(); s.cfg.AuthFail = v; s.mu.Unlock() }

// FailNext makes the next n calls fail with err.
func (s *Simulated) FailNext(n int, err error) {
	s.mu.Lock()
	for i := 0; i < n; i++ {
		s.queue = append(s.queue, err)
	}
	s.mu.Unlock()
}

// Calls reports how many provider calls were made.
func (s *Simulated) Calls() int { s.mu.Lock(); defer s.mu.Unlock(); return s.calls }

// Users returns a snapshot of accounts sorted by email.
func (s *Simulated) Users() []SimUser {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []SimUser
	for _, k := range sortedKeys(s.users) {
		u := *s.users[k]
		u.Groups = nil
		for _, gid := range sortedKeys(s.members) {
			if s.members[gid][k] {
				u.Groups = append(u.Groups, gid)
			}
		}
		out = append(out, u)
	}
	return out
}

// simID makes realistic, deterministic, provider-shaped identifiers.
func simID(provider, key, kind string) string {
	h := sha256.Sum256([]byte(provider + "|" + key))
	n := binary.BigEndian.Uint64(h[:8])
	switch provider {
	case "google":
		return fmt.Sprintf("1%020d", n)
	case "slack":
		const a = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
		b := []byte{'U'}
		if kind == "g" {
			b = []byte{'S'}
		}
		for i := 0; i < 10; i++ {
			b = append(b, a[h[8+i]%byte(len(a))])
		}
		return string(b)
	case "jira":
		return "5b" + hex.EncodeToString(h[:11]) // 24 hex chars like Atlassian account ids
	case "github":
		return fmt.Sprintf("%d", 1000000+n%90000000)
	case "gitlab":
		return fmt.Sprintf("%d", 1000+n%9000000)
	case "zoho":
		return fmt.Sprintf("%d", 2000000000000000000+int64(n%1000000000000000000))
	case "microsoft":
		return fmt.Sprintf("%x-%x-%x-%x-%x", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
	}
	return hex.EncodeToString(h[:12])
}

// gate applies failure injection; callers hold s.mu.
func (s *Simulated) gate(op string) error {
	s.calls++
	if s.cfg.AuthFail {
		return &Error{Kind: ErrAuth, Provider: s.cfg.Provider, Op: op, HTTPStatus: 401, Msg: "simulated auth failure"}
	}
	if len(s.queue) > 0 {
		err := s.queue[0]
		s.queue = s.queue[1:]
		return withOp(err, s.cfg.Provider, op)
	}
	if s.cfg.RateLimitEvery > 0 && s.calls%s.cfg.RateLimitEvery == 0 {
		return &Error{Kind: ErrRateLimited, Provider: s.cfg.Provider, Op: op, HTTPStatus: 429, RetryAfter: s.cfg.RetryAfter}
	}
	if s.cfg.FlakyEvery > 0 && s.calls%s.cfg.FlakyEvery == 0 {
		return &Error{Kind: ErrTransient, Provider: s.cfg.Provider, Op: op, HTTPStatus: 503, Msg: "simulated flaky upstream"}
	}
	return nil
}

func (s *Simulated) Test(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gate("test")
}

func lc(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

func (s *Simulated) do(op string, spec UserSpec, kind ActionKind, g *GroupRef, f func() (Result, error)) (Result, error) {
	if s.manual != nil {
		s.mu.Lock()
		s.calls++
		s.mu.Unlock()
		return Result{Status: StatusManual, ManualTask: s.manual.task(kind, spec, g).ManualTask}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.gate(op); err != nil {
		return Result{}, err
	}
	if err := spec.Validate(); err != nil {
		return Result{}, withOp(err, s.cfg.Provider, op)
	}
	return f()
}

func (s *Simulated) CreateUser(_ context.Context, u UserSpec) (Result, error) {
	return s.do("create", u, ActionCreate, nil, func() (Result, error) {
		k := lc(u.Email)
		if ex, ok := s.users[k]; ok && !ex.Deleted {
			return Result{ExternalID: ex.ExternalID, Status: StatusExists}, nil
		}
		s.users[k] = &SimUser{ExternalID: simID(s.cfg.Provider, k, "u"), Email: k, Suspended: true}
		return Result{ExternalID: s.users[k].ExternalID, Status: StatusCreated}, nil
	})
}

func (s *Simulated) existing(u UserSpec) (*SimUser, error) {
	ex, ok := s.users[lc(u.Email)]
	if !ok || ex.Deleted {
		return nil, newErr(ErrNotFound, s.cfg.Provider, "lookup", "user not found")
	}
	return ex, nil
}

func (s *Simulated) UpdateUser(_ context.Context, u UserSpec) (Result, error) {
	return s.do("update", u, ActionUpdate, nil, func() (Result, error) {
		ex, err := s.existing(u)
		if err != nil {
			return Result{}, err
		}
		return Result{ExternalID: ex.ExternalID, Status: StatusUpdated}, nil
	})
}

func (s *Simulated) setSuspended(op string, kind ActionKind, u UserSpec, v bool, st Status) (Result, error) {
	return s.do(op, u, kind, nil, func() (Result, error) {
		ex, err := s.existing(u)
		if err != nil {
			return Result{}, err
		}
		ex.Suspended = v
		return Result{ExternalID: ex.ExternalID, Status: st}, nil
	})
}

func (s *Simulated) SuspendUser(_ context.Context, u UserSpec) (Result, error) {
	return s.setSuspended("suspend", ActionSuspend, u, true, StatusSuspended)
}

func (s *Simulated) ActivateUser(_ context.Context, u UserSpec) (Result, error) {
	return s.setSuspended("activate", ActionActivate, u, false, StatusActive)
}

func (s *Simulated) DeleteUser(_ context.Context, u UserSpec) (Result, error) {
	return s.do("delete", u, ActionDelete, nil, func() (Result, error) {
		ex, err := s.existing(u)
		if err != nil {
			return Result{Status: StatusDeleted}, nil // idempotent
		}
		ex.Deleted = true
		for _, m := range s.members {
			delete(m, lc(u.Email))
		}
		return Result{ExternalID: ex.ExternalID, Status: StatusDeleted}, nil
	})
}

func (s *Simulated) AddToGroup(_ context.Context, u UserSpec, g GroupRef) (Result, error) {
	return s.do("add_group", u, ActionAddGroup, &g, func() (Result, error) {
		if g.ID == "" {
			return Result{}, newErr(ErrInvalid, s.cfg.Provider, "add_group", "group id required")
		}
		if !s.caps.Groups {
			return Result{}, newErr(ErrUnsupported, s.cfg.Provider, "add_group", "groups not supported")
		}
		if _, err := s.existing(u); err != nil {
			return Result{}, err
		}
		if s.members[g.ID] == nil {
			s.members[g.ID] = map[string]bool{}
		}
		if _, ok := s.groups[g.ID]; !ok {
			s.groups[g.ID] = g
		}
		s.members[g.ID][lc(u.Email)] = true
		return Result{ExternalID: g.ID, Status: StatusAdded}, nil
	})
}

func (s *Simulated) RemoveFromGroup(_ context.Context, u UserSpec, g GroupRef) (Result, error) {
	return s.do("remove_group", u, ActionRemoveGroup, &g, func() (Result, error) {
		if !s.caps.Groups {
			return Result{}, newErr(ErrUnsupported, s.cfg.Provider, "remove_group", "groups not supported")
		}
		delete(s.members[g.ID], lc(u.Email))
		return Result{ExternalID: g.ID, Status: StatusRemoved}, nil
	})
}

func (s *Simulated) ListGroups(context.Context) ([]GroupRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.manual != nil {
		return nil, nil
	}
	if err := s.gate("list_groups"); err != nil {
		return nil, err
	}
	if !s.caps.ListGroup {
		return nil, newErr(ErrUnsupported, s.cfg.Provider, "list_groups", "groups not supported")
	}
	out := make([]GroupRef, 0, len(s.groups))
	for _, k := range sortedKeys(s.groups) {
		out = append(out, s.groups[k])
	}
	return out, nil
}

// UserExists reports whether the simulated directory holds the user.
func (s *Simulated) UserExists(_ context.Context, email string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ex, ok := s.users[lc(email)]
	return ok && !ex.Deleted, nil
}

// simAbsent reports the deterministic "no such account" rule of the simulator: a local part that starts with
// "ghost" or "noaccount" never has an account, every other address has one. Accounts the simulator itself
// created or deleted take precedence.
func simAbsent(email string) bool {
	local := lc(email)
	if i := strings.IndexByte(local, '@'); i >= 0 {
		local = local[:i]
	}
	return strings.HasPrefix(local, "ghost") || strings.HasPrefix(local, "noaccount")
}

// FindAccount implements AccountLookup deterministically (see simAbsent). Manual apps have no directory.
func (s *Simulated) FindAccount(_ context.Context, email string) (string, bool, error) {
	if s.manual != nil {
		return "", false, newErr(ErrUnsupported, s.cfg.Provider, "find", "no directory lookup")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.gate("find"); err != nil {
		return "", false, err
	}
	if err := (UserSpec{Email: email}).Validate(); err != nil {
		return "", false, withOp(err, s.cfg.Provider, "find")
	}
	k := lc(email)
	if ex, ok := s.users[k]; ok {
		if ex.Deleted {
			return "", false, nil
		}
		return ex.ExternalID, true, nil
	}
	if simAbsent(k) {
		return "", false, nil
	}
	return simID(s.cfg.Provider, k, "u"), true, nil
}
