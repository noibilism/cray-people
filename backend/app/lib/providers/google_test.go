package providers

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type fakeGoogle struct {
	t      *testing.T
	users  map[string]map[string]any
	groups map[string]map[string]bool
	tokens int
}

func (f *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if p == "/token" {
		f.tokens++
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
			jsonOut(w, 400, `{"error":"unsupported_grant_type"}`)
			return
		}
		claims, err := verifyRS256JWT(&rsaKey(f.t).PublicKey, r.Form.Get("assertion"))
		if err != nil || claims["sub"] != "admin@acme.com" || claims["iss"] != "svc@proj.iam.gserviceaccount.com" ||
			!strings.Contains(claims["scope"].(string), "admin.directory.user") || claims["aud"] == "" {
			jsonOut(w, 400, `{"error":"invalid_grant"}`)
			return
		}
		jsonOut(w, 200, tokenJSON)
		return
	}
	if r.Header.Get("Authorization") != "Bearer tok-abc-123456" {
		jsonOut(w, 401, `{"error":{"message":"Invalid Credentials"}}`)
		return
	}
	const up = "/admin/directory/v1/users"
	switch {
	case r.Method == "GET" && p == up:
		jsonOut(w, 200, `{"users":[]}`)
	case r.Method == "POST" && p == up:
		b := readBody(r)
		e := b["primaryEmail"].(string)
		if _, ok := f.users[e]; ok {
			jsonOut(w, 409, `{"error":{"message":"Entity already exists."}}`)
			return
		}
		if b["suspended"] != true || b["password"] == "" || b["changePasswordAtNextLogin"] != true {
			jsonOut(w, 400, `{"error":{"message":"bad create"}}`)
			return
		}
		f.users[e] = map[string]any{"id": "10555", "primaryEmail": e, "suspended": true}
		jsonOut(w, 200, `{"id":"10555","primaryEmail":"`+e+`","suspended":true}`)
	case strings.HasPrefix(p, up+"/"):
		key, _ := url.PathUnescape(strings.TrimPrefix(p, up+"/"))
		u, ok := f.users[key]
		if !ok {
			jsonOut(w, 404, `{"error":{"message":"Resource Not Found: userKey"}}`)
			return
		}
		switch r.Method {
		case "GET":
			jsonOut(w, 200, `{"id":"10555","primaryEmail":"`+key+`"}`)
		case "PATCH":
			b := readBody(r)
			if s, ok := b["suspended"].(bool); ok {
				u["suspended"] = s
			}
			jsonOut(w, 200, `{"id":"10555","primaryEmail":"`+key+`"}`)
		case "DELETE":
			delete(f.users, key)
			w.WriteHeader(204)
		}
	case strings.HasPrefix(p, "/admin/directory/v1/groups/") && strings.Contains(p, "/members"):
		rest := strings.TrimPrefix(p, "/admin/directory/v1/groups/")
		gk, tail, _ := strings.Cut(rest, "/members")
		gk, _ = url.PathUnescape(gk)
		if f.groups[gk] == nil {
			f.groups[gk] = map[string]bool{}
		}
		switch r.Method {
		case "POST":
			e := readBody(r)["email"].(string)
			if f.groups[gk][e] {
				jsonOut(w, 409, `{"error":{"message":"Member already exists."}}`)
				return
			}
			f.groups[gk][e] = true
			jsonOut(w, 200, `{}`)
		case "DELETE":
			e, _ := url.PathUnescape(strings.TrimPrefix(tail, "/"))
			if !f.groups[gk][e] {
				jsonOut(w, 404, `{}`)
				return
			}
			delete(f.groups[gk], e)
			w.WriteHeader(204)
		}
	case r.Method == "GET" && p == "/admin/directory/v1/groups":
		if r.URL.Query().Get("pageToken") == "" {
			jsonOut(w, 200, `{"groups":[{"id":"1","email":"eng@acme.com","name":"Eng"}],"nextPageToken":"p2"}`)
			return
		}
		jsonOut(w, 200, `{"groups":[{"id":"2","email":"fin@acme.com","name":"Finance"}]}`)
	default:
		jsonOut(w, 404, `{}`)
	}
}

