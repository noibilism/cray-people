package providers

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

type fakeZoho struct {
	t       *testing.T
	users   map[string]string // id -> status
	emails  map[string]string // email -> id
	orgSeen bool
	form    url.Values
}

func (f *fakeZoho) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if p == "/oauth/v2/token" {
		_ = r.ParseForm()
		f.form = r.Form
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "rtoken-value" || r.Form.Get("client_secret") != "csecret-value" {
			jsonOut(w, 200, `{"error":"invalid_code"}`)
			return
		}
		jsonOut(w, 200, tokenJSON)
		return
	}
	if r.Header.Get("Authorization") != "Zoho-oauthtoken tok-abc-123456" {
		jsonOut(w, 401, `{"code":57,"message":"You are not authorized"}`)
		return
	}
	f.orgSeen = r.URL.Query().Get("organization_id") == "999"
	base := "/books/v3/users"
	switch {
	case r.Method == "GET" && p == base:
		if e := r.URL.Query().Get("email"); e != "" {
			if id, ok := f.emails[e]; ok {
				jsonOut(w, 200, `{"code":0,"users":[{"user_id":"`+id+`","email":"`+e+`","status":"`+f.users[id]+`"}]}`)
				return
			}
		}
		jsonOut(w, 200, `{"code":0,"users":[]}`)
	case r.Method == "POST" && p == base:
		b := readBody(r)
		if b["user_role"] != "admin" && b["user_role"] != "staff" {
			jsonOut(w, 200, `{"code":4,"message":"bad role"}`)
			return
		}
		e := b["email"].(string)
		if e == "race@acme.com" {
			jsonOut(w, 200, `{"code":1001,"message":"already exists"}`)
			return
		}
		f.users["770"] = "inactive"
		f.emails[e] = "770"
		jsonOut(w, 201, `{"code":0,"user":{"user_id":"770"}}`)
	case strings.HasPrefix(p, base+"/"):
		parts := strings.Split(strings.TrimPrefix(p, base+"/"), "/")
		id := parts[0]
		if _, ok := f.users[id]; !ok {
			jsonOut(w, 200, `{"code":1002,"message":"not found"}`)
			return
		}
		switch {
		case len(parts) == 2:
			f.users[id] = parts[1]
			jsonOut(w, 200, `{"code":0}`)
		case r.Method == "PUT":
			jsonOut(w, 200, `{"code":0}`)
		case r.Method == "DELETE":
			delete(f.users, id)
			jsonOut(w, 200, `{"code":0}`)
		}
	default:
		jsonOut(w, 404, `{}`)
	}
}

func TestZohoLifecycle(t *testing.T) {
	f := &fakeZoho{t: t, users: map[string]string{}, emails: map[string]string{}}
	srv := newSrv(t, f)
	p := harnesses()[5].build(t, testOpts(srv))
	ctx := ctx5(t)
	if p.Capabilities().Groups {
		t.Fatal("zoho has no groups")
	}
	if err := p.Test(ctx); err != nil || !f.orgSeen {
		t.Fatal(err, f.orgSeen)
	}
	u := testUser
	u.Items = []AccessItem{{Kind: "role", Ref: "admin"}}
	r, err := p.CreateUser(ctx, u)
	if err != nil || r.Status != StatusCreated || r.ExternalID != "770" {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.CreateUser(ctx, u); err != nil || r.Status != StatusExists {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.ActivateUser(ctx, u); err != nil || f.users["770"] != "active" {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.ActivateUser(ctx, u); err != nil || r.Status != StatusActive { // no second call needed
		t.Fatal(err)
	}
	if r, err = p.SuspendUser(ctx, u); err != nil || f.users["770"] != "inactive" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = p.UpdateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if _, err = p.AddToGroup(ctx, u, GroupRef{ID: "x"}); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err = p.RemoveFromGroup(ctx, u, GroupRef{ID: "x"}); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err = p.ListGroups(ctx); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if r, err = p.DeleteUser(ctx, u); err != nil || r.Status != StatusDeleted {
			t.Fatalf("%+v %v", r, err)
		}
	}
	// logical error codes in a 200 body map into the taxonomy
	if _, err = p.UpdateUser(ctx, UserSpec{Email: "ghost@acme.com"}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	// create race: lookup misses, POST says it exists, lookup still misses
	if _, err = p.CreateUser(ctx, UserSpec{Email: "race@acme.com"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("got %v", err)
	}
	u.Items = []AccessItem{{Kind: "role", Ref: "bogus"}}
	u.Email = "new@acme.com"
	if _, err = p.CreateUser(ctx, u); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestZohoConfigAndCodes(t *testing.T) {
	for _, c := range []ZohoConfig{{}, {ClientID: "a", ClientSecret: "b", RefreshToken: "c"}, {ClientID: "a", ClientSecret: "b", RefreshToken: "c", OrganizationID: "1", DataCenter: "evil.com"}} {
		if _, err := NewZoho(c); err == nil {
			t.Errorf("%+v", c)
		}
	}
	p, err := NewZoho(ZohoConfig{ClientID: "a", ClientSecret: "bbbb", RefreshToken: "cccc", OrganizationID: "1", DataCenter: "eu"})
	if err != nil {
		t.Fatal(err)
	}
	z := p.(*zoho)
	if z.api != "https://www.zohoapis.eu" || z.auth != "https://accounts.zoho.eu" {
		t.Fatal(z.api, z.auth)
	}
	srv := newSrv(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			jsonOut(w, 200, tokenJSON)
			return
		}
		jsonOut(w, 200, `{"code":`+r.URL.Query().Get("c")+`,"message":"m"}`)
	}))
	_ = srv
	for code, want := range map[int]error{57: ErrAuth, 1002: ErrNotFound, 1001: ErrConflict, 44: ErrRateLimited, 99: ErrInvalid} {
		code, want := code, want
		s := newSrv(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/token") {
				jsonOut(w, 200, tokenJSON)
				return
			}
			jsonOut(w, 200, `{"code":`+strconv.Itoa(code)+`,"message":"m"}`)
		}))
		zp, _ := NewZoho(ZohoConfig{ClientID: "a", ClientSecret: "bbbb", RefreshToken: "cccc", OrganizationID: "1", Options: testOpts(s)})
		if err := zp.Test(ctx5(t)); !errors.Is(err, want) {
			t.Errorf("code %d: %v", code, err)
		}
	}
}

