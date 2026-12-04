package providers

import (
	"context"
	"net/url"
	"strings"
)

// SlackConfig configures Slack (SCIM v1 plus admin.* Web API methods).
type SlackConfig struct {
	Token  string // user token with the admin scope (secret)
	TeamID string // workspace/org id, required for Mode "admin"
	// Mode "scim" (default) uses SCIM v1 for lifecycle. Mode "admin" uses
	// admin.users.invite / admin.users.remove (Enterprise Grid) for create/delete.
	Mode string
	Options
}

type slack struct {
	c    *client
	cfg  SlackConfig
	scim string
	api  string
}

const slackSchema = "urn:scim:schemas:core:1.0"

// NewSlack builds the Slack provider.
func NewSlack(cfg SlackConfig) (Provider, error) {
	if err := requireSecret("slack", map[string]string{"token": cfg.Token}, "token"); err != nil {
		return nil, err
	}
	if cfg.Mode == "" {
		cfg.Mode = "scim"
	}
	if cfg.Mode != "scim" && cfg.Mode != "admin" {
		return nil, newErr(ErrInvalid, "slack", "config", "mode must be scim or admin")
	}
	if cfg.Mode == "admin" && cfg.TeamID == "" {
		return nil, newErr(ErrInvalid, "slack", "config", "team id required in admin mode")
	}
	c, _ := newClient("slack", []string{"slack.com", "api.slack.com"}, cfg.Options, cfg.Token)
	c.auth = func(context.Context) (string, string, error) { return "Authorization", "Bearer " + cfg.Token, nil }
	s := &slack{c: c, cfg: cfg}
	var err error
	if cfg.BaseURL != "" {
		base, e := c.origin("")
		if e != nil {
			return nil, e
		}
		s.scim, s.api = base+"/scim/v1", base+"/api"
		return s, nil
	}
	if s.scim, err = c.origin("https://api.slack.com"); err != nil {
		return nil, err
	}
	s.scim += "/scim/v1"
	s.api = "https://slack.com/api"
	return s, nil
}

func (s *slack) Name() string               { return "slack" }
func (s *slack) Capabilities() Capabilities { return Full() }

func slackKind(code string) error {
	switch code {
	case "invalid_auth", "not_authed", "token_revoked", "token_expired", "account_inactive", "missing_scope",
		"not_allowed_token_type", "no_permission", "org_login_required", "access_denied", "not_an_admin", "team_access_not_granted":
		return ErrAuth
	case "ratelimited", "rate_limited":
		return ErrRateLimited
	case "user_not_found", "users_not_found", "channel_not_found", "team_not_found", "not_found":
		return ErrNotFound
	case "already_in_team", "already_invited", "already_in_channel", "user_already_exists":
		return ErrConflict
	case "fatal_error", "internal_error", "service_unavailable", "request_timeout", "ekm_access_denied":
		return ErrTransient
	}
	return ErrInvalid
}

// web calls a Web API method; Slack reports failures as 200 + {ok:false}.
func (s *slack) web(ctx context.Context, op, method string, in map[string]any, out any) error {
	var env struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	r, err := jsonReq(op, "POST", s.api+"/"+method, in)
	if err != nil {
		return err
	}
	resp, err := s.c.callReq(ctx, r, &env)
	if err != nil {
		return err
	}
	if !env.OK {
		return &Error{Kind: slackKind(env.Error), Provider: "slack", Op: op, HTTPStatus: resp.status, Msg: s.c.snippet([]byte(env.Error))}
	}
	if out != nil {
		return withOp(resp.decode(out), "slack", op)
	}
	return nil
}

func (s *slack) Test(ctx context.Context) error { return s.web(ctx, "test", "auth.test", nil, nil) }

type scimUser struct {
	ID       string `json:"id"`
	UserName string `json:"userName"`
	Active   *bool  `json:"active"`
}

type scimList struct {
	Resources []struct {
		ID          string `json:"id"`
		UserName    string `json:"userName"`
		DisplayName string `json:"displayName"`
	} `json:"Resources"`
}

