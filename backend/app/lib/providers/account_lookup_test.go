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
			jsonOut(w, 200, `{"ok":true,"user":{"id":"UADA00001","profile":{"email":"Ada.Obi@acme.com"}}}`)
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
			jsonOut(w, 200, `{"id":"ms-object-id","accountEnabled":true,"userPrincipalName":"ada.obi@acme.com","mail":"ada.obi@acme.com"}`)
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

// strictServer answers lookups with data that is NOT about the address asked for (or is ambiguous): none of it may
// be taken as the person's account.
func strictServer(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case strings.HasSuffix(p, "/token"):
		jsonOut(w, 200, tokenJSON)
	case strings.HasPrefix(p, "/admin/directory/v1/users/"): // google
		e, _ := url.PathUnescape(strings.TrimPrefix(p, "/admin/directory/v1/users/"))
		switch e {
		case "alias.ada@acme.com":
			jsonOut(w, 200, `{"id":"G-ALIAS","primaryEmail":"ada.primary@acme.com","aliases":["alias.ada@acme.com"]}`)
		case "empty@acme.com":
			jsonOut(w, 200, `{"id":"G-EMPTY"}`)
		default:
			jsonOut(w, 200, `{"id":"G-OTHER","primaryEmail":"someone.else@acme.com"}`)
		}
	case p == "/api/users.lookupByEmail": // slack
		switch r.URL.Query().Get("email") {
		case "noprofile@acme.com":
			jsonOut(w, 200, `{"ok":true,"user":{"id":"U-NOEMAIL"}}`)
		default:
			jsonOut(w, 200, `{"ok":true,"user":{"id":"U-OTHER","profile":{"email":"someone.else@acme.com"}}}`)
		}
	case p == "/scim/directory/dir1/Users": // jira
		f := r.URL.Query().Get("filter")
		switch {
		case strings.Contains(f, "dup@acme.com"):
			jsonOut(w, 200, `{"Resources":[{"id":"a","userName":"dup@acme.com"},{"id":"b","userName":"dup@acme.com"}]}`)
		default:
			jsonOut(w, 200, `{"Resources":[{"id":"J-OTHER","userName":"someone.else@acme.com"}]}`)
		}
	case strings.HasPrefix(p, "/v1.0/users/"): // microsoft
		e, _ := url.PathUnescape(strings.TrimPrefix(p, "/v1.0/users/"))
		switch e {
		case "mail.only@acme.com":
			jsonOut(w, 200, `{"id":"MS-MAIL","userPrincipalName":"mail.only@corp.onmicrosoft.com","mail":"Mail.Only@acme.com"}`)
		case "empty@acme.com":
			jsonOut(w, 200, `{"id":"MS-EMPTY"}`)
		default:
			jsonOut(w, 200, `{"id":"MS-OTHER","userPrincipalName":"someone.else@acme.com","mail":"someone.else@acme.com"}`)
		}
	default:
		jsonOut(w, 404, `{}`)
	}
}

func TestAccountLookupRejectsAnswersAboutSomeoneElse(t *testing.T) {
	srv := newSrv(t, http.HandlerFunc(strictServer))
	build := func(name string) AccountLookup {
		for _, h := range harnesses() {
			if h.name == name {
				return h.build(t, testOpts(srv)).(AccountLookup)
			}
		}
		t.Fatalf("no harness %s", name)
		return nil
	}
	find := func(l AccountLookup, email string) (string, bool, error) { return l.FindAccount(ctx5(t), email) }

	t.Run("google", func(t *testing.T) {
		l := build("google")
		if id, ok, err := find(l, "ada.obi@acme.com"); err != nil || ok || id != "" {
			t.Fatalf("other primary email must not match: %q %v %v", id, ok, err)
		}
		if _, ok, err := find(l, "empty@acme.com"); err != nil || ok {
			t.Fatalf("a user without any email must not match: %v %v", ok, err)
		}
		if id, ok, err := find(l, "alias.ada@acme.com"); err != nil || !ok || id != "G-ALIAS" {
			t.Fatalf("an alias of the user does match: %q %v %v", id, ok, err)
		}
	})
	t.Run("slack", func(t *testing.T) {
		l := build("slack")
		for _, e := range []string{"ada.obi@acme.com", "noprofile@acme.com"} {
			if id, ok, err := find(l, e); err != nil || ok || id != "" {
				t.Fatalf("%s: profile.email must equal the address: %q %v %v", e, id, ok, err)
			}
		}
	})
	t.Run("jira", func(t *testing.T) {
		l := build("jira")
		if id, ok, err := find(l, "ada.obi@acme.com"); err != nil || ok || id != "" {
			t.Fatalf("userName of another person must not match: %q %v %v", id, ok, err)
		}
		if _, ok, err := find(l, "dup@acme.com"); err == nil || ok || !errors.Is(err, ErrConflict) {
			t.Fatalf("several results are an error, never the first one: %v %v", ok, err)
		}
	})
	t.Run("microsoft", func(t *testing.T) {
		l := build("microsoft")
		if id, ok, err := find(l, "ada.obi@acme.com"); err != nil || ok || id != "" {
			t.Fatalf("other principal must not match: %q %v %v", id, ok, err)
		}
		if _, ok, err := find(l, "empty@acme.com"); err != nil || ok {
			t.Fatalf("a user without upn and mail must not match: %v %v", ok, err)
		}
		if id, ok, err := find(l, "mail.only@acme.com"); err != nil || !ok || id != "MS-MAIL" {
			t.Fatalf("mail matches when the upn differs: %q %v %v", id, ok, err)
		}
	})
}

func TestGitLabNeverMatchesAnEmptyEmail(t *testing.T) {
	srv := newSrv(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v4/users" && r.Method == "GET":
			jsonOut(w, 200, `[{"id":9,"email":"","state":"active"}]`) // a token that cannot see emails
		default:
			t.Errorf("unexpected call %s %s: nothing may act on a user matched by an empty email", r.Method, r.URL.Path)
			jsonOut(w, 500, `{}`)
		}
	}))
	for _, h := range harnesses() {
		if h.name != "gitlab" {
			continue
		}
		p := h.build(t, testOpts(srv))
		if _, err := p.SuspendUser(ctx5(t), UserSpec{Email: "ada.obi@acme.com"}); err == nil || !errors.Is(err, ErrNotFound) {
			t.Fatalf("a hidden email is not a match: %v", err)
		}
	}
}
