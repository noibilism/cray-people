package providers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Generic contract tests: every real adapter must map HTTP behaviour to the
// error taxonomy and enforce the transport guarantees. They use Test(), which is
// a single authenticated GET (or POST for Slack) on every adapter.
func TestContractMatrix(t *testing.T) {
	for _, h := range harnesses() {
		h := h
		t.Run(h.name, func(t *testing.T) {
			ok := `{"ok":true,"code":0,"users":[],"Resources":[]}`
			cases := []struct {
				name   string
				status int
				hdr    map[string]string
				body   string
				want   error
			}{
				{"success", 200, nil, ok, nil},
				{"401", 401, nil, `{"error":"bad"}`, ErrAuth},
				{"403", 403, nil, `{"error":"forbidden"}`, ErrAuth},
				{"404", 404, nil, `{}`, ErrNotFound},
				{"409", 409, nil, `{}`, ErrConflict},
				{"400", 400, nil, `{"error":"bad request"}`, ErrInvalid},
				{"429 long retry-after returns immediately", 429, map[string]string{"Retry-After": "120"}, `{}`, ErrRateLimited},
			}
			for _, c := range cases {
				c := c
				t.Run(c.name, func(t *testing.T) {
					rec := &recorder{}
					srv := newSrv(t, statusHandler(h, rec, func(w http.ResponseWriter, r *http.Request) {
						for k, v := range c.hdr {
							w.Header().Set(k, v)
						}
						jsonOut(w, c.status, c.body)
					}))
					p := h.build(t, testOpts(srv))
					err := p.Test(ctx5(t))
					if c.want == nil {
						if err != nil {
							t.Fatalf("want success, got %v", err)
						}
						return
					}
					if !errors.Is(err, c.want) {
						t.Fatalf("want %v, got %v", c.want, err)
					}
					if c.status == 429 {
						d, ok := RetryAfter(err)
						if !ok || d != 120*time.Second {
							t.Fatalf("retry-after = %v %v", d, ok)
						}
						if !IsRetryable(err) {
							t.Fatal("429 must be retryable")
						}
					}
				})
			}

			t.Run("429 short retry-after then success", func(t *testing.T) {
				rec := &recorder{}
				srv := newSrv(t, statusHandler(h, rec, func(w http.ResponseWriter, r *http.Request) {
					if rec.count() == 1 {
						w.Header().Set("Retry-After", "1")
						jsonOut(w, 429, `{}`)
						return
					}
					jsonOut(w, 200, ok)
				}))
				if err := h.build(t, testOpts(srv)).Test(ctx5(t)); err != nil {
					t.Fatal(err)
				}
				if rec.count() != 2 {
					t.Fatalf("calls = %d", rec.count())
				}
			})

			t.Run("5xx retried then success", func(t *testing.T) {
				rec := &recorder{}
				srv := newSrv(t, statusHandler(h, rec, func(w http.ResponseWriter, r *http.Request) {
					if rec.count() <= 2 {
						jsonOut(w, 503, `{"error":"down"}`)
						return
					}
					jsonOut(w, 200, ok)
				}))
				if err := h.build(t, testOpts(srv)).Test(ctx5(t)); err != nil {
					t.Fatal(err)
				}
				if rec.count() != 3 {
					t.Fatalf("calls = %d", rec.count())
				}
			})

			t.Run("5xx exhausts retries", func(t *testing.T) {
				rec := &recorder{}
				srv := newSrv(t, statusHandler(h, rec, func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 500, `{}`) }))
				o := testOpts(srv)
				o.BreakerThreshold = 100
				err := h.build(t, o).Test(ctx5(t))
				if !errors.Is(err, ErrTransient) {
					t.Fatalf("got %v", err)
				}
				if rec.count() != 4 {
					t.Fatalf("calls = %d, want 4", rec.count())
				}
			})

			t.Run("timeout", func(t *testing.T) {
				rec := &recorder{}
				done := make(chan struct{})
				srv := newSrv(t, statusHandler(h, rec, func(w http.ResponseWriter, r *http.Request) {
					<-done // block until the test ends (never answers)
				}))
				defer close(done)
				o := testOpts(srv)
				o.Timeout = 80 * time.Millisecond
				o.MaxRetries = 1
				err := h.build(t, o).Test(ctx5(t))
				if !errors.Is(err, ErrTransient) {
					t.Fatalf("got %v reqs=%v", err, rec.reqs)
				}
			})

			t.Run("oversized body rejected", func(t *testing.T) {
				srv := newSrv(t, statusHandler(h, &recorder{}, func(w http.ResponseWriter, r *http.Request) {
					jsonOut(w, 200, `{"ok":true,"pad":"`+strings.Repeat("a", 8192)+`"}`)
				}))
				o := testOpts(srv)
				o.MaxResponseBytes = 1024
				err := h.build(t, o).Test(ctx5(t))
				if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "size limit") {
					t.Fatalf("got %v", err)
				}
			})

			t.Run("redirect to another host blocked", func(t *testing.T) {
				rec := &recorder{}
				srv := newSrv(t, statusHandler(h, rec, func(w http.ResponseWriter, r *http.Request) {
					http.Redirect(w, r, "https://evil.example.com/steal", http.StatusFound)
				}))
				err := h.build(t, testOpts(srv)).Test(ctx5(t))
				if !errors.Is(err, ErrBlocked) {
					t.Fatalf("got %v", err)
				}
			})

			t.Run("redirect to http blocked", func(t *testing.T) {
				srv := newSrv(t, statusHandler(h, &recorder{}, func(w http.ResponseWriter, r *http.Request) {
					http.Redirect(w, r, "http://"+r.Host+"/x", http.StatusFound)
				}))
				if err := h.build(t, testOpts(srv)).Test(ctx5(t)); !errors.Is(err, ErrBlocked) {
					t.Fatalf("got %v", err)
				}
			})

			t.Run("same host redirect followed", func(t *testing.T) {
				rec := &recorder{}
				srv := newSrv(t, statusHandler(h, rec, func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Query().Get("hop") == "" && !strings.HasSuffix(r.URL.Path, "/moved") {
						http.Redirect(w, r, r.URL.Path+"/moved", http.StatusTemporaryRedirect)
						return
					}
					jsonOut(w, 200, ok)
				}))
				if err := h.build(t, testOpts(srv)).Test(ctx5(t)); err != nil {
					t.Fatalf("got %v", err)
				}
			})

			t.Run("context cancelled", func(t *testing.T) {
				srv := newSrv(t, statusHandler(h, &recorder{}, func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 200, ok) }))
				p := h.build(t, testOpts(srv))
				c, cancel := contextWithCancel()
				cancel()
				if err := p.Test(c); !errors.Is(err, ErrTransient) {
					t.Fatalf("got %v", err)
				}
			})

			t.Run("circuit breaker opens", func(t *testing.T) {
				rec := &recorder{}
				srv := newSrv(t, statusHandler(h, rec, func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 502, `{}`) }))
				o := testOpts(srv)
				o.MaxRetries = -1
				o.BreakerThreshold = 3
				o.BreakerCooldown = time.Hour
				p := h.build(t, o)
				for i := 0; i < 3; i++ {
					_ = p.Test(ctx5(t))
				}
				before := rec.count()
				err := p.Test(ctx5(t))
				if !errors.Is(err, ErrTransient) || !strings.Contains(err.Error(), "circuit open") {
					t.Fatalf("got %v", err)
				}
				if rec.count() != before {
					t.Fatal("open breaker must not call upstream")
				}
			})

			t.Run("secrets never appear in errors", func(t *testing.T) {
				srv := newSrv(t, statusHandler(h, &recorder{}, func(w http.ResponseWriter, r *http.Request) {
					jsonOut(w, 401, `{"error":"invalid token `+r.Header.Get("Authorization")+` xoxp-test-secret-token ghp_secrettokenvalue1234 glpat-secrettoken12345 tok-abc-123456 ms-secret-value"}`)
				}))
				err := h.build(t, testOpts(srv)).Test(ctx5(t))
				if err == nil {
					t.Fatal("want error")
				}
				chk := h.secrets
				if h.token != "" {
					chk = append(chk, "tok-abc-123456")
				}
				for _, s := range chk {
					if strings.Contains(err.Error(), s) {
						t.Fatalf("error leaks %q: %v", s, err)
					}
				}
			})
		})
	}
}

