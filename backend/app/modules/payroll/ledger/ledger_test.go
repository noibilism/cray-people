package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func goodJournal() Journal {
	return Journal{IdempotencyKey: "k-1", Reference: "run-1", Date: time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC), Postings: []Posting{
		{"payroll:expense:monthly", Debit, 1000, "NGN"},
		{"payroll:payable:net", Credit, 700, "NGN"},
		{"payroll:payable:paye", Credit, 200, "NGN"},
		{"payroll:receivable:staff-loans", Credit, 100, "NGN"},
	}}
}

func TestJournalValidate(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*Journal)
		ok   bool
	}{
		{"valid", func(*Journal) {}, true},
		{"no key", func(j *Journal) { j.IdempotencyKey = " " }, false},
		{"one posting", func(j *Journal) { j.Postings = j.Postings[:1] }, false},
		{"unbalanced", func(j *Journal) { j.Postings[1].Amount = 600 }, false},
		{"negative", func(j *Journal) { j.Postings[1].Amount = -700 }, false},
		{"bad account", func(j *Journal) { j.Postings[0].Account = "Bad Account" }, false},
		{"bad currency", func(j *Journal) { j.Postings[0].Currency = "ngn" }, false},
		{"bad side", func(j *Journal) { j.Postings[0].Side = "left" }, false},
		{"balanced per currency", func(j *Journal) {
			j.Postings = append(j.Postings, Posting{"payroll:expense:x", Debit, 5, "USD"}, Posting{"payroll:payable:net", Credit, 5, "USD"})
		}, true},
		{"unbalanced second currency", func(j *Journal) {
			j.Postings = append(j.Postings, Posting{"payroll:expense:x", Debit, 5, "USD"}, Posting{"payroll:payable:net", Credit, 4, "USD"})
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			j := goodJournal()
			c.mut(&j)
			err := j.Validate()
			if (err == nil) != c.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, c.ok)
			}
			if err != nil && !errors.Is(err, ErrInvalidJournal) {
				t.Fatalf("error should wrap ErrInvalidJournal: %v", err)
			}
		})
	}
}

func TestLedgerName(t *testing.T) {
	r := Ref{TenantSlug: "cray", EntityCode: "GACCEL"}
	if got := r.LedgerName(); got != "t-cray-e-gaccel" {
		t.Fatal(got)
	}
	if got := (Ref{TenantSlug: "Acme Holdings!", EntityCode: "ACME-UK"}).LedgerName(); got != "t-acme-holdings-e-acme-uk" {
		t.Fatal(got)
	}
}

func TestNoopLedger(t *testing.T) {
	var p Provider = NoopLedger{}
	r, err := p.PostJournal(context.Background(), Ref{}, goodJournal())
	if err != nil || r.ID == "" {
		t.Fatal(r, err)
	}
	bad := goodJournal()
	bad.Postings[1].Amount = 1
	if _, err := p.PostJournal(context.Background(), Ref{}, bad); !errors.Is(err, ErrRejected) {
		t.Fatalf("unbalanced must be rejected: %v", err)
	}
	b, err := p.GetBalance(context.Background(), Ref{}, "payroll:payable:net", "NGN")
	if err != nil || b.Balance != 0 {
		t.Fatal(b, err)
	}
	if _, err := p.Reverse(context.Background(), Ref{}, "", "k"); !errors.Is(err, ErrRejected) {
		t.Fatal(err)
	}
	if r, err := p.Reverse(context.Background(), Ref{}, "1", "k"); err != nil || r.ID == "" {
		t.Fatal(r, err)
	}
}

func TestToPostings(t *testing.T) {
	ps, err := ToPostings(goodJournal())
	if err != nil {
		t.Fatal(err)
	}
	var sum int64
	dst := map[string]int64{}
	src := map[string]int64{}
	for _, p := range ps {
		sum += p.Amount
		dst[p.Destination] += p.Amount
		src[p.Source] += p.Amount
		if p.Asset != "NGN/2" {
			t.Fatal(p.Asset)
		}
		if strings.Contains(p.Source+p.Destination, "-") {
			t.Fatalf("addresses must not contain hyphens: %+v", p)
		}
	}
	if sum != 1000 || dst["payroll:expense:monthly"] != 1000 || src["payroll:payable:net"] != 700 || src["payroll:receivable:staff_loans"] != 100 {
		t.Fatalf("unexpected pairing: %+v", ps)
	}
	if Asset("JPY") != "JPY/0" || Asset("KWD") != "KWD/3" || Asset("USD") != "USD/2" {
		t.Fatal("asset precision")
	}
}