func (s *slack) find(ctx context.Context, op string, u UserSpec) (string, error) {
	if u.ExternalID != "" {
		return u.ExternalID, nil
	}
	var l scimList
	q := url.Values{"filter": {`userName eq "` + scimEscape(scimUserName(u.Email)) + `"`}}
	if _, err := s.c.call(ctx, op, "GET", s.scim+"/Users?"+q.Encode(), nil, &l); err != nil {
		return "", err
	}
	if len(l.Resources) > 0 {
		return l.Resources[0].ID, nil
	}
	// Accounts created elsewhere may use another handle: fall back to the email lookup.
	var out struct {
		OK   bool `json:"ok"`
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		Error string `json:"error"`
	}
	r := request{op: op, method: "GET", url: s.api + "/users.lookupByEmail?email=" + url.QueryEscape(u.Email), headers: map[string]string{}}
	if _, err := s.c.callReq(ctx, r, &out); err != nil {
		return "", err
	}
	if !out.OK || out.User.ID == "" {
		return "", newErr(ErrNotFound, "slack", op, "user not found")
	}
	return out.User.ID, nil
}

func scimEscape(s string) string { return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) }

func (s *slack) CreateUser(ctx context.Context, u UserSpec) (Result, error) {
	if err := u.Validate(); err != nil {
		return Result{}, withOp(err, "slack", "create")
	}
	if s.cfg.Mode == "admin" {
		in := map[string]any{"team_id": s.cfg.TeamID, "email": u.Email, "channel_ids": itemRefs(u.Items, "channel"), "real_name": u.FullName()}
		err := s.web(ctx, "create", "admin.users.invite", in, nil)
		if err != nil && !isKind(err, ErrConflict) {
			return Result{}, err
		}
		st := StatusCreated
		if err != nil {
			st = StatusExists
		}
		return Result{ExternalID: u.ExternalID, Status: st}, nil
	}
	first, last := u.Names()
	body := map[string]any{
		"schemas": []string{slackSchema}, "userName": scimUserName(u.Email), "displayName": u.FullName(),
		"name": map[string]string{"givenName": first, "familyName": last}, "title": u.Title, "active": false,
		"emails": []map[string]any{{"value": u.Email, "primary": true}},
	}
	var out scimUser
	_, err := s.c.call(ctx, "create", "POST", s.scim+"/Users", body, &out)
	if err == nil {
		return Result{ExternalID: out.ID, Status: StatusCreated}, nil
	}
	if isKind(err, ErrConflict) {
		id, ferr := s.find(ctx, "create", u)
		if ferr != nil {
			return Result{}, ferr
		}
		return Result{ExternalID: id, Status: StatusExists}, nil
	}
	return Result{}, err
}

func scimUserName(email string) string {
	n := email
	if i := strings.IndexByte(n, '@'); i > 0 {
		n = n[:i]
	}
	return strings.ToLower(n)
}

func itemRefs(items []AccessItem, kind string) []string {
	var r []string
	for _, i := range items {
		if i.Kind == kind {
			r = append(r, i.Ref)
		}
	}
	return r
}

func (s *slack) patchUser(ctx context.Context, op string, u UserSpec, body map[string]any, st Status) (Result, error) {
	id, err := s.find(ctx, op, u)
	if err != nil {
		return Result{}, err
	}
	body["schemas"] = []string{slackSchema}
	if _, err := s.c.call(ctx, op, "PATCH", s.scim+"/Users/"+esc(id), body, nil); err != nil {
		return Result{}, err
	}
	return Result{ExternalID: id, Status: st}, nil
}

func (s *slack) UpdateUser(ctx context.Context, u UserSpec) (Result, error) {
	first, last := u.Names()
	return s.patchUser(ctx, "update", u, map[string]any{
		"displayName": u.FullName(), "title": u.Title, "name": map[string]string{"givenName": first, "familyName": last},
	}, StatusUpdated)
}

func (s *slack) SuspendUser(ctx context.Context, u UserSpec) (Result, error) {
	return s.patchUser(ctx, "suspend", u, map[string]any{"active": false}, StatusSuspended)
}

func (s *slack) ActivateUser(ctx context.Context, u UserSpec) (Result, error) {
	return s.patchUser(ctx, "activate", u, map[string]any{"active": true}, StatusActive)
}