func TestUnauthorizedRefreshesTokenOnce(t *testing.T) {
	for _, h := range harnesses() {
		if h.token == "" {
			continue
		}
		h := h
		t.Run(h.name, func(t *testing.T) {
			tokenCalls := 0
			rec := &recorder{}
			srv := newSrv(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, h.token) {
					tokenCalls++
					jsonOut(w, 200, `{"access_token":"tok-`+strconv.Itoa(tokenCalls)+`-abcdef","expires_in":3600}`)
					return
				}
				rec.add(r)
				if strings.Contains(r.Header.Get("Authorization"), "tok-1-") {
					jsonOut(w, 401, `{}`)
					return
				}
				jsonOut(w, 200, `{"code":0,"value":[]}`)
			}))
			if err := h.build(t, testOpts(srv)).Test(ctx5(t)); err != nil {
				t.Fatal(err)
			}
			if tokenCalls != 2 {
				t.Fatalf("token calls = %d", tokenCalls)
			}
		})
	}
}

func TestTokenEndpointFailures(t *testing.T) {
	for _, h := range harnesses() {
		if h.token == "" {
			continue
		}
		h := h
		t.Run(h.name, func(t *testing.T) {
			srv := newSrv(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, h.token) {
					jsonOut(w, 400, `{"error":"invalid_grant","error_description":"bad key"}`)
					return
				}
				jsonOut(w, 200, `{}`)
			}))
			if err := h.build(t, testOpts(srv)).Test(ctx5(t)); !errors.Is(err, ErrAuth) {
				t.Fatalf("got %v", err)
			}
			srv2 := newSrv(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 200, `{"error":"invalid_code"}`) }))
			if err := h.build(t, testOpts(srv2)).Test(ctx5(t)); !errors.Is(err, ErrAuth) {
				t.Fatalf("empty token: got %v", err)
			}
		})
	}
}

func TestMalformedJSONIsInvalid(t *testing.T) {
	for _, h := range harnesses() {
		h := h
		t.Run(h.name, func(t *testing.T) {
			srv := newSrv(t, statusHandler(h, &recorder{}, func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 200, `{not json`) }))
			err := h.build(t, testOpts(srv)).Test(ctx5(t))
			if err != nil && !errors.Is(err, ErrInvalid) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestNotImplementedIsUnsupported(t *testing.T) {
	h := harnesses()[4]
	srv := newSrv(t, statusHandler(h, &recorder{}, func(w http.ResponseWriter, r *http.Request) { jsonOut(w, 501, `{}`) }))
	if err := h.build(t, testOpts(srv)).Test(ctx5(t)); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
	r := &response{status: 405}
	c := &client{provider: "x"}
	if err := c.classify("op", r); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
}
