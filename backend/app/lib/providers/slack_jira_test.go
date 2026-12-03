package providers

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

type fakeSlack struct {
	users   map[string]string // userName -> id
	active  map[string]bool
	members map[string]map[string]bool
	web     []string
	webErr  string
}

func (f *fakeSlack) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer xoxp-test-secret-token" {
		jsonOut(w, 401, `{"Errors":{"description":"invalid_auth"}}`)
		return
	}
	p := r.URL.Path
	if p == "/api/users.lookupByEmail" {
		if r.URL.Query().Get("email") == "late@acme.com" {
			jsonOut(w, 200, `{"ok":true,"user":{"id":"ULATE0001"}}`)
			return
		}
		jsonOut(w, 200, `{"ok":false,"error":"users_not_found"}`)
		return
	}
	if strings.HasPrefix(p, "/api/") {
		m := strings.TrimPrefix(p, "/api/")
		f.web = append(f.web, m)
		if f.webErr != "" {
			jsonOut(w, 200, `{"ok":false,"error":"`+f.webErr+`"}`)
			return
		}
		jsonOut(w, 200, `{"ok":true}`)
		return
	}
	switch {
	case r.Method == "GET" && p == "/scim/v1/Users":
		f2 := r.URL.Query().Get("filter")
		for n, id := range f.users {
			if strings.Contains(f2, `"`+n+`"`) {
				jsonOut(w, 200, `{"Resources":[{"id":"`+id+`","userName":"`+n+`"}]}`)
				return
			}
		}
		jsonOut(w, 200, `{"Resources":[]}`)
	case r.Method == "POST" && p == "/scim/v1/Users":
		b := readBody(r)
		n := b["userName"].(string)
		if _, ok := f.users[n]; ok {
			jsonOut(w, 409, `{"Errors":{"description":"user_already_exists"}}`)
			return
		}
		f.users[n] = "UABC12345"
		f.active[n] = b["active"] == true
		jsonOut(w, 201, `{"id":"UABC12345","userName":"`+n+`"}`)
	case strings.HasPrefix(p, "/scim/v1/Users/"):
		id := strings.TrimPrefix(p, "/scim/v1/Users/")
		name := ""
		for n, i := range f.users {
			if i == id {
				name = n
			}
		}
		if name == "" {
			jsonOut(w, 404, `{}`)
			return
		}
		switch r.Method {
		case "PATCH":
			if a, ok := readBody(r)["active"].(bool); ok {
				f.active[name] = a
			}
			jsonOut(w, 200, `{}`)
		case "DELETE":
			f.active[name] = false
			delete(f.users, name)
			w.WriteHeader(204)
		}
	case r.Method == "GET" && p == "/scim/v1/Groups":
		jsonOut(w, 200, `{"Resources":[{"id":"S01","displayName":"eng"}]}`)
	case r.Method == "PATCH" && strings.HasPrefix(p, "/scim/v1/Groups/"):
		gid := strings.TrimPrefix(p, "/scim/v1/Groups/")
		if gid == "missing" {
			jsonOut(w, 404, `{}`)
			return
		}
		mem := readBody(r)["members"].([]any)[0].(map[string]any)
		if f.members[gid] == nil {
			f.members[gid] = map[string]bool{}
		}
		f.members[gid][mem["value"].(string)] = mem["operation"] != "delete"
		jsonOut(w, 200, `{}`)
	default:
		jsonOut(w, 404, `{}`)
	}
}

func newFakeSlack() *fakeSlack {
	return &fakeSlack{users: map[string]string{}, active: map[string]bool{}, members: map[string]map[string]bool{}}
}

