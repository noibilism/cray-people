package providers

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

type fakeGitHub struct {
	members map[string]string // login -> state
	invites map[int64]string  // id -> email
	teams   map[string]map[string]bool
	rlLimit bool
	hdrOK   bool
	pages   int
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer ghp_secrettokenvalue1234" {
		jsonOut(w, 401, `{"message":"Bad credentials"}`)
		return
	}
	f.hdrOK = r.Header.Get("X-GitHub-Api-Version") == "2022-11-28" && strings.Contains(r.Header.Get("Accept"), "github")
	p := r.URL.Path
	if f.rlLimit {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("Retry-After", "90")
		jsonOut(w, 403, `{"message":"API rate limit exceeded"}`)
		return
	}
	switch {
	case p == "/orgs/acme":
		jsonOut(w, 200, `{"login":"acme"}`)
	case r.Method == "PUT" && strings.HasPrefix(p, "/orgs/acme/memberships/"):
		l := strings.TrimPrefix(p, "/orgs/acme/memberships/")
		st := "pending"
		if f.members[l] == "active" {
			st = "active"
		} else {
			f.members[l] = "pending"
		}
		jsonOut(w, 200, `{"state":"`+st+`","user":{"id":4242}}`)
	case r.Method == "DELETE" && strings.HasPrefix(p, "/orgs/acme/memberships/"):
		l := strings.TrimPrefix(p, "/orgs/acme/memberships/")
		if _, ok := f.members[l]; !ok {
			jsonOut(w, 404, `{}`)
			return
		}
		delete(f.members, l)
		w.WriteHeader(204)
	case r.Method == "POST" && p == "/orgs/acme/invitations":
		b := readBody(r)
		e := b["email"].(string)
		for _, x := range f.invites {
			if x == e {
				jsonOut(w, 422, `{"message":"Validation Failed","errors":[{"message":"A user with this email address is already invited"}]}`)
				return
			}
		}
		if e == "bad@acme.com" {
			jsonOut(w, 422, `{"message":"Validation Failed","errors":[{"message":"Email is invalid"}]}`)
			return
		}
		if ids, ok := b["team_ids"].([]any); ok && len(ids) != 1 {
			jsonOut(w, 400, `{}`)
			return
		}
		f.invites[77] = e
		jsonOut(w, 201, `{"id":77,"email":"`+e+`"}`)
	case r.Method == "GET" && p == "/orgs/acme/invitations":
		s := "["
		for id, e := range f.invites {
			s += `{"id":` + strconv.FormatInt(id, 10) + `,"email":"` + e + `"}`
		}
		jsonOut(w, 200, s+"]")
	case r.Method == "DELETE" && strings.HasPrefix(p, "/orgs/acme/invitations/"):
		id, _ := strconv.ParseInt(strings.TrimPrefix(p, "/orgs/acme/invitations/"), 10, 64)
		delete(f.invites, id)
		w.WriteHeader(204)
	case strings.HasPrefix(p, "/orgs/acme/teams/") && strings.Contains(p, "/memberships/"):
		rest := strings.TrimPrefix(p, "/orgs/acme/teams/")
		slug, login, _ := strings.Cut(rest, "/memberships/")
		if f.teams[slug] == nil {
			f.teams[slug] = map[string]bool{}
		}
		if r.Method == "PUT" {
			f.teams[slug][login] = true
			jsonOut(w, 200, `{}`)
			return
		}
		if !f.teams[slug][login] {
			jsonOut(w, 404, `{}`)
			return
		}
		delete(f.teams[slug], login)
		w.WriteHeader(204)
	case p == "/orgs/acme/teams":
		f.pages++
		if r.URL.Query().Get("page") == "1" && r.URL.Query().Get("big") == "" {
			// 100 teams on page 1 forces a second request
			var sb strings.Builder
			sb.WriteString("[")
			for i := 0; i < 100; i++ {
				if i > 0 {
					sb.WriteString(",")
				}
				sb.WriteString(`{"slug":"t` + strconv.Itoa(i) + `","name":"T"}`)
			}
			sb.WriteString("]")
			jsonOut(w, 200, sb.String())
			return
		}
		jsonOut(w, 200, `[{"slug":"last","name":"Last"}]`)
	default:
		jsonOut(w, 404, `{}`)
	}
}

