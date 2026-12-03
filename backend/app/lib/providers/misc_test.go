package providers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSimulatedAllProvidersLifecycle(t *testing.T) {
	ctx := context.Background()
	for _, name := range Names() {
		name := name
		t.Run(name, func(t *testing.T) {
			s := NewSimulated(SimConfig{Provider: name})
			if s.Name() != name {
				t.Fatal("name")
			}
			if err := s.Test(ctx); err != nil {
				t.Fatal(err)
			}
			if _, manual := manualDefs[name]; manual {
				r, err := s.CreateUser(ctx, testUser)
				if err != nil || r.Status != StatusManual || r.ManualTask == nil || !strings.Contains(r.ManualTask.Instructions, "Where:") {
					t.Fatalf("%+v %v", r, err)
				}
				if r, _ := s.AddToGroup(ctx, testUser, GroupRef{ID: "x"}); r.ManualTask == nil {
					t.Fatal("manual add")
				}
				if gs, err := s.ListGroups(ctx); err != nil || gs != nil {
					t.Fatal(gs, err)
				}
				return
			}
			r1, err := s.CreateUser(ctx, testUser)
			if err != nil || r1.Status != StatusCreated || r1.ExternalID == "" {
				t.Fatalf("%+v %v", r1, err)
			}
			r2, err := s.CreateUser(ctx, testUser)
			if err != nil || r2.Status != StatusExists || r2.ExternalID != r1.ExternalID {
				t.Fatalf("idempotent create: %+v %v", r2, err)
			}
			// deterministic across instances
			r3, _ := NewSimulated(SimConfig{Provider: name}).CreateUser(ctx, testUser)
			if r3.ExternalID != r1.ExternalID {
				t.Fatalf("ids must be deterministic: %s vs %s", r3.ExternalID, r1.ExternalID)
			}
			if us := s.Users(); len(us) != 1 || !us[0].Suspended {
				t.Fatalf("created suspended: %+v", us)
			}
			if r, err := s.ActivateUser(ctx, testUser); err != nil || r.Status != StatusActive {
				t.Fatal(r, err)
			}
			if us := s.Users(); us[0].Suspended {
				t.Fatal("should be active")
			}
			if _, err := s.UpdateUser(ctx, testUser); err != nil {
				t.Fatal(err)
			}
			if s.Capabilities().Groups {
				gs, err := s.ListGroups(ctx)
				if err != nil || len(gs) < 4 {
					t.Fatal(gs, err)
				}
				for i := 0; i < 2; i++ {
					if _, err := s.AddToGroup(ctx, testUser, gs[0]); err != nil {
						t.Fatal(err)
					}
				}
				if us := s.Users(); len(us[0].Groups) != 1 {
					t.Fatalf("%+v", us)
				}
				if _, err := s.AddToGroup(ctx, testUser, GroupRef{ID: "brand-new"}); err != nil {
					t.Fatal(err)
				}
				if _, err := s.AddToGroup(ctx, testUser, GroupRef{}); !errors.Is(err, ErrInvalid) {
					t.Fatal(err)
				}
				if _, err := s.RemoveFromGroup(ctx, testUser, gs[0]); err != nil {
					t.Fatal(err)
				}
				if _, err := s.AddToGroup(ctx, UserSpec{Email: "ghost@acme.com"}, gs[0]); !errors.Is(err, ErrNotFound) {
					t.Fatal(err)
				}
			} else {
				if _, err := s.AddToGroup(ctx, testUser, GroupRef{ID: "x"}); !errors.Is(err, ErrUnsupported) {
					t.Fatal(err)
				}
				if _, err := s.RemoveFromGroup(ctx, testUser, GroupRef{ID: "x"}); !errors.Is(err, ErrUnsupported) {
					t.Fatal(err)
				}
				if _, err := s.ListGroups(ctx); !errors.Is(err, ErrUnsupported) {
					t.Fatal(err)
				}
			}
			if r, err := s.SuspendUser(ctx, testUser); err != nil || r.Status != StatusSuspended {
				t.Fatal(r, err)
			}
			for i := 0; i < 2; i++ {
				if r, err := s.DeleteUser(ctx, testUser); err != nil || r.Status != StatusDeleted {
					t.Fatal(r, err)
				}
			}
			if _, err := s.SuspendUser(ctx, testUser); !errors.Is(err, ErrNotFound) {
				t.Fatal(err)
			}
			// recreate after delete yields a fresh account with the same deterministic id
			if r, err := s.CreateUser(ctx, testUser); err != nil || r.Status != StatusCreated {
				t.Fatal(r, err)
			}
			if _, err := s.CreateUser(ctx, UserSpec{Email: "bad"}); !errors.Is(err, ErrInvalid) {
				t.Fatal(err)
			}
			if s.Calls() == 0 {
				t.Fatal("calls")
			}
		})
	}
}