func TestSlackSCIMLifecycle(t *testing.T) {
	f := newFakeSlack()
	srv := newSrv(t, f)
	p := harnesses()[1].build(t, testOpts(srv))
	ctx := ctx5(t)
	if err := p.Test(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := p.CreateUser(ctx, testUser)
	if err != nil || r.Status != StatusCreated || r.ExternalID != "UABC12345" {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.CreateUser(ctx, testUser); err != nil || r.Status != StatusExists || r.ExternalID != "UABC12345" {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.ActivateUser(ctx, testUser); err != nil || r.Status != StatusActive || !f.active["ada.obi"] {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.SuspendUser(ctx, testUser); err != nil || f.active["ada.obi"] {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = p.UpdateUser(ctx, testUser); err != nil {
		t.Fatal(err)
	}
	if _, err = p.AddToGroup(ctx, testUser, GroupRef{ID: "S01", Kind: "group"}); err != nil || !f.members["S01"]["UABC12345"] {
		t.Fatalf("%v", err)
	}
	if _, err = p.RemoveFromGroup(ctx, testUser, GroupRef{ID: "S01"}); err != nil || f.members["S01"]["UABC12345"] {
		t.Fatalf("%v", err)
	}
	if _, err = p.RemoveFromGroup(ctx, testUser, GroupRef{ID: "missing"}); err != nil {
		t.Fatalf("404 on remove is success: %v", err)
	}
	if _, err = p.AddToGroup(ctx, testUser, GroupRef{ID: "missing"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if _, err = p.AddToGroup(ctx, testUser, GroupRef{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("got %v", err)
	}
	// channels use the Web API
	if _, err = p.AddToGroup(ctx, testUser, GroupRef{ID: "C1", Kind: "channel"}); err != nil {
		t.Fatal(err)
	}
	if _, err = p.RemoveFromGroup(ctx, testUser, GroupRef{ID: "C1", Kind: "channel"}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.web, ",") != "auth.test,conversations.invite,conversations.kick" {
		t.Fatal(f.web)
	}
	f.webErr = "already_in_channel"
	if _, err = p.AddToGroup(ctx, testUser, GroupRef{ID: "C1", Kind: "channel"}); err != nil {
		t.Fatalf("already in channel is success: %v", err)
	}
	f.webErr = "user_not_found"
	if _, err = p.RemoveFromGroup(ctx, testUser, GroupRef{ID: "C1", Kind: "channel"}); err != nil {
		t.Fatalf("not in channel is success on remove: %v", err)
	}
	f.webErr = "missing_scope"
	if _, err = p.AddToGroup(ctx, testUser, GroupRef{ID: "C1", Kind: "channel"}); !errors.Is(err, ErrAuth) {
		t.Fatalf("got %v", err)
	}
	f.webErr = ""
	gs, err := p.ListGroups(ctx)
	if err != nil || len(gs) != 1 || gs[0].Name != "eng" {
		t.Fatal(gs, err)
	}
	for i := 0; i < 2; i++ {
		if r, err = p.DeleteUser(ctx, testUser); err != nil || r.Status != StatusDeleted {
			t.Fatalf("%+v %v", r, err)
		}
	}
	if _, err = p.SuspendUser(ctx, testUser); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	// SCIM misses (different handle) but the email lookup finds the account
	f.users["late.handle"] = "ULATE0001"
	if r, err = p.SuspendUser(ctx, UserSpec{Email: "late@acme.com"}); err != nil || r.ExternalID != "ULATE0001" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestSlackWebAPIErrorMapping(t *testing.T) {
	f := newFakeSlack()
	srv := newSrv(t, f)
	p := harnesses()[1].build(t, testOpts(srv))
	for code, want := range map[string]error{
		"invalid_auth": ErrAuth, "missing_scope": ErrAuth, "ratelimited": ErrRateLimited, "user_not_found": ErrNotFound,
		"already_in_team": ErrConflict, "internal_error": ErrTransient, "weird_thing": ErrInvalid,
	} {
		f.webErr = code
		if err := p.Test(ctx5(t)); !errors.Is(err, want) {
			t.Errorf("%s: got %v want %v", code, err, want)
		}
	}
}

func TestSlackAdminMode(t *testing.T) {
	f := newFakeSlack()
	f.users["ada.obi"] = "UABC12345"
	srv := newSrv(t, f)
	o := testOpts(srv)
	p, err := NewSlack(SlackConfig{Token: "xoxp-test-secret-token", TeamID: "T1", Mode: "admin", Options: o})
	if err != nil {
		t.Fatal(err)
	}
	ctx := ctx5(t)
	u := testUser
	u.Items = []AccessItem{{Kind: "channel", Ref: "C1"}}
	if r, err := p.CreateUser(ctx, u); err != nil || r.Status != StatusCreated {
		t.Fatalf("%+v %v", r, err)
	}
	f.webErr = "already_invited"
	if r, err := p.CreateUser(ctx, u); err != nil || r.Status != StatusExists {
		t.Fatalf("%+v %v", r, err)
	}
	f.webErr = ""
	if r, err := p.DeleteUser(ctx, u); err != nil || r.Status != StatusDeleted {
		t.Fatalf("%+v %v", r, err)
	}
	if strings.Join(f.web, ",") != "admin.users.invite,admin.users.invite,admin.users.remove" {
		t.Fatal(f.web)
	}
	if _, err := NewSlack(SlackConfig{Token: "x", Mode: "admin"}); err == nil {
		t.Fatal("team id required")
	}
	if _, err := NewSlack(SlackConfig{Token: "x", Mode: "bogus"}); err == nil {
		t.Fatal("bad mode")
	}
	if _, err := NewSlack(SlackConfig{}); !errors.Is(err, ErrAuth) {
		t.Fatal("token required")
	}
	// production construction uses the real hosts
	sp, err := NewSlack(SlackConfig{Token: "xoxp-aaaaaaaa"})
	if err != nil {
		t.Fatal(err)
	}
	if s := sp.(*slack); s.scim != "https://api.slack.com/scim/v1" || s.api != "https://slack.com/api" {
		t.Fatal(s.scim, s.api)
	}
}

// ---- Jira / Atlassian ----

type fakeJira struct {
	users   map[string]string
	active  map[string]bool
	groups  map[string]map[string]bool
	adminOp []string
	prefix  string
}

func (f *fakeJira) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if strings.HasPrefix(p, "/admin/v1/orgs/org1/directories/-/users/") {
		if r.Header.Get("Authorization") != "Bearer admin-secret-token" {
			jsonOut(w, 401, `{}`)
			return
		}
		rest := strings.TrimPrefix(p, "/admin/v1/orgs/org1/directories/-/users/")
		f.adminOp = append(f.adminOp, r.Method+" "+rest)
		if strings.HasPrefix(rest, "gone") {
			jsonOut(w, 404, `{}`)
			return
		}
		w.WriteHeader(204)
		return
	}
	if r.Header.Get("Authorization") != "Bearer scim-secret-token" {
		jsonOut(w, 401, `{}`)
		return
	}
	base := "/scim/directory/dir1"
	switch {
	case r.Method == "GET" && p == base+"/Users":
		for n, id := range f.users {
			if strings.Contains(r.URL.Query().Get("filter"), `"`+n+`"`) {
				jsonOut(w, 200, `{"Resources":[{"id":"`+id+`","userName":"`+n+`"}]}`)
				return
			}
		}
		jsonOut(w, 200, `{"Resources":[]}`)
	case r.Method == "POST" && p == base+"/Users":
		n := readBody(r)["userName"].(string)
		if _, ok := f.users[n]; ok {
			jsonOut(w, 409, `{}`)
			return
		}
		f.users[n] = "5b10ac8d82e05b22cc7d4ef5"
		jsonOut(w, 201, `{"id":"5b10ac8d82e05b22cc7d4ef5"}`)
	case strings.HasPrefix(p, base+"/Users/"):
		switch r.Method {
		case "PATCH":
			ops := readBody(r)["Operations"].([]any)
			for _, o := range ops {
				om := o.(map[string]any)
				if om["path"] == "active" {
					f.active[strings.TrimPrefix(p, base+"/Users/")] = om["value"] == true
				}
			}
			jsonOut(w, 200, `{}`)
		case "DELETE":
			w.WriteHeader(204)
		}
	case r.Method == "GET" && p == base+"/Groups":
		jsonOut(w, 200, `{"Resources":[{"id":"g1","displayName":"jira-users"}]}`)
	case r.Method == "PATCH" && strings.HasPrefix(p, base+"/Groups/"):
		gid := strings.TrimPrefix(p, base+"/Groups/")
		if gid == "dup" {
			jsonOut(w, 409, `{}`)
			return
		}
		if gid == "nogroup" {
			jsonOut(w, 404, `{}`)
			return
		}
		o := readBody(r)["Operations"].([]any)[0].(map[string]any)
		if f.groups[gid] == nil {
			f.groups[gid] = map[string]bool{}
		}
		f.groups[gid][o["op"].(string)] = true
		jsonOut(w, 204, ``)
	default:
		jsonOut(w, 404, `{}`)
	}
}

func TestJiraLifecycleWithAdminToken(t *testing.T) {
	f := &fakeJira{users: map[string]string{}, active: map[string]bool{}, groups: map[string]map[string]bool{}}
	srv := newSrv(t, f)
	p := harnesses()[2].build(t, testOpts(srv))
	ctx := ctx5(t)
	if err := p.Test(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := p.CreateUser(ctx, testUser)
	if err != nil || r.Status != StatusCreated || r.ExternalID != "5b10ac8d82e05b22cc7d4ef5" {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.CreateUser(ctx, testUser); err != nil || r.Status != StatusExists {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = p.UpdateUser(ctx, testUser); err != nil {
		t.Fatal(err)
	}
	if r, err = p.ActivateUser(ctx, testUser); err != nil || r.Status != StatusActive {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.SuspendUser(ctx, testUser); err != nil || r.Status != StatusSuspended {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = p.AddToGroup(ctx, testUser, GroupRef{ID: "g1"}); err != nil || !f.groups["g1"]["add"] {
		t.Fatal(err)
	}
	if _, err = p.RemoveFromGroup(ctx, testUser, GroupRef{ID: "g1"}); err != nil || !f.groups["g1"]["remove"] {
		t.Fatal(err)
	}
	if _, err = p.AddToGroup(ctx, testUser, GroupRef{ID: "dup"}); err != nil {
		t.Fatalf("409 on add is success: %v", err)
	}
	if _, err = p.RemoveFromGroup(ctx, testUser, GroupRef{ID: "nogroup"}); err != nil {
		t.Fatalf("404 on remove is success: %v", err)
	}
	if _, err = p.AddToGroup(ctx, testUser, GroupRef{ID: "nogroup"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if _, err = p.AddToGroup(ctx, testUser, GroupRef{}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if gs, err := p.ListGroups(ctx); err != nil || len(gs) != 1 {
		t.Fatal(gs, err)
	}
	if r, err = p.DeleteUser(ctx, testUser); err != nil || r.Status != StatusDeleted {
		t.Fatalf("%+v %v", r, err)
	}
	joined := strings.Join(f.adminOp, ";")
	for _, want := range []string{"POST 5b10ac8d82e05b22cc7d4ef5/restore-access", "POST 5b10ac8d82e05b22cc7d4ef5/suspend-access", "DELETE 5b10ac8d82e05b22cc7d4ef5"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing admin op %q in %s", want, joined)
		}
	}
	// deleting an unknown user is a success
	if r, err = p.DeleteUser(ctx, UserSpec{Email: "ghost@acme.com"}); err != nil || r.Status != StatusDeleted {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = p.SuspendUser(ctx, UserSpec{Email: "ghost@acme.com"}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestJiraSCIMOnly(t *testing.T) {
	f := &fakeJira{users: map[string]string{"ada.obi@acme.com": "id1"}, active: map[string]bool{}, groups: map[string]map[string]bool{}}
	srv := newSrv(t, f)
	p, err := NewAtlassian(AtlassianConfig{DirectoryID: "dir1", SCIMToken: "scim-secret-token", Options: testOpts(srv)})
	if err != nil {
		t.Fatal(err)
	}
	ctx := ctx5(t)
	if _, err = p.SuspendUser(ctx, testUser); err != nil || f.active["id1"] {
		t.Fatal(err)
	}
	if _, err = p.ActivateUser(ctx, testUser); err != nil || !f.active["id1"] {
		t.Fatal(err)
	}
	if r, err := p.DeleteUser(ctx, testUser); err != nil || r.Status != StatusDeleted {
		t.Fatal(err)
	}
	if len(f.adminOp) != 0 {
		t.Fatal("must not call admin API without admin token")
	}
	for _, c := range []AtlassianConfig{{SCIMToken: "x"}, {DirectoryID: "d"}, {DirectoryID: "d", SCIMToken: "x", AdminToken: "y"}} {
		if _, err := NewAtlassian(c); err == nil {
			t.Errorf("%+v: want config error", c)
		}
	}
}