// fakeLedgerTrack is a minimal LedgerTrack/Formance v2 server used for contract tests.
type fakeLedgerTrack struct {
	mu       sync.Mutex
	ledgers  map[string]bool
	byKey    map[string]int
	next     int
	requests []string
	failNext int
	rejected bool
	volumes  map[string]map[string][3]int64
}

func newFake() *fakeLedgerTrack {
	return &fakeLedgerTrack{ledgers: map[string]bool{}, byKey: map[string]int{}, next: 41, volumes: map[string]map[string][3]int64{}}
}

func (f *fakeLedgerTrack) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	if r.Header.Get("Authorization") != "Bearer secret-token" {
		w.WriteHeader(401)
		return
	}
	if f.failNext > 0 {
		f.failNext--
		w.WriteHeader(503)
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/") // v2 {ledger} ...
	if len(parts) < 2 || parts[0] != "v2" {
		w.WriteHeader(404)
		return
	}
	ledger := parts[1]
	write := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	switch {
	case len(parts) == 2 && r.Method == http.MethodPost:
		if f.ledgers[ledger] {
			write(400, map[string]string{"errorCode": "LEDGER_ALREADY_EXISTS", "errorMessage": "exists"})
			return
		}
		f.ledgers[ledger] = true
		w.WriteHeader(204)
	case len(parts) == 3 && parts[2] == "transactions" && r.Method == http.MethodPost:
		if !f.ledgers[ledger] {
			write(404, map[string]string{"errorCode": "NOT_FOUND", "errorMessage": "ledger not found"})
			return
		}
		if f.rejected {
			write(400, map[string]string{"errorCode": "INSUFFICIENT_FUND", "errorMessage": "nope"})
			return
		}
		key := r.Header.Get("Idempotency-Key")
		if id, ok := f.byKey[key]; ok {
			w.Header().Set("Idempotency-Hit", "true")
			write(200, map[string]any{"data": map[string]any{"id": id}})
			return
		}
		var body struct {
			Postings  []ltPosting `json:"postings"`
			Reference string      `json:"reference"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Reference != key || len(body.Postings) == 0 {
			write(400, map[string]string{"errorCode": "VALIDATION", "errorMessage": "bad body"})
			return
		}
		for _, p := range body.Postings {
			for acct, delta := range map[string]int64{p.Source: -p.Amount, p.Destination: p.Amount} {
				if f.volumes[acct] == nil {
					f.volumes[acct] = map[string][3]int64{}
				}
				v := f.volumes[acct][p.Asset]
				if delta > 0 {
					v[0] += delta
				} else {
					v[1] -= delta
				}
				v[2] = v[0] - v[1]
				f.volumes[acct][p.Asset] = v
			}
		}
		f.next++
		f.byKey[key] = f.next
		write(201, map[string]any{"data": map[string]any{"id": f.next}})
	case len(parts) == 5 && parts[2] == "transactions" && parts[4] == "revert":
		key := r.Header.Get("Idempotency-Key")
		if id, ok := f.byKey[key]; ok {
			w.Header().Set("Idempotency-Hit", "true")
			write(200, map[string]any{"data": map[string]any{"id": id}})
			return
		}
		f.next++
		f.byKey[key] = f.next
		write(201, map[string]any{"data": map[string]any{"id": f.next}})
	case len(parts) == 4 && parts[2] == "accounts" && r.Method == http.MethodGet:
		v, ok := f.volumes[parts[3]]
		if !ok {
			write(404, map[string]string{"errorCode": "NOT_FOUND", "errorMessage": "no account"})
			return
		}
		vols := map[string]any{}
		for asset, x := range v {
			vols[asset] = map[string]any{"input": x[0], "output": x[1], "balance": x[2]}
		}
		write(200, map[string]any{"data": map[string]any{"address": parts[3], "volumes": vols}})
	default:
		w.WriteHeader(404)
	}
}

func setup(t *testing.T) (*LedgerTrackProvider, *fakeLedgerTrack) {
	t.Helper()
	f := newFake()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	p, err := NewLedgerTrack(srv.URL, "secret-token") // http://127.0.0.1 is allowed
	if err != nil {
		t.Fatal(err)
	}
	return p, f
}

func TestLedgerTrackContract(t *testing.T) {
	p, f := setup(t)
	ctx := context.Background()
	ref := Ref{TenantSlug: "cray", EntityCode: "GPAY"}
	j := goodJournal()

	r1, err := p.PostJournal(ctx, ref, j)
	if err != nil || r1.ID != "42" || r1.Replayed {
		t.Fatalf("first post: %+v %v", r1, err)
	}
	// ledger was created lazily after the 404
	if !f.ledgers["t-cray-e-gpay"] {
		t.Fatal("ledger should have been created")
	}
	// same idempotency key: replay, same id
	r2, err := p.PostJournal(ctx, ref, j)
	if err != nil || r2.ID != r1.ID || !r2.Replayed {
		t.Fatalf("replay: %+v %v", r2, err)
	}
	b, err := p.GetBalance(ctx, ref, "payroll:expense:monthly", "NGN")
	if err != nil || b.Balance != 1000 || b.Input != 1000 {
		t.Fatalf("balance: %+v %v", b, err)
	}
	b, err = p.GetBalance(ctx, ref, "payroll:payable:net", "NGN")
	if err != nil || b.Balance != -700 {
		t.Fatalf("credit account balance: %+v %v", b, err)
	}
	if b, err = p.GetBalance(ctx, ref, "payroll:unknown:account", "NGN"); err != nil || b.Balance != 0 {
		t.Fatalf("unknown account is zero: %+v %v", b, err)
	}
	rv, err := p.Reverse(ctx, ref, r1.ID, "rev-1")
	if err != nil || rv.ID == "" || rv.Replayed {
		t.Fatalf("reverse: %+v %v", rv, err)
	}
	if rv2, err := p.Reverse(ctx, ref, r1.ID, "rev-1"); err != nil || !rv2.Replayed || rv2.ID != rv.ID {
		t.Fatalf("reverse replay: %+v %v", rv2, err)
	}
	if _, err := p.Reverse(ctx, ref, "../etc", "rev-2"); !errors.Is(err, ErrRejected) {
		t.Fatalf("non numeric id must be rejected locally: %v", err)
	}
}

func TestLedgerTrackErrors(t *testing.T) {
	p, f := setup(t)
	ctx := context.Background()
	ref := Ref{TenantSlug: "cray", EntityCode: "GPAY"}

	f.failNext = 1
	if _, err := p.PostJournal(ctx, ref, goodJournal()); err == nil || errors.Is(err, ErrRejected) {
		t.Fatalf("503 must be a retryable error, got %v", err)
	}
	f.ledgers["t-cray-e-gpay"] = true
	f.rejected = true
	if _, err := p.PostJournal(ctx, ref, goodJournal()); !errors.Is(err, ErrRejected) {
		t.Fatalf("400 must be permanent: %v", err)
	}
	f.rejected = false
	bad := *p
	bad.Token = "wrong"
	if _, err := bad.PostJournal(ctx, ref, goodJournal()); err == nil || errors.Is(err, ErrRejected) {
		t.Fatalf("401 must be retryable (operator can fix credentials): %v", err)
	}
	unbalanced := goodJournal()
	unbalanced.Postings[0].Amount = 1
	if _, err := p.PostJournal(ctx, ref, unbalanced); !errors.Is(err, ErrRejected) {
		t.Fatalf("unbalanced must be rejected before any request: %v", err)
	}
	ctx2, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.PostJournal(ctx2, ref, goodJournal()); err == nil {
		t.Fatal("cancelled context must fail")
	}
}

func TestNewLedgerTrackValidation(t *testing.T) {
	for _, c := range []struct {
		url, token string
		ok         bool
	}{
		{"https://ledger.example.com", "t", true},
		{"https://ledger.example.com/", "t", true},
		{"http://localhost:3068", "t", true},
		{"http://127.0.0.1:3068", "t", true},
		{"http://ledger.example.com", "t", false},
		{"https://user:pw@ledger.example.com", "t", false},
		{"https://ledger.example.com?x=1", "t", false},
		{"ftp://ledger.example.com", "t", false},
		{"", "t", false},
		{"https://ledger.example.com", "", false},
	} {
		_, err := NewLedgerTrack(c.url, c.token)
		if (err == nil) != c.ok {
			t.Errorf("NewLedgerTrack(%q,%q) err=%v want ok=%v", c.url, c.token, err, c.ok)
		}
	}
}

func TestFromEnv(t *testing.T) {
	t.Setenv(EnvURL, "")
	t.Setenv(EnvToken, "")
	if p, why := FromEnv(); p.Name() != "noop" || why == "" {
		t.Fatal(p.Name(), why)
	}
	t.Setenv(EnvURL, "https://ledger.example.com")
	t.Setenv(EnvToken, "abc")
	if p, why := FromEnv(); p.Name() != "ledgertrack" || why != "" {
		t.Fatal(p.Name(), why)
	}
	t.Setenv(EnvURL, "http://evil.example.com")
	if p, why := FromEnv(); p.Name() != "noop" || why == "" {
		t.Fatalf("insecure url must fall back: %s %s", p.Name(), why)
	}
}

func TestNoRedirects(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect followed") }))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer srv.Close()
	p, _ := NewLedgerTrack(srv.URL, "t")
	if _, err := p.PostJournal(context.Background(), Ref{TenantSlug: "a", EntityCode: "b"}, goodJournal()); err == nil {
		t.Fatal("302 must be an error")
	}
}
