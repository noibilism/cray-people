package providers

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"net/url"
	"strings"
	"time"
)

// GoogleConfig configures the Google Workspace adapter (Admin SDK Directory API).
type GoogleConfig struct {
	// ServiceAccountJSON is the service account key file contents (secret).
	ServiceAccountJSON string
	// AdminEmail is the super admin the service account impersonates through
	// domain-wide delegation.
	AdminEmail string
	// Domain is the primary domain used when a bare username is given (optional).
	Domain string
	// OrgUnitPath places new users in an OU, default "/".
	OrgUnitPath string
	Options
}

const (
	googleScopeUser  = "https://www.googleapis.com/auth/admin.directory.user"
	googleScopeGroup = "https://www.googleapis.com/auth/admin.directory.group"
)

type google struct {
	c      *client
	cfg    GoogleConfig
	key    *rsa.PrivateKey
	saMail string
	kid    string
	api    string
	auth   string
	tokURI string
	ts     *tokenSource
}

// NewGoogle builds the Google Workspace provider.
func NewGoogle(cfg GoogleConfig) (Provider, error) {
	var sa struct {
		ClientEmail  string `json:"client_email"`
		PrivateKey   string `json:"private_key"`
		PrivateKeyID string `json:"private_key_id"`
		TokenURI     string `json:"token_uri"`
	}
	if err := json.Unmarshal([]byte(cfg.ServiceAccountJSON), &sa); err != nil || sa.ClientEmail == "" || sa.PrivateKey == "" {
		return nil, newErr(ErrAuth, "google", "config", "service account json invalid")
	}
	if strings.TrimSpace(cfg.AdminEmail) == "" {
		return nil, newErr(ErrAuth, "google", "config", "admin email required for domain-wide delegation")
	}
	key, err := parseRSAPrivateKey(sa.PrivateKey)
	if err != nil {
		return nil, newErr(ErrAuth, "google", "config", "service account private key invalid")
	}
	c, _ := newClient("google", []string{"admin.googleapis.com", "oauth2.googleapis.com", "www.googleapis.com"}, cfg.Options, sa.PrivateKey, cfg.ServiceAccountJSON)
	g := &google{c: c, cfg: cfg, key: key, saMail: sa.ClientEmail, kid: sa.PrivateKeyID}
	if g.api, err = c.origin("https://admin.googleapis.com"); err != nil {
		return nil, err
	}
	if cfg.OrgUnitPath == "" {
		g.cfg.OrgUnitPath = "/"
	}
	g.auth = g.api
	if cfg.BaseURL == "" {
		g.auth = "https://oauth2.googleapis.com"
	}
	g.tokURI = g.auth + "/token"
	if sa.TokenURI != "" && cfg.BaseURL == "" {
		if u, perr := url.Parse(sa.TokenURI); perr == nil && validateURL(u, c.allow, false) == nil {
			g.tokURI = sa.TokenURI
		}
	}
	g.ts = &tokenSource{now: c.opt.Now, fetch: g.fetchToken}
	c.useTokens(g.ts, func(t string) (string, string) { return "Authorization", "Bearer " + t })
	return g, nil
}

func (g *google) Name() string               { return "google" }
func (g *google) Capabilities() Capabilities { return Full() }

func (g *google) fetchToken(ctx context.Context) (string, time.Duration, error) {
	now := g.c.opt.Now()
	claims := map[string]any{
		"iss": g.saMail, "sub": g.cfg.AdminEmail, "scope": googleScopeUser + " " + googleScopeGroup,
		"aud": g.tokURI, "iat": now.Unix(), "exp": now.Add(55 * time.Minute).Unix(),
	}
	jwt, err := signRS256JWT(g.key, g.kid, claims)
	if err != nil {
		return "", 0, newErr(ErrAuth, "google", "token", "cannot sign assertion")
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {jwt}}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	r := request{op: "token", method: "POST", url: g.tokURI, noAuth: true,
		headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, body: []byte(form.Encode())}
	if _, err := g.c.callReq(ctx, r, &out); err != nil {
		// A 400 invalid_grant from the token endpoint means bad delegation/credentials.
		if isKind(err, ErrInvalid) {
			return "", 0, &Error{Kind: ErrAuth, Provider: "google", Op: "token", Msg: "token exchange rejected"}
		}
		return "", 0, err
	}
	if out.AccessToken == "" {
		return "", 0, newErr(ErrAuth, "google", "token", "empty access token")
	}
	g.c.addSecret(out.AccessToken)
	return out.AccessToken, time.Duration(out.ExpiresIn) * time.Second, nil
}

func appendUnique(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	if len(s) > 32 {
		s = s[1:]
	}
	return append(s, v)
}

func (g *google) u(path string) string { return g.api + "/admin/directory/v1" + path }

func (g *google) Test(ctx context.Context) error {
	_, err := g.c.call(ctx, "test", "GET", g.u("/users?customer=my_customer&maxResults=1&fields=users(id)"), nil, nil)
	return err
}

type gUser struct {
	ID           string   `json:"id"`
	PrimaryEmail string   `json:"primaryEmail"`
	Aliases      []string `json:"aliases"`
	Suspended    bool     `json:"suspended"`
}

// hasEmail reports whether email is the user's primary address or one of its aliases (never true for an empty email).
func (u *gUser) hasEmail(email string) bool {
	if email == "" {
		return false
	}
	if strings.EqualFold(u.PrimaryEmail, email) {
		return true
	}
	for _, a := range u.Aliases {
		if strings.EqualFold(a, email) {
			return true
		}
	}
	return false
}

