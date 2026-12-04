package providers

import (
	"context"
	"net/url"
	"strings"
)

// AtlassianConfig configures Jira/Atlassian Cloud via SCIM and the org admin API.
type AtlassianConfig struct {
	OrgID       string // organization id for the admin API
	DirectoryID string // SCIM directory id
	SCIMToken   string // bearer token from the identity provider setup (secret)
	AdminToken  string // org admin API key (secret); optional, enables suspend-access/delete
	Options
}

type atlassian struct {
	c    *client
	cfg  AtlassianConfig
	base string
}

const (
	scimUserSchema = "urn:ietf:params:scim:schemas:core:2.0:User"
	scimPatchOp    = "urn:ietf:params:scim:api:messages:2.0:PatchOp"
)

// NewAtlassian builds the Jira/Atlassian provider.
func NewAtlassian(cfg AtlassianConfig) (Provider, error) {
	if err := requireSecret("jira", map[string]string{"scim_token": cfg.SCIMToken}, "scim_token"); err != nil {
		return nil, err
	}
	if cfg.DirectoryID == "" {
		return nil, newErr(ErrInvalid, "jira", "config", "directory id required")
	}
	if cfg.AdminToken != "" && cfg.OrgID == "" {
		return nil, newErr(ErrInvalid, "jira", "config", "org id required with admin token")
	}
	c, _ := newClient("jira", []string{"api.atlassian.com"}, cfg.Options, cfg.SCIMToken, cfg.AdminToken)
	base, err := c.origin("https://api.atlassian.com")
	if err != nil {
		return nil, err
	}
	return &atlassian{c: c, cfg: cfg, base: base}, nil
}

func (a *atlassian) Name() string               { return "jira" }
func (a *atlassian) Capabilities() Capabilities { return Full() }

func (a *atlassian) scimURL(p string) string {
	return a.base + "/scim/directory/" + esc(a.cfg.DirectoryID) + p
}

func (a *atlassian) adminURL(p string) string {
	return a.base + "/admin/v1/orgs/" + esc(a.cfg.OrgID) + "/directories/" + esc(a.dir()) + p
}

func (a *atlassian) dir() string { return "-" }

func (a *atlassian) scim(ctx context.Context, op, method, p string, in, out any) (*response, error) {
	r, err := jsonReq(op, method, a.scimURL(p), in)
	if err != nil {
		return nil, err
	}
	r.noAuth = true
	r.headers["Authorization"] = "Bearer " + a.cfg.SCIMToken
	return a.c.callReq(ctx, r, out)
}

func (a *atlassian) admin(ctx context.Context, op, method, p string) error {
	r := request{op: op, method: method, url: a.adminURL(p), noAuth: true,
		headers: map[string]string{"Authorization": "Bearer " + a.cfg.AdminToken}}
	_, err := a.c.callReq(ctx, r, nil)
	return err
}

func (a *atlassian) find(ctx context.Context, op string, u UserSpec) (string, error) {
	if u.ExternalID != "" {
		return u.ExternalID, nil
	}
	var l scimList
	q := url.Values{"filter": {`userName eq "` + scimEscape(u.Email) + `"`}}
	if _, err := a.scim(ctx, op, "GET", "/Users?"+q.Encode(), nil, &l); err != nil {
		return "", err
	}
	switch len(l.Resources) {
	case 0:
		return "", newErr(ErrNotFound, "jira", op, "user not found")
	case 1:
	default: // userName is unique in a directory: several hits mean the answer cannot be trusted
		return "", newErr(ErrConflict, "jira", op, "several users match the email")
	}
	r := l.Resources[0]
	if r.ID == "" || !strings.EqualFold(r.UserName, u.Email) {
		return "", newErr(ErrNotFound, "jira", op, "user not found")
	}
	return r.ID, nil
}

func (a *atlassian) Test(ctx context.Context) error {
	_, err := a.scim(ctx, "test", "GET", "/Users?count=1", nil, nil)
	return err
}

func (a *atlassian) CreateUser(ctx context.Context, u UserSpec) (Result, error) {
	if err := u.Validate(); err != nil {
		return Result{}, withOp(err, "jira", "create")
	}
	first, last := u.Names()
	body := map[string]any{
		"schemas": []string{scimUserSchema}, "userName": u.Email, "displayName": u.FullName(), "active": false,
		"name":   map[string]string{"givenName": first, "familyName": last, "formatted": u.FullName()},
		"emails": []map[string]any{{"value": u.Email, "primary": true, "type": "work"}},
		"title":  u.Title,
	}
	var out scimUser
	_, err := a.scim(ctx, "create", "POST", "/Users", body, &out)
	if err == nil {
		return Result{ExternalID: out.ID, Status: StatusCreated}, nil
	}
	if isKind(err, ErrConflict) {
		id, ferr := a.find(ctx, "create", UserSpec{Email: u.Email})
		if ferr != nil {
			return Result{}, ferr
		}
		return Result{ExternalID: id, Status: StatusExists}, nil
	}
	return Result{}, err
}

