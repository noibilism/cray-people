package providers

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// lookupServer answers the four directory lookups: ada.obi@acme.com exists, everything else does not,
// and "boom@acme.com" is an upstream failure.
func lookupServer(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case strings.HasSuffix(p, "/token"):
		jsonOut(w, 200, tokenJSON)
	case strings.HasPrefix(p, "/admin/directory/v1/users/"): // google
		e, _ := url.PathUnescape(strings.TrimPrefix(p, "/admin/directory/v1/users/"))
		switch e {
		case "ada.obi@acme.com":
			jsonOut(w, 200, `{"id":"10555","primaryEmail":"ada.obi@acme.com"}`)
		case "boom@acme.com":
			jsonOut(w, 403, `{"error":"forbidden"}`)
		default:
			jsonOut(w, 404, `{"error":"Resource Not Found: userKey"}`)
		}
	case p == "/api/users.lookupByEmail": // slack
		switch r.URL.Query().Get("email") {
		case "ada.obi@acme.com":
			jsonOut(w, 200, `{"ok":true,"user":{"id":"UADA00001"}}`)
		case "boom@acme.com":
			jsonOut(w, 200, `{"ok":false,"error":"invalid_auth"}`)
		default:
			jsonOut(w, 200, `{"ok":false,"error":"users_not_found"}`)
		}
	case p == "/scim/directory/dir1/Users": // jira
		f := r.URL.Query().Get("filter")
		switch {
		case strings.Contains(f, "boom@acme.com"):
			jsonOut(w, 500, `{}`)
		case strings.Contains(f, "ada.obi@acme.com"):
			jsonOut(w, 200, `{"Resources":[{"id":"5bjira123","userName":"ada.obi@acme.com"}]}`)
		default:
			jsonOut(w, 200, `{"Resources":[]}`)
		}
	case strings.HasPrefix(p, "/v1.0/users/"): // microsoft
		e, _ := url.PathUnescape(strings.TrimPrefix(p, "/v1.0/users/"))
		switch e {
		case "ada.obi@acme.com":
			jsonOut(w, 200, `{"id":"ms-object-id","accountEnabled":true}`)
		case "boom@acme.com":
			jsonOut(w, 401, `{}`)
		default:
			jsonOut(w, 404, `{"error":{"code":"Request_ResourceNotFound"}}`)
		}
	default:
		jsonOut(w, 404, `{}`)
	}
}

func TestAccountLookupLiveAdapters(t *testing.T) {
	srv := newSrv(t, http.HandlerFunc(lookupServer))
	want := map[string]string{"google": "10555", "slack": "UADA00001", "jira": "5bjira123", "microsoft": "ms-object-id"}
	for _, h := range harnesses() {
		id, ok := want[h.name]
		if !ok {
			// handle providers have no email lookup
			if _, isLookup := h.build(t, testOpts(srv)).(AccountLookup); isLookup {
				t.Errorf("%s must not implement AccountLookup", h.name)
			}
			continue
		}
		t.Run(h.name, func(t *testing.T) {
			p := h.build(t, testOpts(srv))
			l, isLookup := p.(AccountLookup)
			if !isLookup {
				t.Fatal("not an AccountLookup")
			}
			got, found, err := l.FindAccount(ctx5(t), "ada.obi@acme.com")
			if err != nil || !found || got != id {
				t.Fatalf("found: %q %v %v", got, found, err)
			}
			if got, found, err = l.FindAccount(ctx5(t), "nobody@acme.com"); err != nil || found || got != "" {
				t.Fatalf("absent: %q %v %v", got, found, err)
			}
			if _, _, err = l.FindAccount(ctx5(t), "boom@acme.com"); err == nil || errors.Is(err, ErrNotFound) {
				t.Fatalf("upstream failure must be an error, got %v", err)
			}
			if _, _, err = l.FindAccount(ctx5(t), "not an email"); !errors.Is(err, ErrInvalid) {
				t.Fatalf("invalid email: %v", err)
			}
		})
	}
}

func TestSimulatedAccountLookupIsDeterministic(t *testing.T) {
	s := NewSimulated(SimConfig{Provider: "google"})
	a, found, err := s.FindAccount(ctx5(t), "Ada.Obi@acme.com")
	if err != nil || !found || a == "" {
		t.Fatalf("%q %v %v", a, found, err)
	}
	if b, _, _ := NewSimulated(SimConfig{Provider: "google"}).FindAccount(ctx5(t), "ada.obi@ACME.com"); b != a {
		t.Fatalf("not deterministic: %q vs %q", a, b)
	}
	if _, found, _ := s.FindAccount(ctx5(t), "ghost.one@acme.com"); found {
		t.Fatal("ghost.* has no account")
	}
	// consistent with what the simulator creates, and a deleted account is gone
	r, err := s.CreateUser(ctx5(t), UserSpec{Email: "ada.obi@acme.com"})
	if err != nil || r.ExternalID != a {
		t.Fatalf("create id %q vs lookup %q (%v)", r.ExternalID, a, err)
	}
	if _, err := s.DeleteUser(ctx5(t), UserSpec{Email: "ada.obi@acme.com"}); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := s.FindAccount(ctx5(t), "ada.obi@acme.com"); found {
		t.Fatal("deleted account must not be found")
	}
	// failure injection applies like any call, and manual apps have no directory
	s.FailNext(1, ErrTransient)
	if _, _, err := s.FindAccount(ctx5(t), "x.y@acme.com"); !errors.Is(err, ErrTransient) {
		t.Fatalf("%v", err)
	}
	if _, _, err := NewSimulated(SimConfig{Provider: "notion"}).FindAccount(ctx5(t), "x.y@acme.com"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("%v", err)
	}
}
