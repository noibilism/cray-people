package providers

import (
	"context"
	"net/url"
	"strings"
	"time"
)

// ZohoConfig configures Zoho Books (users API, OAuth refresh-token flow).
type ZohoConfig struct {
	ClientID       string
	ClientSecret   string // secret
	RefreshToken   string // secret
	OrganizationID string
	// DataCenter is one of com, eu, in, com.au, jp, ca, sa (default com).
	DataCenter string
	Options
}

type zoho struct {
	c    *client
	cfg  ZohoConfig
	api  string
	auth string
	ts   *tokenSource
}

var zohoDCs = map[string]bool{"com": true, "eu": true, "in": true, "com.au": true, "jp": true, "ca": true, "sa": true}

// NewZoho builds the Zoho Books provider.
func NewZoho(cfg ZohoConfig) (Provider, error) {
	if err := requireSecret("zoho", map[string]string{"client_id": cfg.ClientID, "client_secret": cfg.ClientSecret, "refresh_token": cfg.RefreshToken}, "client_id", "client_secret", "refresh_token"); err != nil {
		return nil, err
	}
	if cfg.OrganizationID == "" {
		return nil, newErr(ErrInvalid, "zoho", "config", "organization id required")
	}
	if cfg.DataCenter == "" {
		cfg.DataCenter = "com"
	}
	if !zohoDCs[cfg.DataCenter] {
		return nil, newErr(ErrInvalid, "zoho", "config", "unknown data center")
	}
	dc := cfg.DataCenter
	c, _ := newClient("zoho", []string{"www.zohoapis." + dc, "accounts.zoho." + dc}, cfg.Options, cfg.ClientSecret, cfg.RefreshToken)
	z := &zoho{c: c, cfg: cfg}
	var err error
	if z.api, err = c.origin("https://www.zohoapis." + dc); err != nil {
		return nil, err
	}
	z.auth = "https://accounts.zoho." + dc
	if cfg.BaseURL != "" {
		z.auth = z.api
	}
	z.ts = &tokenSource{now: c.opt.Now, fetch: z.fetchToken}
	c.useTokens(z.ts, func(t string) (string, string) { return "Authorization", "Zoho-oauthtoken " + t })
	return z, nil
}

func (z *zoho) Name() string { return "zoho" }

func (z *zoho) Capabilities() Capabilities {
	c := Full()
	c.Groups, c.ListGroup = false, false
	return c
}

func (z *zoho) fetchToken(ctx context.Context) (string, time.Duration, error) {
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {z.cfg.ClientID}, "client_secret": {z.cfg.ClientSecret}, "refresh_token": {z.cfg.RefreshToken}}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"`
	}
	r := request{op: "token", method: "POST", url: z.auth + "/oauth/v2/token", noAuth: true,
		headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, body: []byte(form.Encode())}
	if _, err := z.c.callReq(ctx, r, &out); err != nil {
		if isKind(err, ErrInvalid) {
			return "", 0, &Error{Kind: ErrAuth, Provider: "zoho", Op: "token", Msg: "token refresh rejected"}
		}
		return "", 0, err
	}
	if out.AccessToken == "" { // Zoho answers 200 with {"error":"invalid_code"}
		return "", 0, &Error{Kind: ErrAuth, Provider: "zoho", Op: "token", Msg: "token refresh failed: " + z.c.snippet([]byte(out.Error))}
	}
	z.c.addSecret(out.AccessToken)
	return out.AccessToken, time.Duration(out.ExpiresIn) * time.Second, nil
}

func (z *zoho) u(path string) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return z.api + "/books/v3" + path + sep + "organization_id=" + url.QueryEscape(z.cfg.OrganizationID)
}

// zohoEnvelope: Zoho returns HTTP 200/201 with code != 0 on logical failures.
type zohoEnvelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Users   []struct {
		UserID string `json:"user_id"`
		Email  string `json:"email"`
		Status string `json:"status"`
	} `json:"users"`
	User struct {
		UserID string `json:"user_id"`
	} `json:"user"`
}

func (z *zoho) call(ctx context.Context, op, method, path string, in any) (*zohoEnvelope, error) {
	var env zohoEnvelope
	if _, err := z.c.call(ctx, op, method, z.u(path), in, &env); err != nil {
		return nil, err
	}
	if env.Code != 0 {
		kind := ErrInvalid
		switch env.Code {
		case 57, 14, 1003:
			kind = ErrAuth
		case 1002, 1004:
			kind = ErrNotFound
		case 1001, 3004:
			kind = ErrConflict
		case 44, 45:
			kind = ErrRateLimited
		}
		return nil, &Error{Kind: kind, Provider: "zoho", Op: op, Msg: z.c.snippet([]byte(env.Message))}
	}
	return &env, nil
}