func (a *atlassian) patch(ctx context.Context, op string, u UserSpec, ops []map[string]any, st Status) (Result, error) {
	id, err := a.find(ctx, op, u)
	if err != nil {
		return Result{}, err
	}
	if _, err := a.scim(ctx, op, "PATCH", "/Users/"+esc(id), map[string]any{"schemas": []string{scimPatchOp}, "Operations": ops}, nil); err != nil {
		return Result{}, err
	}
	return Result{ExternalID: id, Status: st}, nil
}

func (a *atlassian) UpdateUser(ctx context.Context, u UserSpec) (Result, error) {
	return a.patch(ctx, "update", u, []map[string]any{
		{"op": "replace", "path": "displayName", "value": u.FullName()},
		{"op": "replace", "path": "title", "value": u.Title},
	}, StatusUpdated)
}

func (a *atlassian) toggle(ctx context.Context, op string, u UserSpec, active bool, st Status) (Result, error) {
	if a.cfg.AdminToken != "" {
		id, err := a.find(ctx, op, u)
		if err != nil {
			return Result{}, err
		}
		p := "/users/" + esc(id) + "/suspend-access"
		if active {
			p = "/users/" + esc(id) + "/restore-access"
		}
		if err := a.admin(ctx, op, "POST", p); err != nil {
			return Result{}, err
		}
		if active { // keep the SCIM record in step
			_, _ = a.patch(ctx, op, UserSpec{ExternalID: id}, []map[string]any{{"op": "replace", "path": "active", "value": true}}, st)
		}
		return Result{ExternalID: id, Status: st}, nil
	}
	return a.patch(ctx, op, u, []map[string]any{{"op": "replace", "path": "active", "value": active}}, st)
}

func (a *atlassian) SuspendUser(ctx context.Context, u UserSpec) (Result, error) {
	return a.toggle(ctx, "suspend", u, false, StatusSuspended)
}

func (a *atlassian) ActivateUser(ctx context.Context, u UserSpec) (Result, error) {
	return a.toggle(ctx, "activate", u, true, StatusActive)
}

func (a *atlassian) DeleteUser(ctx context.Context, u UserSpec) (Result, error) {
	id, err := a.find(ctx, "delete", u)
	if err != nil {
		if isKind(err, ErrNotFound) {
			return Result{Status: StatusDeleted}, nil
		}
		return Result{}, err
	}
	if a.cfg.AdminToken != "" {
		err = a.admin(ctx, "delete", "DELETE", "/users/"+esc(id))
	} else {
		_, err = a.scim(ctx, "delete", "DELETE", "/Users/"+esc(id), nil, nil)
	}
	if err != nil && !isKind(err, ErrNotFound) {
		return Result{}, err
	}
	return Result{ExternalID: id, Status: StatusDeleted}, nil
}

func (a *atlassian) member(ctx context.Context, op string, u UserSpec, g GroupRef, remove bool) (Result, error) {
	if g.ID == "" {
		return Result{}, newErr(ErrInvalid, "jira", op, "group id required")
	}
	id, err := a.find(ctx, op, u)
	if err != nil {
		return Result{}, err
	}
	o := map[string]any{"op": "add", "path": "members", "value": []map[string]string{{"value": id}}}
	st := StatusAdded
	if remove {
		o = map[string]any{"op": "remove", "path": `members[value eq "` + scimEscape(id) + `"]`}
		st = StatusRemoved
	}
	_, err = a.scim(ctx, op, "PATCH", "/Groups/"+esc(g.ID), map[string]any{"schemas": []string{scimPatchOp}, "Operations": []any{o}}, nil)
	if err != nil && !(remove && isKind(err, ErrNotFound)) && !(!remove && isKind(err, ErrConflict)) {
		return Result{}, err
	}
	return Result{ExternalID: g.ID, Status: st}, nil
}

func (a *atlassian) AddToGroup(ctx context.Context, u UserSpec, g GroupRef) (Result, error) {
	return a.member(ctx, "add_group", u, g, false)
}

func (a *atlassian) RemoveFromGroup(ctx context.Context, u UserSpec, g GroupRef) (Result, error) {
	return a.member(ctx, "remove_group", u, g, true)
}

func (a *atlassian) ListGroups(ctx context.Context) ([]GroupRef, error) {
	var l scimList
	if _, err := a.scim(ctx, "list_groups", "GET", "/Groups?count=100", nil, &l); err != nil {
		return nil, err
	}
	out := make([]GroupRef, 0, len(l.Resources))
	for _, r := range l.Resources {
		out = append(out, GroupRef{ID: r.ID, Name: r.DisplayName, Kind: "group"})
	}
	return out, nil
}

// FindAccount returns the Atlassian account id for an email (SCIM user search by userName). Read-only.
func (a *atlassian) FindAccount(ctx context.Context, email string) (string, bool, error) {
	if err := (UserSpec{Email: email}).Validate(); err != nil {
		return "", false, withOp(err, "jira", "find")
	}
	id, err := a.find(ctx, "find", UserSpec{Email: email})
	if err != nil {
		if isKind(err, ErrNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	return id, id != "", nil
}