func (g *google) get(ctx context.Context, op, email string) (*gUser, error) {
	var u gUser
	_, err := g.c.call(ctx, op, "GET", g.u("/users/"+esc(email)), nil, &u)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (g *google) body(u UserSpec, suspended *bool) map[string]any {
	first, last := u.Names()
	b := map[string]any{
		"name":        map[string]string{"givenName": first, "familyName": last},
		"orgUnitPath": g.cfg.OrgUnitPath,
	}
	if u.Title != "" || u.Department != "" {
		b["organizations"] = []map[string]any{{"title": u.Title, "department": u.Department, "primary": true}}
	}
	if suspended != nil {
		b["suspended"] = *suspended
	}
	return b
}

func (g *google) CreateUser(ctx context.Context, u UserSpec) (Result, error) {
	if err := u.Validate(); err != nil {
		return Result{}, withOp(err, "google", "create")
	}
	b := g.body(u, ptr(true)) // created suspended, activated by the planner
	b["primaryEmail"] = u.Email
	b["password"] = randomPassword()
	b["changePasswordAtNextLogin"] = true
	var out gUser
	_, err := g.c.call(ctx, "create", "POST", g.u("/users"), b, &out)
	if err == nil {
		return Result{ExternalID: out.ID, Status: StatusCreated}, nil
	}
	if isKind(err, ErrConflict) {
		ex, gerr := g.get(ctx, "create", u.Email)
		if gerr != nil {
			return Result{}, gerr
		}
		return Result{ExternalID: ex.ID, Status: StatusExists}, nil
	}
	return Result{}, err
}

func (g *google) UpdateUser(ctx context.Context, u UserSpec) (Result, error) {
	var out gUser
	_, err := g.c.call(ctx, "update", "PATCH", g.u("/users/"+esc(u.Email)), g.body(u, nil), &out)
	if err != nil {
		return Result{}, err
	}
	return Result{ExternalID: out.ID, Status: StatusUpdated}, nil
}

func (g *google) setSuspended(ctx context.Context, op string, u UserSpec, s bool, st Status) (Result, error) {
	var out gUser
	_, err := g.c.call(ctx, op, "PATCH", g.u("/users/"+esc(u.Email)), map[string]any{"suspended": s}, &out)
	if err != nil {
		return Result{}, err
	}
	return Result{ExternalID: out.ID, Status: st}, nil
}

func (g *google) SuspendUser(ctx context.Context, u UserSpec) (Result, error) {
	return g.setSuspended(ctx, "suspend", u, true, StatusSuspended)
}

func (g *google) ActivateUser(ctx context.Context, u UserSpec) (Result, error) {
	return g.setSuspended(ctx, "activate", u, false, StatusActive)
}

func (g *google) DeleteUser(ctx context.Context, u UserSpec) (Result, error) {
	_, err := g.c.call(ctx, "delete", "DELETE", g.u("/users/"+esc(u.Email)), nil, nil)
	if err != nil && !isKind(err, ErrNotFound) {
		return Result{}, err
	}
	return Result{ExternalID: u.ExternalID, Status: StatusDeleted}, nil
}

func (g *google) AddToGroup(ctx context.Context, u UserSpec, gr GroupRef) (Result, error) {
	if gr.ID == "" {
		return Result{}, newErr(ErrInvalid, "google", "add_group", "group key required")
	}
	_, err := g.c.call(ctx, "add_group", "POST", g.u("/groups/"+esc(gr.ID)+"/members"),
		map[string]string{"email": u.Email, "role": "MEMBER"}, nil)
	if err != nil && !isKind(err, ErrConflict) {
		return Result{}, err
	}
	return Result{ExternalID: gr.ID, Status: StatusAdded}, nil
}

func (g *google) RemoveFromGroup(ctx context.Context, u UserSpec, gr GroupRef) (Result, error) {
	_, err := g.c.call(ctx, "remove_group", "DELETE", g.u("/groups/"+esc(gr.ID)+"/members/"+esc(u.Email)), nil, nil)
	if err != nil && !isKind(err, ErrNotFound) {
		return Result{}, err
	}
	return Result{ExternalID: gr.ID, Status: StatusRemoved}, nil
}

func (g *google) ListGroups(ctx context.Context) ([]GroupRef, error) {
	var out []GroupRef
	page := ""
	for i := 0; i < 20; i++ {
		var r struct {
			Groups []struct {
				ID, Email, Name string
			} `json:"groups"`
			Next string `json:"nextPageToken"`
		}
		path := "/groups?customer=my_customer&maxResults=200"
		if page != "" {
			path += "&pageToken=" + url.QueryEscape(page)
		}
		if _, err := g.c.call(ctx, "list_groups", "GET", g.u(path), nil, &r); err != nil {
			return nil, err
		}
		for _, x := range r.Groups {
			out = append(out, GroupRef{ID: x.Email, Name: x.Name, Kind: "group"})
		}
		if r.Next == "" {
			break
		}
		page = r.Next
	}
	return out, nil
}

// UserExists reports whether the primary email is already taken in the directory.
func (g *google) UserExists(ctx context.Context, email string) (bool, error) {
	if _, err := g.get(ctx, "lookup", email); err != nil {
		if isKind(err, ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// FindAccount returns the Google user id of the primary email (users.get). Read-only.
func (g *google) FindAccount(ctx context.Context, email string) (string, bool, error) {
	if err := (UserSpec{Email: email}).Validate(); err != nil {
		return "", false, withOp(err, "google", "find")
	}
	u, err := g.get(ctx, "find", email)
	if err != nil {
		if isKind(err, ErrNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	if u.ID == "" || !u.hasEmail(email) {
		return "", false, nil
	}
	return u.ID, true, nil
}