func (z *zoho) Test(ctx context.Context) error {
	_, err := z.call(ctx, "test", "GET", "/users?per_page=1", nil)
	return err
}

func (z *zoho) lookup(ctx context.Context, op string, u UserSpec) (id, status string, err error) {
	if u.ExternalID != "" {
		return u.ExternalID, "", nil
	}
	env, err := z.call(ctx, op, "GET", "/users?email="+url.QueryEscape(u.Email), nil)
	if err != nil {
		return "", "", err
	}
	for _, x := range env.Users {
		if strings.EqualFold(x.Email, u.Email) {
			return x.UserID, x.Status, nil
		}
	}
	return "", "", newErr(ErrNotFound, "zoho", op, "user not found")
}

func (z *zoho) CreateUser(ctx context.Context, u UserSpec) (Result, error) {
	if err := u.Validate(); err != nil {
		return Result{}, withOp(err, "zoho", "create")
	}
	if id, _, err := z.lookup(ctx, "create", UserSpec{Email: u.Email}); err == nil {
		return Result{ExternalID: id, Status: StatusExists}, nil
	} else if !isKind(err, ErrNotFound) {
		return Result{}, err
	}
	role := u.Role
	for _, it := range u.Items {
		if it.Kind == "role" {
			role = it.Ref
		}
	}
	if role == "" {
		role = "staff"
	}
	env, err := z.call(ctx, "create", "POST", "/users", map[string]any{"name": u.FullName(), "email": u.Email, "user_role": role})
	if err != nil {
		if isKind(err, ErrConflict) {
			if id, _, ferr := z.lookup(ctx, "create", UserSpec{Email: u.Email}); ferr == nil {
				return Result{ExternalID: id, Status: StatusExists}, nil
			}
		}
		return Result{}, err
	}
	// New Zoho users are invited and sit inactive until activated.
	return Result{ExternalID: env.User.UserID, Status: StatusCreated}, nil
}

func (z *zoho) UpdateUser(ctx context.Context, u UserSpec) (Result, error) {
	id, _, err := z.lookup(ctx, "update", u)
	if err != nil {
		return Result{}, err
	}
	if _, err := z.call(ctx, "update", "PUT", "/users/"+esc(id), map[string]any{"name": u.FullName(), "email": u.Email}); err != nil {
		return Result{}, err
	}
	return Result{ExternalID: id, Status: StatusUpdated}, nil
}

func (z *zoho) setActive(ctx context.Context, op string, u UserSpec, active bool, st Status) (Result, error) {
	id, cur, err := z.lookup(ctx, op, u)
	if err != nil {
		return Result{}, err
	}
	if (active && cur == "active") || (!active && cur == "inactive") {
		return Result{ExternalID: id, Status: st}, nil
	}
	act := "inactive"
	if active {
		act = "active"
	}
	if _, err := z.call(ctx, op, "POST", "/users/"+esc(id)+"/"+act, nil); err != nil {
		return Result{}, err
	}
	return Result{ExternalID: id, Status: st}, nil
}

func (z *zoho) SuspendUser(ctx context.Context, u UserSpec) (Result, error) {
	return z.setActive(ctx, "suspend", u, false, StatusSuspended)
}

func (z *zoho) ActivateUser(ctx context.Context, u UserSpec) (Result, error) {
	return z.setActive(ctx, "activate", u, true, StatusActive)
}

func (z *zoho) DeleteUser(ctx context.Context, u UserSpec) (Result, error) {
	id, _, err := z.lookup(ctx, "delete", u)
	if err != nil {
		if isKind(err, ErrNotFound) {
			return Result{Status: StatusDeleted}, nil
		}
		return Result{}, err
	}
	if _, err := z.call(ctx, "delete", "DELETE", "/users/"+esc(id), nil); err != nil && !isKind(err, ErrNotFound) {
		return Result{}, err
	}
	return Result{ExternalID: id, Status: StatusDeleted}, nil
}

func (z *zoho) AddToGroup(context.Context, UserSpec, GroupRef) (Result, error) {
	return Result{}, newErr(ErrUnsupported, "zoho", "add_group", "zoho books uses roles, not groups")
}

func (z *zoho) RemoveFromGroup(context.Context, UserSpec, GroupRef) (Result, error) {
	return Result{}, newErr(ErrUnsupported, "zoho", "remove_group", "zoho books uses roles, not groups")
}

func (z *zoho) ListGroups(context.Context) ([]GroupRef, error) {
	return nil, newErr(ErrUnsupported, "zoho", "list_groups", "zoho books uses roles, not groups")
}