// ---- Microsoft 365 ----

type fakeGraph struct {
	users          map[string]map[string]any
	groups         map[string]map[string]bool
	licenses       map[string][]string
	rejectGroupDup bool
}

func (f *fakeGraph) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if strings.HasSuffix(p, "/oauth2/v2.0/token") {
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("scope") != "https://graph.microsoft.com/.default" || !strings.Contains(p, tenantGUID) {
			jsonOut(w, 400, `{"error":"invalid_request"}`)
			return
		}
		jsonOut(w, 200, tokenJSON)
		return
	}
	if r.Header.Get("Authorization") != "Bearer tok-abc-123456" {
		jsonOut(w, 401, `{"error":{"code":"InvalidAuthenticationToken"}}`)
		return
	}
	p = strings.TrimPrefix(p, "/v1.0")
	switch {
	case r.Method == "GET" && p == "/users":
		jsonOut(w, 200, `{"value":[]}`)
	case r.Method == "POST" && p == "/users":
		b := readBody(r)
		upn := b["userPrincipalName"].(string)
		if _, ok := f.users[upn]; ok {
			jsonOut(w, 400, `{"error":{"code":"Request_BadRequest","message":"Another object with the same value for property userPrincipalName already exists."}}`)
			return
		}
		pp := b["passwordProfile"].(map[string]any)
		if b["accountEnabled"] != false || pp["forceChangePasswordNextSignIn"] != true || len(pp["password"].(string)) < 16 {
			jsonOut(w, 400, `{"error":{"message":"policy"}}`)
			return
		}
		f.users[upn] = map[string]any{"id": "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", "accountEnabled": false}
		jsonOut(w, 201, `{"id":"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"}`)
	case strings.HasSuffix(p, "/assignLicense"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/users/"), "/assignLicense")
		b := readBody(r)
		if add := b["addLicenses"].([]any); len(add) > 0 {
			f.licenses[id] = append(f.licenses[id], add[0].(map[string]any)["skuId"].(string))
		}
		if rem := b["removeLicenses"].([]any); len(rem) > 0 {
			f.licenses[id] = nil
		}
		jsonOut(w, 200, `{}`)
	case strings.HasPrefix(p, "/groups/") && strings.HasSuffix(p, "/members/$ref") && r.Method == "POST":
		gid := strings.TrimSuffix(strings.TrimPrefix(p, "/groups/"), "/members/$ref")
		uid := readBody(r)["@odata.id"].(string)
		uid = uid[strings.LastIndex(uid, "/")+1:]
		if f.groups[gid] == nil {
			f.groups[gid] = map[string]bool{}
		}
		if f.groups[gid][uid] {
			jsonOut(w, 400, `{"error":{"message":"One or more added object references already exist for the following modified properties: 'members'."}}`)
			return
		}
		f.groups[gid][uid] = true
		w.WriteHeader(204)
	case strings.HasPrefix(p, "/groups/") && strings.HasSuffix(p, "/$ref") && r.Method == "DELETE":
		parts := strings.Split(strings.TrimPrefix(p, "/groups/"), "/")
		if !f.groups[parts[0]][parts[2]] {
			jsonOut(w, 404, `{}`)
			return
		}
		delete(f.groups[parts[0]], parts[2])
		w.WriteHeader(204)
	case r.Method == "GET" && p == "/groups":
		if r.URL.Query().Get("page") == "" {
			jsonOut(w, 200, `{"value":[{"id":"g1","displayName":"Eng"}],"@odata.nextLink":"https://`+r.Host+`/v1.0/groups?page=2"}`)
			return
		}
		jsonOut(w, 200, `{"value":[{"id":"g2","displayName":"Fin"}]}`)
	case strings.HasPrefix(p, "/users/"):
		key := strings.TrimPrefix(p, "/users/")
		u, ok := f.users[key]
		if !ok {
			jsonOut(w, 404, `{"error":{"code":"Request_ResourceNotFound"}}`)
			return
		}
		switch r.Method {
		case "GET":
			jsonOut(w, 200, `{"id":"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee","accountEnabled":false}`)
		case "PATCH":
			if v, ok := readBody(r)["accountEnabled"].(bool); ok {
				u["accountEnabled"] = v
			}
			w.WriteHeader(204)
		case "DELETE":
			delete(f.users, key)
			w.WriteHeader(204)
		}
	default:
		jsonOut(w, 404, `{}`)
	}
}