func TestGitHubLifecycle(t *testing.T) {
	f := &fakeGitHub{members: map[string]string{}, invites: map[int64]string{}, teams: map[string]map[string]bool{}}
	srv := newSrv(t, f)
	p := harnesses()[3].build(t, testOpts(srv))
	ctx := ctx5(t)
	if err := p.Test(ctx); err != nil || !f.hdrOK {
		t.Fatal(err, f.hdrOK)
	}
	// by email
	u := testUser
	u.Items = []AccessItem{{Kind: "team", Ref: "99"}, {Kind: "team", Ref: "slug"}}
	r, err := p.CreateUser(ctx, u)
	if err != nil || r.Status != StatusCreated || r.ExternalID != "77" {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.CreateUser(ctx, u); err != nil || r.Status != StatusExists {
		t.Fatalf("already invited is exists: %+v %v", r, err)
	}
	if _, err = p.CreateUser(ctx, UserSpec{Email: "bad@acme.com"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("other 422 stays invalid: %v", err)
	}
	if _, err = p.AddToGroup(ctx, u, GroupRef{ID: "eng"}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("teams need a login: %v", err)
	}
	if _, err = p.RemoveFromGroup(ctx, u, GroupRef{ID: "eng"}); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	// suspend of an invitee cancels the invitation
	if r, err = p.SuspendUser(ctx, u); err != nil || r.Status != StatusSuspended || len(f.invites) != 0 {
		t.Fatalf("%+v %v %v", r, err, f.invites)
	}
	// nothing left to match by email: cannot act on an unknown active member
	if _, err = p.DeleteUser(ctx, u); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
	// by login
	l := UserSpec{Email: "ada.obi@acme.com", Username: "adaobi"}
	if r, err = p.CreateUser(ctx, l); err != nil || r.Status != StatusCreated || r.ExternalID != "4242" {
		t.Fatalf("%+v %v", r, err)
	}
	f.members["adaobi"] = "active"
	if r, err = p.CreateUser(ctx, l); err != nil || r.Status != StatusExists {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.ActivateUser(ctx, l); err != nil || r.Status != StatusActive {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = p.UpdateUser(ctx, l); err != nil {
		t.Fatal(err)
	}
	if _, err = p.AddToGroup(ctx, l, GroupRef{ID: "eng"}); err != nil || !f.teams["eng"]["adaobi"] {
		t.Fatal(err)
	}
	if _, err = p.AddToGroup(ctx, l, GroupRef{}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err = p.RemoveFromGroup(ctx, l, GroupRef{ID: "eng"}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ { // second delete: 404 is success
		if r, err = p.DeleteUser(ctx, l); err != nil || r.Status != StatusDeleted {
			t.Fatalf("%+v %v", r, err)
		}
	}
	if r, err = p.SuspendUser(ctx, l); err != nil || r.Status != StatusSuspended {
		t.Fatal(err)
	}
	gs, err := p.ListGroups(ctx)
	if err != nil || len(gs) != 101 || gs[100].ID != "last" {
		t.Fatalf("%d %v", len(gs), err)
	}
}

func TestGitHubPrimaryRateLimit(t *testing.T) {
	f := &fakeGitHub{rlLimit: true}
	srv := newSrv(t, f)
	err := harnesses()[3].build(t, testOpts(srv)).Test(ctx5(t))
	d, ok := RetryAfter(err)
	if !errors.Is(err, ErrRateLimited) || !ok || d.Seconds() != 90 {
		t.Fatalf("%v %v", err, d)
	}
}

func TestGitHubConfig(t *testing.T) {
	for _, c := range []GitHubConfig{{Org: "x"}, {Token: "t"}, {Token: "t", Org: "a/b"}} {
		if _, err := NewGitHub(c); err == nil {
			t.Errorf("%+v", c)
		}
	}
}

// ---- GitLab ----

type fakeGitLab struct {
	users   map[int64]map[string]any
	members map[string]map[int64]bool
}

func (f *fakeGitLab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("PRIVATE-TOKEN") != "glpat-secrettoken12345" {
		jsonOut(w, 401, `{"message":"401 Unauthorized"}`)
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/api/v4")
	switch {
	case p == "/user":
		jsonOut(w, 200, `{"id":1}`)
	case r.Method == "GET" && p == "/users":
		q := r.URL.Query().Get("search")
		for _, u := range f.users {
			if u["email"] == q {
				jsonOut(w, 200, `[{"id":`+strconv.FormatInt(u["id"].(int64), 10)+`,"email":"`+q+`","state":"`+u["state"].(string)+`"}]`)
				return
			}
		}
		jsonOut(w, 200, `[]`)
	case r.Method == "POST" && p == "/users":
		b := readBody(r)
		for _, u := range f.users {
			if u["email"] == b["email"] {
				jsonOut(w, 409, `{"message":"Email has already been taken"}`)
				return
			}
		}
		if b["username"] == "taken" {
			jsonOut(w, 409, `{"message":"Username has already been taken"}`)
			return
		}
		f.users[31] = map[string]any{"id": int64(31), "email": b["email"], "state": "active", "username": b["username"]}
		jsonOut(w, 201, `{"id":31}`)
	case strings.HasPrefix(p, "/users/"):
		parts := strings.Split(strings.TrimPrefix(p, "/users/"), "/")
		id, _ := strconv.ParseInt(parts[0], 10, 64)
		u, ok := f.users[id]
		if !ok {
			jsonOut(w, 404, `{"message":"404 User Not Found"}`)
			return
		}
		switch {
		case len(parts) == 2 && parts[1] == "block":
			u["state"] = "blocked"
			jsonOut(w, 201, `true`)
		case len(parts) == 2 && parts[1] == "unblock":
			u["state"] = "active"
			jsonOut(w, 201, `true`)
		case r.Method == "GET":
			jsonOut(w, 200, `{"id":`+parts[0]+`,"email":"`+u["email"].(string)+`","state":"`+u["state"].(string)+`"}`)
		case r.Method == "PUT":
			jsonOut(w, 200, `{}`)
		case r.Method == "DELETE":
			delete(f.users, id)
			w.WriteHeader(204)
		}
	case strings.HasPrefix(p, "/groups/") && strings.Contains(p, "/members"):
		rest := strings.TrimPrefix(p, "/groups/")
		gid, tail, _ := strings.Cut(rest, "/members")
		if f.members[gid] == nil {
			f.members[gid] = map[int64]bool{}
		}
		if r.Method == "POST" {
			b := readBody(r)
			uid := int64(b["user_id"].(float64))
			if f.members[gid][uid] {
				jsonOut(w, 409, `{"message":"Member already exists"}`)
				return
			}
			if b["access_level"].(float64) != 30 {
				jsonOut(w, 400, `{}`)
				return
			}
			f.members[gid][uid] = true
			jsonOut(w, 201, `{}`)
			return
		}
		uid, _ := strconv.ParseInt(strings.TrimPrefix(tail, "/"), 10, 64)
		if !f.members[gid][uid] {
			jsonOut(w, 404, `{}`)
			return
		}
		delete(f.members[gid], uid)
		w.WriteHeader(204)
	case p == "/groups":
		jsonOut(w, 200, `[{"id":5,"full_path":"acme/eng","name":"eng"}]`)
	default:
		jsonOut(w, 404, `{}`)
	}
}

func TestGitLabLifecycle(t *testing.T) {
	f := &fakeGitLab{users: map[int64]map[string]any{}, members: map[string]map[int64]bool{}}
	srv := newSrv(t, f)
	p := harnesses()[4].build(t, testOpts(srv))
	ctx := ctx5(t)
	if err := p.Test(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := p.CreateUser(ctx, testUser)
	if err != nil || r.Status != StatusCreated || r.ExternalID != "31" || f.users[31]["state"] != "blocked" {
		t.Fatalf("%+v %v %v", r, err, f.users)
	}
	if f.users[31]["username"] != "ada.obi" {
		t.Fatal(f.users[31]["username"])
	}
	if r, err = p.CreateUser(ctx, testUser); err != nil || r.Status != StatusExists || r.ExternalID != "31" {
		t.Fatalf("%+v %v", r, err)
	}
	// username collision with an unrelated person stays a conflict
	if _, err = p.CreateUser(ctx, UserSpec{Email: "other@acme.com", Username: "taken"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("got %v", err)
	}
	if r, err = p.ActivateUser(ctx, testUser); err != nil || f.users[31]["state"] != "active" {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.ActivateUser(ctx, testUser); err != nil || r.Status != StatusActive { // already active: no call needed
		t.Fatal(err)
	}
	if r, err = p.SuspendUser(ctx, testUser); err != nil || f.users[31]["state"] != "blocked" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = p.SuspendUser(ctx, testUser); err != nil {
		t.Fatal(err)
	}
	if _, err = p.UpdateUser(ctx, testUser); err != nil {
		t.Fatal(err)
	}
	if _, err = p.UpdateUser(ctx, UserSpec{Email: "ghost@acme.com"}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	g := GroupRef{ID: "acme/eng"}
	for i := 0; i < 2; i++ {
		if _, err = p.AddToGroup(ctx, testUser, g); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if _, err = p.RemoveFromGroup(ctx, testUser, g); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = p.RemoveFromGroup(ctx, UserSpec{Email: "ghost@acme.com"}, g); err != nil {
		t.Fatalf("unknown user already not a member: %v", err)
	}
	if _, err = p.AddToGroup(ctx, testUser, GroupRef{}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	// lookup by known external id
	withID := testUser
	withID.ExternalID = "31"
	if _, err = p.SuspendUser(ctx, withID); err != nil {
		t.Fatal(err)
	}
	if gs, err := p.ListGroups(ctx); err != nil || len(gs) != 1 || gs[0].ID != "5" {
		t.Fatal(gs, err)
	}
	for i := 0; i < 2; i++ {
		if r, err = p.DeleteUser(ctx, testUser); err != nil || r.Status != StatusDeleted {
			t.Fatalf("%+v %v", r, err)
		}
	}
	if _, err = NewGitLab(GitLabConfig{}); !errors.Is(err, ErrAuth) {
		t.Fatal(err)
	}
	if glUsername(UserSpec{Email: "A B+c@x.com"}) != "a-b-c" {
		t.Fatal(glUsername(UserSpec{Email: "A B+c@x.com"}))
	}
}