func (s *slack) DeleteUser(ctx context.Context, u UserSpec) (Result, error) {
	id, err := s.find(ctx, "delete", u)
	if err != nil {
		if isKind(err, ErrNotFound) {
			return Result{Status: StatusDeleted}, nil
		}
		return Result{}, err
	}
	if s.cfg.Mode == "admin" {
		err = s.web(ctx, "delete", "admin.users.remove", map[string]any{"team_id": s.cfg.TeamID, "user_id": id}, nil)
	} else {
		_, err = s.c.call(ctx, "delete", "DELETE", s.scim+"/Users/"+esc(id), nil, nil) // deactivates
	}
	if err != nil && !isKind(err, ErrNotFound) {
		return Result{}, err
	}
	return Result{ExternalID: id, Status: StatusDeleted}, nil
}

func (s *slack) member(ctx context.Context, op string, u UserSpec, g GroupRef, remove bool) (Result, error) {
	if g.ID == "" {
		return Result{}, newErr(ErrInvalid, "slack", op, "group id required")
	}
	id, err := s.find(ctx, op, u)
	if err != nil {
		return Result{}, err
	}
	if g.Kind == "channel" {
		method, key, in := "conversations.invite", "users", map[string]any{"channel": g.ID}
		if remove {
			method, key = "conversations.kick", "user"
			in[key] = id
		} else {
			in[key] = id
		}
		if err := s.web(ctx, op, method, in, nil); err != nil {
			if isKind(err, ErrConflict) || (remove && isKind(err, ErrNotFound)) {
				return Result{ExternalID: g.ID, Status: map[bool]Status{true: StatusRemoved, false: StatusAdded}[remove]}, nil
			}
			return Result{}, err
		}
		return Result{ExternalID: g.ID, Status: map[bool]Status{true: StatusRemoved, false: StatusAdded}[remove]}, nil
	}
	m := map[string]any{"value": id}
	if remove {
		m["operation"] = "delete"
	}
	body := map[string]any{"schemas": []string{slackSchema}, "members": []any{m}}
	if _, err := s.c.call(ctx, op, "PATCH", s.scim+"/Groups/"+esc(g.ID), body, nil); err != nil {
		if remove && isKind(err, ErrNotFound) {
			return Result{ExternalID: g.ID, Status: StatusRemoved}, nil
		}
		return Result{}, err
	}
	return Result{ExternalID: g.ID, Status: map[bool]Status{true: StatusRemoved, false: StatusAdded}[remove]}, nil
}

func (s *slack) AddToGroup(ctx context.Context, u UserSpec, g GroupRef) (Result, error) {
	return s.member(ctx, "add_group", u, g, false)
}

func (s *slack) RemoveFromGroup(ctx context.Context, u UserSpec, g GroupRef) (Result, error) {
	return s.member(ctx, "remove_group", u, g, true)
}

func (s *slack) ListGroups(ctx context.Context) ([]GroupRef, error) {
	var l scimList
	if _, err := s.c.call(ctx, "list_groups", "GET", s.scim+"/Groups?count=200", nil, &l); err != nil {
		return nil, err
	}
	out := make([]GroupRef, 0, len(l.Resources))
	for _, r := range l.Resources {
		out = append(out, GroupRef{ID: r.ID, Name: r.DisplayName, Kind: "group"})
	}
	return out, nil
}

// FindAccount returns the Slack user id for an email (users.lookupByEmail). Read-only.
func (s *slack) FindAccount(ctx context.Context, email string) (string, bool, error) {
	if err := (UserSpec{Email: email}).Validate(); err != nil {
		return "", false, withOp(err, "slack", "find")
	}
	var out struct {
		OK   bool `json:"ok"`
		User struct {
			ID      string `json:"id"`
			Profile struct {
				Email string `json:"email"`
			} `json:"profile"`
		} `json:"user"`
		Error string `json:"error"`
	}
	r := request{op: "find", method: "GET", url: s.api + "/users.lookupByEmail?email=" + url.QueryEscape(email), headers: map[string]string{}}
	resp, err := s.c.callReq(ctx, r, &out)
	if err != nil {
		if isKind(err, ErrNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	if !out.OK {
		k := slackKind(out.Error)
		if k == ErrNotFound {
			return "", false, nil
		}
		return "", false, &Error{Kind: k, Provider: "slack", Op: "find", HTTPStatus: resp.status, Msg: s.c.snippet([]byte(out.Error))}
	}
	// the answer must be about the address we asked for (profile.email), never just "a user"
	if out.User.ID == "" || !strings.EqualFold(out.User.Profile.Email, email) {
		return "", false, nil
	}
	return out.User.ID, true, nil
}