func TestGoogleLifecycle(t *testing.T) {
	f := &fakeGoogle{t: t, users: map[string]map[string]any{}, groups: map[string]map[string]bool{}}
	srv := newSrv(t, f)
	p := harnesses()[0].build(t, testOpts(srv))
	ctx := ctx5(t)
	if p.Name() != "google" || !p.Capabilities().Groups {
		t.Fatal("meta")
	}
	if err := p.Test(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := p.CreateUser(ctx, testUser)
	if err != nil || r.Status != StatusCreated || r.ExternalID != "10555" {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = p.CreateUser(ctx, testUser) // idempotent
	if err != nil || r.Status != StatusExists || r.ExternalID != "10555" {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.ActivateUser(ctx, testUser); err != nil || r.Status != StatusActive || f.users[testUser.Email]["suspended"] != false {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.SuspendUser(ctx, testUser); err != nil || r.Status != StatusSuspended || f.users[testUser.Email]["suspended"] != true {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.UpdateUser(ctx, testUser); err != nil || r.Status != StatusUpdated {
		t.Fatalf("%+v %v", r, err)
	}
	g := GroupRef{ID: "eng@acme.com"}
	for i := 0; i < 2; i++ { // twice: 409 treated as success
		if r, err = p.AddToGroup(ctx, testUser, g); err != nil || r.Status != StatusAdded {
			t.Fatalf("%+v %v", r, err)
		}
	}
	for i := 0; i < 2; i++ { // twice: 404 treated as success
		if r, err = p.RemoveFromGroup(ctx, testUser, g); err != nil || r.Status != StatusRemoved {
			t.Fatalf("%+v %v", r, err)
		}
	}
	gs, err := p.ListGroups(ctx)
	if err != nil || len(gs) != 2 || gs[1].ID != "fin@acme.com" {
		t.Fatalf("%v %v", gs, err)
	}
	for i := 0; i < 2; i++ {
		if r, err = p.DeleteUser(ctx, testUser); err != nil || r.Status != StatusDeleted {
			t.Fatalf("%+v %v", r, err)
		}
	}
	if _, err = p.SuspendUser(ctx, testUser); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if f.tokens != 1 {
		t.Fatalf("token should be cached, fetched %d", f.tokens)
	}
	if _, err = p.AddToGroup(ctx, testUser, GroupRef{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("got %v", err)
	}
	if _, err = p.CreateUser(ctx, UserSpec{Email: "nope"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("got %v", err)
	}
}

func TestGoogleConfigValidation(t *testing.T) {
	good := saJSON(t)
	bad := []GoogleConfig{
		{ServiceAccountJSON: "{", AdminEmail: "a@b.com"},
		{ServiceAccountJSON: `{"client_email":"x"}`, AdminEmail: "a@b.com"},
		{ServiceAccountJSON: good},
		{ServiceAccountJSON: `{"client_email":"x@y","private_key":"not pem"}`, AdminEmail: "a@b.com"},
		{ServiceAccountJSON: good, AdminEmail: "a@b.com", Options: Options{BaseURL: "http://admin.googleapis.com"}},
	}
	for i, c := range bad {
		if _, err := NewGoogle(c); err == nil {
			t.Errorf("case %d: want error", i)
		}
	}
	// default (non-override) construction with the SA token_uri allowlisted
	p, err := NewGoogle(GoogleConfig{ServiceAccountJSON: good, AdminEmail: "a@b.com"})
	if err != nil {
		t.Fatal(err)
	}
	if p.(*google).tokURI != "https://oauth2.googleapis.com/token" {
		t.Fatal(p.(*google).tokURI)
	}
}

func TestJWTSignVerify(t *testing.T) {
	k := rsaKey(t)
	tok, err := signRS256JWT(k, "kid", map[string]any{"iss": "x", "exp": 4102444800})
	if err != nil {
		t.Fatal(err)
	}
	m, err := verifyRS256JWT(&k.PublicKey, tok)
	if err != nil || m["iss"] != "x" {
		t.Fatal(m, err)
	}
	parts := splitDots(tok)
	if _, err := verifyRS256JWT(&k.PublicKey, parts[0]+"."+parts[1]+".AAAA"); err == nil {
		t.Fatal("tampered sig must fail")
	}
	if _, err := verifyRS256JWT(&k.PublicKey, "a.b"); err == nil {
		t.Fatal("malformed")
	}
	if _, err := verifyRS256JWT(&k.PublicKey, "a.b.!!"); err == nil {
		t.Fatal("bad b64")
	}
	exp, _ := signRS256JWT(k, "", map[string]any{"exp": 1})
	if _, err := verifyRS256JWT(&k.PublicKey, exp); err == nil {
		t.Fatal("expired")
	}
	if _, err := parseRSAPrivateKey("garbage"); err == nil {
		t.Fatal("garbage")
	}
}

func FuzzParseRSAPrivateKey(f *testing.F) {
	f.Add("-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) { _, _ = parseRSAPrivateKey(s) })
}