func TestMicrosoftLifecycle(t *testing.T) {
	f := &fakeGraph{users: map[string]map[string]any{}, groups: map[string]map[string]bool{}, licenses: map[string][]string{}}
	srv := newSrv(t, f)
	p := harnesses()[6].build(t, testOpts(srv))
	ctx := ctx5(t)
	if err := p.Test(ctx); err != nil {
		t.Fatal(err)
	}
	const sku = "6fd2c87f-b296-42f0-b197-1e91e994b900"
	u := testUser
	u.Items = []AccessItem{{Kind: "license", Ref: sku}}
	r, err := p.CreateUser(ctx, u)
	if err != nil || r.Status != StatusCreated || r.ExternalID != "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee" {
		t.Fatalf("%+v %v", r, err)
	}
	if len(f.licenses[r.ExternalID]) != 1 || f.licenses[r.ExternalID][0] != sku {
		t.Fatal(f.licenses)
	}
	if r, err = p.CreateUser(ctx, u); err != nil || r.Status != StatusExists {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.ActivateUser(ctx, u); err != nil || f.users[u.Email]["accountEnabled"] != true {
		t.Fatalf("%+v %v", r, err)
	}
	if r, err = p.SuspendUser(ctx, u); err != nil || f.users[u.Email]["accountEnabled"] != false {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err = p.UpdateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	g := GroupRef{ID: "g1"}
	for i := 0; i < 2; i++ { // second add: Graph 400 "already exist" is success
		if _, err = p.AddToGroup(ctx, u, g); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if _, err = p.RemoveFromGroup(ctx, u, g); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = p.RemoveFromGroup(ctx, UserSpec{Email: "ghost@acme.com"}, g); err != nil {
		t.Fatalf("unknown user is not a member: %v", err)
	}
	if _, err = p.AddToGroup(ctx, UserSpec{Email: "ghost@acme.com"}, g); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = p.AddToGroup(ctx, u, GroupRef{}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	// license as group target
	if _, err = p.RemoveFromGroup(ctx, u, GroupRef{ID: sku, Kind: "license"}); err != nil {
		t.Fatal(err)
	}
	if _, err = p.AddToGroup(ctx, u, GroupRef{ID: sku, Kind: "license"}); err != nil {
		t.Fatal(err)
	}
	if _, err = p.AddToGroup(ctx, u, GroupRef{ID: "not-a-guid", Kind: "license"}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	gs, err := p.ListGroups(ctx)
	if err != nil || len(gs) != 2 || gs[1].ID != "g2" {
		t.Fatal(gs, err)
	}
	for i := 0; i < 2; i++ {
		if r, err = p.DeleteUser(ctx, u); err != nil || r.Status != StatusDeleted {
			t.Fatalf("%+v %v", r, err)
		}
	}
	bad := u
	bad.Items = []AccessItem{{Kind: "license", Ref: "nope"}}
	bad.Email = "bad@acme.com"
	if _, err = p.CreateUser(ctx, bad); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestMicrosoftConfig(t *testing.T) {
	for _, c := range []MicrosoftConfig{{}, {ClientID: "a", ClientSecret: "b", TenantID: "nope"}} {
		if _, err := NewMicrosoft(c); err == nil {
			t.Errorf("%+v", c)
		}
	}
	p, err := NewMicrosoft(MicrosoftConfig{ClientID: "a", ClientSecret: "bbbb", TenantID: tenantGUID})
	if err != nil {
		t.Fatal(err)
	}
	if m := p.(*microsoft); m.api != "https://graph.microsoft.com/v1.0" || m.login != "https://login.microsoftonline.com" {
		t.Fatal(m.api, m.login)
	}
	if nickname("###@x.com") != "user" || nickname("Ada.Obi@x.com") != "ada.obi" {
		t.Fatal("nickname")
	}
}