func TestSimulatedIDShapes(t *testing.T) {
	check := func(prov string, ok func(string) bool) {
		id := simID(prov, "a@b.com", "u")
		if !ok(id) {
			t.Errorf("%s id %q has wrong shape", prov, id)
		}
	}
	check("google", func(s string) bool { return len(s) == 21 && s[0] == '1' })
	check("slack", func(s string) bool { return len(s) == 11 && s[0] == 'U' })
	check("jira", func(s string) bool { return len(s) == 24 && strings.HasPrefix(s, "5b") })
	check("github", func(s string) bool { return len(s) >= 7 })
	check("gitlab", func(s string) bool { return len(s) >= 4 })
	check("zoho", func(s string) bool { return len(s) == 19 })
	check("microsoft", func(s string) bool { return guidRE.MatchString(s) })
	check("other", func(s string) bool { return len(s) == 24 })
	if simID("slack", "g", "g")[0] != 'S' {
		t.Fatal("slack group id prefix")
	}
}

func TestSimulatedFailureInjection(t *testing.T) {
	ctx := context.Background()
	s := NewSimulated(SimConfig{Provider: "slack", RateLimitEvery: 3, RetryAfter: 7 * time.Second})
	var rl int
	for i := 0; i < 9; i++ {
		_, err := s.CreateUser(ctx, UserSpec{Email: "u" + string(rune('a'+i)) + "@acme.com"})
		if errors.Is(err, ErrRateLimited) {
			rl++
			if d, ok := RetryAfter(err); !ok || d != 7*time.Second {
				t.Fatal(d, ok)
			}
		}
	}
	if rl != 3 {
		t.Fatalf("rate limited %d times", rl)
	}
	f := NewSimulated(SimConfig{Provider: "github", FlakyEvery: 2})
	if err := f.Test(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.Test(ctx); !errors.Is(err, ErrTransient) || !IsRetryable(err) {
		t.Fatal(err)
	}
	a := NewSimulated(SimConfig{Provider: "google", AuthFail: true})
	if err := a.Test(ctx); !errors.Is(err, ErrAuth) {
		t.Fatal(err)
	}
	a.SetAuthFail(false)
	if err := a.Test(ctx); err != nil {
		t.Fatal(err)
	}
	a.FailNext(2, ErrConflict)
	if _, err := a.CreateUser(ctx, testUser); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := a.CreateUser(ctx, testUser); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if r, err := a.CreateUser(ctx, testUser); err != nil || r.Status != StatusCreated {
		t.Fatal(r, err)
	}
	if IsRetryable(ErrAuth) {
		t.Fatal("auth not retryable")
	}
	if _, ok := RetryAfter(ErrAuth); ok {
		t.Fatal("not rate limit")
	}
}

func TestExecuteConvertsUnsupportedToManualTask(t *testing.T) {
	ctx := context.Background()
	z := NewSimulated(SimConfig{Provider: "zoho"})
	_, _ = z.CreateUser(ctx, testUser)
	// zoho cannot do groups: capability check yields a manual task without calling the provider
	r, err := Execute(ctx, z, Action{Kind: ActionAddGroup, User: testUser, Group: &GroupRef{ID: "x"}})
	if err != nil || r.Status != StatusManual || r.ManualTask == nil {
		t.Fatalf("%+v %v", r, err)
	}
	// provider that claims support but returns ErrUnsupported at runtime
	g := NewSimulated(SimConfig{Provider: "github"})
	g.FailNext(1, newErr(ErrUnsupported, "github", "x", "no login"))
	r, err = Execute(ctx, g, Action{Kind: ActionSuspend, User: testUser})
	if err != nil || r.Status != StatusManual {
		t.Fatalf("%+v %v", r, err)
	}
	// manual flagged action
	r, _ = Execute(ctx, g, Action{Kind: ActionCreate, User: testUser, Manual: true})
	if r.Status != StatusManual {
		t.Fatal(r)
	}
	// every kind dispatches
	s := NewSimulated(SimConfig{Provider: "google"})
	for _, k := range []ActionKind{ActionCreate, ActionUpdate, ActionActivate, ActionAddGroup, ActionRemoveGroup, ActionSuspend, ActionDelete} {
		if _, err := Execute(ctx, s, Action{Kind: k, User: testUser, Group: &GroupRef{ID: "g"}}); err != nil {
			t.Fatalf("%s: %v", k, err)
		}
	}
	if _, err := Execute(ctx, s, Action{Kind: ActionAddGroup, User: testUser}); err == nil {
		t.Fatal("group missing id must fail")
	}
	// other errors pass through
	s.FailNext(1, ErrTransient)
	if _, err := Execute(ctx, s, Action{Kind: ActionCreate, User: testUser}); !errors.Is(err, ErrTransient) {
		t.Fatal(err)
	}
	if _, err := Execute(ctx, &stubUnknown{s}, Action{Kind: "weird", User: testUser}); err == nil {
		// unknown kinds are unsupported by capability, so they become manual tasks
		t.Log("unknown kind handled as manual")
	}
}

type stubUnknown struct{ *Simulated }

func TestManualProviderDirect(t *testing.T) {
	ctx := context.Background()
	m := NewManual("zoom", "Zoom", "")
	if m.Capabilities().API || m.Test(ctx) != nil || m.Name() != "zoom" {
		t.Fatal("meta")
	}
	for _, f := range []func() (Result, error){
		func() (Result, error) { return m.CreateUser(ctx, testUser) },
		func() (Result, error) { return m.UpdateUser(ctx, testUser) },
		func() (Result, error) { return m.SuspendUser(ctx, testUser) },
		func() (Result, error) { return m.ActivateUser(ctx, testUser) },
		func() (Result, error) { return m.DeleteUser(ctx, testUser) },
		func() (Result, error) { return m.AddToGroup(ctx, testUser, GroupRef{ID: "g"}) },
		func() (Result, error) { return m.RemoveFromGroup(ctx, testUser, GroupRef{ID: "g"}) },
	} {
		r, err := f()
		if err != nil || r.Status != StatusManual || r.ManualTask == nil || r.ManualTask.Email != testUser.Email || !strings.Contains(r.ManualTask.Instructions, "Zoom admin console") {
			t.Fatalf("%+v %v", r, err)
		}
	}
}

// ---- webhooks ----

func TestVerifySlack(t *testing.T) {
	now := time.Unix(1700000000, 0)
	body := []byte(`token=x&team_id=T1`)
	ts := "1700000000"
	sig := "v0=" + hmacHex("shh", []byte("v0:"+ts+":"), body)
	if err := VerifySlack("shh", ts, sig, body, now, 0); err != nil {
		t.Fatal(err)
	}
	if err := VerifySlack("shh", ts, strings.ToUpper(sig[:3])+sig[3:], body, now, 0); err != nil {
		t.Fatalf("hex case-insensitive: %v", err)
	}
	cases := []struct {
		name string
		f    func() error
		want error
	}{
		{"tampered body", func() error { return VerifySlack("shh", ts, sig, []byte("tampered"), now, 0) }, ErrBadSignature},
		{"wrong secret", func() error { return VerifySlack("other", ts, sig, body, now, 0) }, ErrBadSignature},
		{"stale", func() error { return VerifySlack("shh", ts, sig, body, now.Add(6*time.Minute), 0) }, ErrStaleTimestamp},
		{"future", func() error { return VerifySlack("shh", ts, sig, body, now.Add(-6*time.Minute), 0) }, ErrStaleTimestamp},
		{"custom tolerance", func() error { return VerifySlack("shh", ts, sig, body, now.Add(30*time.Second), time.Second) }, ErrStaleTimestamp},
		{"bad ts", func() error { return VerifySlack("shh", "abc", sig, body, now, 0) }, ErrMissingHeader},
		{"no sig", func() error { return VerifySlack("shh", ts, "", body, now, 0) }, ErrMissingHeader},
		{"no secret", func() error { return VerifySlack("", ts, sig, body, now, 0) }, ErrMissingHeader},
		{"truncated sig", func() error { return VerifySlack("shh", ts, sig[:20], body, now, 0) }, ErrBadSignature},
	}
	for _, c := range cases {
		if err := c.f(); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestVerifyGitHub(t *testing.T) {
	body := []byte(`{"action":"opened"}`)
	sig := "sha256=" + hmacHex("s3cret", body)
	if err := VerifyGitHub("s3cret", sig, body); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"wrong secret": VerifyGitHub("nope", sig, body),
		"tampered":     VerifyGitHub("s3cret", sig, []byte(`{"action":"closed"}`)),
		"no prefix":    VerifyGitHub("s3cret", strings.TrimPrefix(sig, "sha256="), body),
		"sha1 header":  VerifyGitHub("s3cret", "sha1=abcd", body),
	} {
		if !errors.Is(err, ErrBadSignature) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !errors.Is(VerifyGitHub("", sig, body), ErrMissingHeader) || !errors.Is(VerifyGitHub("s", "", body), ErrMissingHeader) {
		t.Fatal("missing")
	}
}

func TestVerifyGenericHMAC(t *testing.T) {
	now := time.Unix(1700000000, 0)
	body := []byte(`{"event":"user.created"}`)
	ts := "1700000000"
	sig := SignHMAC("k", body, ts)
	for _, s := range []string{sig, "sha256=" + sig, "v1=" + sig, "v1=deadbeef," + sig, "v1=deadbeef v1=" + sig} {
		if err := VerifyHMAC("k", body, ts, s, now, time.Minute); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	if !errors.Is(VerifyHMAC("k", body, ts, "v1=deadbeef", now, 0), ErrBadSignature) {
		t.Fatal("bad")
	}
	if !errors.Is(VerifyHMAC("k", body, ts, sig, now.Add(time.Hour), time.Minute), ErrStaleTimestamp) {
		t.Fatal("stale")
	}
	if !errors.Is(VerifyHMAC("k", body, "1700000001", sig, now, time.Minute), ErrBadSignature) {
		t.Fatal("timestamp is part of the signed payload")
	}
	if !errors.Is(VerifyHMAC("", body, ts, sig, now, 0), ErrMissingHeader) {
		t.Fatal("missing")
	}
}

func FuzzWebhookVerify(f *testing.F) {
	f.Add("v0=abcd", "1700000000", []byte("body"))
	f.Add("", "", []byte(nil))
	f.Add("sha256=zz", "-1", []byte("{}"))
	f.Fuzz(func(t *testing.T, sig, ts string, body []byte) {
		now := time.Unix(1700000000, 0)
		// random input must essentially never verify, and must never panic.
		if VerifySlack("secret", ts, sig, body, now, 0) == nil {
			if sig != "v0="+hmacHex("secret", []byte("v0:"+ts+":"), body) && !strings.EqualFold(sig, "v0="+hmacHex("secret", []byte("v0:"+ts+":"), body)) {
				t.Fatalf("accepted forged signature %q", sig)
			}
		}
		_ = VerifyGitHub("secret", sig, body)
		_ = VerifyHMAC("secret", body, ts, sig, now, time.Minute)
	})
}

// ---- registry ----

func TestRegistry(t *testing.T) {
	r := NewRegistry(Config{})
	for _, n := range Names() {
		p, err := r.Get(n)
		if err != nil {
			t.Fatal(n, err)
		}
		if _, ok := p.(*Simulated); !ok && manualDefs[n][0] == "" {
			t.Fatalf("%s should default to simulated, got %T", n, p)
		}
		p2, _ := r.Get(n)
		if p != p2 {
			t.Fatal("cached")
		}
	}
	if _, err := r.Get("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	caps := r.Capabilities()
	if !caps["google"].API || caps["notion"].API || len(caps) != len(Names()) {
		t.Fatalf("%v", caps)
	}
	// manual providers are manual even when live is requested
	live := NewRegistry(Config{Providers: map[string]ProviderConfig{"notion": {Live: true}}})
	p, _ := live.Get("notion")
	if _, ok := p.(*ManualTaskProvider); !ok {
		t.Fatalf("%T", p)
	}
	// sim config flows through
	sr := NewRegistry(Config{Providers: map[string]ProviderConfig{"slack": {Sim: SimConfig{AuthFail: true}}}})
	sp, _ := sr.Get("slack")
	if err := sp.Test(context.Background()); !errors.Is(err, ErrAuth) {
		t.Fatal(err)
	}
}

func TestRegistryLiveConstruction(t *testing.T) {
	cfg := Config{Providers: map[string]ProviderConfig{
		"google":    {Live: true, Settings: map[string]string{"admin_email": "a@b.com"}, Secrets: map[string]string{"service_account_json": saJSON(t)}},
		"slack":     {Live: true, Secrets: map[string]string{"token": "xoxp-aaaaaaa"}},
		"jira":      {Live: true, Settings: map[string]string{"directory_id": "d"}, Secrets: map[string]string{"scim_token": "tttttt"}},
		"github":    {Live: true, Settings: map[string]string{"org": "acme"}, Secrets: map[string]string{"token": "ghp_aaaaaaaaaa"}},
		"gitlab":    {Live: true, Secrets: map[string]string{"token": "glpat-aaaaaaaaaa"}},
		"zoho":      {Live: true, Settings: map[string]string{"client_id": "c", "organization_id": "1", "data_center": "in"}, Secrets: map[string]string{"client_secret": "ssss", "refresh_token": "rrrr"}},
		"microsoft": {Live: true, Settings: map[string]string{"tenant_id": tenantGUID, "client_id": "c"}, Secrets: map[string]string{"client_secret": "ssss"}},
	}}
	r := NewRegistry(cfg)
	for n := range cfg.Providers {
		p, err := r.Get(n)
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		if _, sim := p.(*Simulated); sim || p.Name() != n {
			t.Fatalf("%s: got %T", n, p)
		}
	}
	// ForceSimulated wins over Live
	f := NewRegistry(Config{ForceSimulated: true, Providers: cfg.Providers})
	if p, _ := f.Get("github"); func() bool { _, ok := p.(*Simulated); return !ok }() {
		t.Fatal("force simulated")
	}
	// live without secrets fails cleanly and does not cache a broken provider
	bad := NewRegistry(Config{Providers: map[string]ProviderConfig{"github": {Live: true}}})
	if _, err := bad.Get("github"); !errors.Is(err, ErrAuth) {
		t.Fatal(err)
	}
	if _, err := bad.Get("github"); err == nil {
		t.Fatal("must still fail")
	}
	// custom factory
	RegisterFactory("acme-hr", func(ProviderConfig) (Provider, error) { return NewSimulated(SimConfig{Provider: "acme-hr"}), nil })
	defer func() { factoriesMu.Lock(); delete(factories, "acme-hr"); factoriesMu.Unlock() }()
	cr := NewRegistry(Config{Providers: map[string]ProviderConfig{"acme-hr": {Live: true}}})
	if p, err := cr.Get("acme-hr"); err != nil || p.Name() != "acme-hr" {
		t.Fatal(p, err)
	}
	found := false
	for _, n := range Names() {
		found = found || n == "acme-hr"
	}
	if !found {
		t.Fatal("names")
	}
}

// ---- helpers ----

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cases := map[string]time.Duration{
		"": 0, "5": 5 * time.Second, "1.5": 1500 * time.Millisecond, "-3": 0, "junk": 0, "999999": 24 * time.Hour,
		now.Add(10 * time.Second).UTC().Format(http.TimeFormat): 10 * time.Second,
		now.Add(-time.Hour).UTC().Format(http.TimeFormat):       0,
		now.Add(72 * time.Hour).UTC().Format(http.TimeFormat):   24 * time.Hour,
	}
	for in, want := range cases {
		if got := parseRetryAfter(in, now); got != want {
			t.Errorf("%q: got %v want %v", in, got, want)
		}
	}
}

func TestBreakerHalfOpen(t *testing.T) {
	now := time.Unix(0, 0)
	b := &breaker{threshold: 2, cooldown: time.Minute, now: func() time.Time { return now }}
	b.failure()
	if !b.allow() {
		t.Fatal("closed")
	}
	b.failure()
	if b.allow() {
		t.Fatal("open")
	}
	now = now.Add(2 * time.Minute)
	if !b.allow() {
		t.Fatal("half-open trial allowed")
	}
	if b.allow() {
		t.Fatal("only one trial at a time")
	}
	b.failure() // trial failed: re-open
	if b.allow() {
		t.Fatal("reopened")
	}
	now = now.Add(2 * time.Minute)
	b.allow()
	b.success()
	if !b.allow() || !b.allow() {
		t.Fatal("closed after success")
	}
}

func TestRedaction(t *testing.T) {
	in := "Authorization: Bearer abcdef123456 xoxb-1234-abcd-efgh ghp_abcdefghijklmnop glpat-abcdefghijkl eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.sig client_secret=hunter22 -----BEGIN PRIVATE KEY-----\nMIIE\n-----END PRIVATE KEY----- Zoho-oauthtoken abcdefgh"
	out := redactGeneric(in)
	for _, leak := range []string{"abcdef123456", "xoxb-1234", "ghp_abcdef", "glpat-abcdef", "eyJhbGci", "hunter22", "MIIE", "abcdefgh"} {
		if strings.Contains(out, leak) {
			t.Errorf("leaked %q in %q", leak, out)
		}
	}
	if got := redactWith("mysecretvalue here", []string{"mysecretvalue", "ab"}); strings.Contains(got, "mysecretvalue") || !strings.Contains(got, "here") {
		t.Fatal(got)
	}
	if redactWith("keep ab", []string{"ab"}) != "keep ab" {
		t.Fatal("short secrets are not substituted (would corrupt text)")
	}
}

func FuzzRedactNeverPanics(f *testing.F) {
	f.Add("Bearer abc")
	f.Add("-----BEGIN PRIVATE KEY-----")
	f.Fuzz(func(t *testing.T, s string) {
		out := redactGeneric(s)
		if strings.Contains(s, "xoxb-") && len(s) > 0 && strings.Contains(out, "xoxb-0123456789") {
			t.Fatal("leak")
		}
		_ = redactWith(s, []string{"sekret-token"})
	})
}

func TestUserSpecHelpers(t *testing.T) {
	if f, l := (UserSpec{DisplayName: "Ada Lovelace King"}).Names(); f != "Ada" || l != "Lovelace King" {
		t.Fatal(f, l)
	}
	if f, l := (UserSpec{DisplayName: "Ada"}).Names(); f != "Ada" || l != "-" {
		t.Fatal(f, l)
	}
	if f, l := (UserSpec{Email: "bola@x.com"}).Names(); f != "bola" || l != "-" {
		t.Fatal(f, l)
	}
	if (UserSpec{Email: "bola@x.com"}).FullName() != "bola@x.com" || (UserSpec{FirstName: "A", LastName: "B"}).FullName() != "A B" || (UserSpec{DisplayName: "Dee"}).FullName() != "Dee" {
		t.Fatal("fullname")
	}
	for _, e := range []string{"", "a", "a@", "@b.com", "a b@c.com", "a@b@c.com", "a<b>@c.com", strings.Repeat("a", 260) + "@b.com", "a,b@c.com"} {
		if (UserSpec{Email: e}).Validate() == nil {
			t.Errorf("%q should be invalid", e)
		}
	}
	if (AccessItem{Kind: "Group", Ref: "X"}).Key() != "group:X" {
		t.Fatal("key")
	}
	pw := randomPassword()
	if len(pw) != 24 || randomPassword() == pw {
		t.Fatal("password")
	}
	if e := (&Error{Kind: ErrAuth, Provider: "p", Op: "o", HTTPStatus: 401, Msg: "m"}).Error(); !strings.Contains(e, "p o") || !strings.Contains(e, "401") {
		t.Fatal(e)
	}
	if withOp(nil, "p", "o") != nil {
		t.Fatal("nil")
	}
	if e := withOp(errors.New("boom Bearer abcdefghij"), "p", "o"); !errors.Is(e, ErrTransient) || strings.Contains(e.Error(), "abcdefghij") {
		t.Fatal(e)
	}
}

func TestParsePKCS1AndNonRSAKeys(t *testing.T) {
	k := rsaKey(t)
	if _, err := parseRSAPrivateKey(pkcs1PEM(k)); err != nil {
		t.Fatal(err)
	}
	if _, err := parseRSAPrivateKey(ed25519PEM()); err == nil {
		t.Fatal("non-RSA must be rejected")
	}
	if _, err := parseRSAPrivateKey("-----BEGIN RSA PRIVATE KEY-----\nAAAA\n-----END RSA PRIVATE KEY-----"); err == nil {
		t.Fatal("garbage")
	}
}

func TestClientEdgeCases(t *testing.T) {
	// context cancelled during backoff
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 503, `{}`) }))
	defer srv.Close()
	o := testOpts(srv)
	ctx, cancel := context.WithCancel(context.Background())
	o.sleep = func(ctx context.Context, d time.Duration) error { cancel(); return ctx.Err() }
	p, _ := NewGitLab(GitLabConfig{Token: "glpat-aaaaaaaaaa", Options: o})
	if err := p.Test(ctx); !errors.Is(err, ErrTransient) {
		t.Fatal(err)
	}
	// real sleep honours cancellation and zero delay
	c2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if sleepCtx(c2, time.Hour) == nil || sleepCtx(context.Background(), 0) != nil {
		t.Fatal("sleepCtx")
	}
	if sleepCtx(context.Background(), time.Millisecond) != nil {
		t.Fatal("sleepCtx short")
	}
	// jitter bounded
	c, _ := newClient("x", []string{"a.com"}, Options{BaseBackoff: time.Millisecond})
	for i := 0; i < 50; i++ {
		if d := c.jitter(20); d < 0 || d > 10*time.Second {
			t.Fatal(d)
		}
	}
	// response decode of empty / nil
	if err := (&response{}).decode(nil); err != nil {
		t.Fatal(err)
	}
	if err := (&response{body: []byte("{")}).decode(&struct{}{}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if err := (&client{}).classify("o", &response{status: 204}); err != nil {
		t.Fatal(err)
	}
	// defaults
	d := Options{MaxRetries: -1}.withDefaults()
	if d.MaxRetries != 0 || d.Timeout != 15*time.Second || d.MaxResponseBytes != 1<<20 || d.BreakerThreshold != 5 {
		t.Fatalf("%+v", d)
	}
}
