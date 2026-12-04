package providers

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// MicrosoftConfig configures Microsoft 365 through Graph (app-only, client credentials).
type MicrosoftConfig struct {
	TenantID     string // directory (tenant) id
	ClientID     string
	ClientSecret string // secret
	// UPNDomain is appended to build userPrincipalName when the email is on another domain (optional).
	UsageLocation string // ISO country for license assignment, default "NG"
	Options
}

type microsoft struct {
	c     *client
	cfg   MicrosoftConfig
	api   string
	login string
	ts    *tokenSource
}

var guidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// NewMicrosoft builds the Microsoft 365 provider.
func NewMicrosoft(cfg MicrosoftConfig) (Provider, error) {
	if err := requireSecret("microsoft", map[string]string{"client_id": cfg.ClientID, "client_secret": cfg.ClientSecret}, "client_id", "client_secret"); err != nil {
		return nil, err
	}
	if !guidRE.MatchString(cfg.TenantID) {
		return nil, newErr(ErrInvalid, "microsoft", "config", "tenant id must be a guid")
	}
	if cfg.UsageLocation == "" {
		cfg.UsageLocation = "NG"
	}
	c, _ := newClient("microsoft", []string{"graph.microsoft.com", "login.microsoftonline.com"}, cfg.Options, cfg.ClientSecret)
	m := &microsoft{c: c, cfg: cfg}
	var err error
	if m.api, err = c.origin("https://graph.microsoft.com"); err != nil {
		return nil, err
	}
	m.api += "/v1.0"
	m.login = "https://login.microsoftonline.com"
	if cfg.BaseURL != "" {
		m.login, _ = c.origin("")
	}
	m.ts = &tokenSource{now: c.opt.Now, fetch: m.fetchToken}
	c.useTokens(m.ts, func(t string) (string, string) { return "Authorization", "Bearer " + t })
	return m, nil
}

func (m *microsoft) Name() string               { return "microsoft" }
func (m *microsoft) Capabilities() Capabilities { return Full() }

func (m *microsoft) fetchToken(ctx context.Context) (string, time.Duration, error) {
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {m.cfg.ClientID}, "client_secret": {m.cfg.ClientSecret}, "scope": {"https://graph.microsoft.com/.default"}}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	r := request{op: "token", method: "POST", url: m.login + "/" + m.cfg.TenantID + "/oauth2/v2.0/token", noAuth: true,
		headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, body: []byte(form.Encode())}
	if _, err := m.c.callReq(ctx, r, &out); err != nil {
		if isKind(err, ErrInvalid) { // AADSTS errors arrive as 400/401
			return "", 0, &Error{Kind: ErrAuth, Provider: "microsoft", Op: "token", Msg: "token request rejected"}
		}
		return "", 0, err
	}
	if out.AccessToken == "" {
		return "", 0, newErr(ErrAuth, "microsoft", "token", "empty access token")
	}
	m.c.addSecret(out.AccessToken)
	return out.AccessToken, time.Duration(out.ExpiresIn) * time.Second, nil
}

func (m *microsoft) Test(ctx context.Context) error {
	_, err := m.c.call(ctx, "test", "GET", m.api+"/users?$top=1&$select=id", nil, nil)
	return err
}

type msUser struct {
	ID                string `json:"id"`
	AccountEnabled    bool   `json:"accountEnabled"`
	UserPrincipalName string `json:"userPrincipalName"`
	Mail              string `json:"mail"`
}

func (m *microsoft) key(u UserSpec) string {
	if u.ExternalID != "" {
		return u.ExternalID
	}
	return u.Email
}

func (m *microsoft) get(ctx context.Context, op string, u UserSpec) (*msUser, error) {
	var out msUser
	_, err := m.c.call(ctx, op, "GET", m.api+"/users/"+esc(m.key(u))+"?$select=id,accountEnabled,userPrincipalName,mail", nil, &out)
	return &out, err
}

func nickname(email string) string {
	n := scimUserName(email)
	var b strings.Builder
	for _, r := range n {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "user"
	}
	return b.String()
}

func (m *microsoft) CreateUser(ctx context.Context, u UserSpec) (Result, error) {
	if err := u.Validate(); err != nil {
		return Result{}, withOp(err, "microsoft", "create")
	}
	first, last := u.Names()
	body := map[string]any{
		"accountEnabled": false, "displayName": u.FullName(), "givenName": first, "surname": last,
		"mailNickname": nickname(u.Email), "userPrincipalName": u.Email, "mail": u.Email,
		"jobTitle": u.Title, "department": u.Department, "companyName": u.Entity, "usageLocation": m.cfg.UsageLocation,
		"passwordProfile": map[string]any{"forceChangePasswordNextSignIn": true, "password": randomPassword()},
	}
	var out msUser
	_, err := m.c.call(ctx, "create", "POST", m.api+"/users", body, &out)
	if err != nil {
		// Graph answers 400 ObjectConflict / "another object with the same value" on duplicates.
		if isKind(err, ErrConflict) || (isKind(err, ErrInvalid) && strings.Contains(strings.ToLower(err.Error()), "already exists")) {
			ex, gerr := m.get(ctx, "create", UserSpec{Email: u.Email})
			if gerr != nil {
				return Result{}, err
			}
			return Result{ExternalID: ex.ID, Status: StatusExists}, nil
		}
		return Result{}, err
	}
	for _, sku := range itemRefs(u.Items, "license") {
		if err := m.license(ctx, "create", out.ID, sku, false); err != nil {
			return Result{ExternalID: out.ID}, err
		}
	}
	return Result{ExternalID: out.ID, Status: StatusCreated}, nil
}

func (m *microsoft) license(ctx context.Context, op, id, sku string, remove bool) error {
	if !guidRE.MatchString(sku) {
		return newErr(ErrInvalid, "microsoft", op, "license sku must be a guid")
	}
	body := map[string]any{"addLicenses": []any{}, "removeLicenses": []string{}}
	if remove {
		body["removeLicenses"] = []string{sku}
	} else {
		body["addLicenses"] = []any{map[string]any{"skuId": sku, "disabledPlans": []string{}}}
	}
	_, err := m.c.call(ctx, op, "POST", m.api+"/users/"+esc(id)+"/assignLicense", body, nil)
	return err
}

func (m *microsoft) UpdateUser(ctx context.Context, u UserSpec) (Result, error) {
	first, last := u.Names()
	body := map[string]any{"displayName": u.FullName(), "givenName": first, "surname": last, "jobTitle": u.Title, "department": u.Department, "companyName": u.Entity}
	if _, err := m.c.call(ctx, "update", "PATCH", m.api+"/users/"+esc(m.key(u)), body, nil); err != nil {
		return Result{}, err
	}
	return Result{ExternalID: u.ExternalID, Status: StatusUpdated}, nil
}

func (m *microsoft) enable(ctx context.Context, op string, u UserSpec, on bool, st Status) (Result, error) {
	if _, err := m.c.call(ctx, op, "PATCH", m.api+"/users/"+esc(m.key(u)), map[string]any{"accountEnabled": on}, nil); err != nil {
		return Result{}, err
	}
	return Result{ExternalID: u.ExternalID, Status: st}, nil
}

func (m *microsoft) SuspendUser(ctx context.Context, u UserSpec) (Result, error) {
	return m.enable(ctx, "suspend", u, false, StatusSuspended)
}

func (m *microsoft) ActivateUser(ctx context.Context, u UserSpec) (Result, error) {
	return m.enable(ctx, "activate", u, true, StatusActive)
}

func (m *microsoft) DeleteUser(ctx context.Context, u UserSpec) (Result, error) {
	_, err := m.c.call(ctx, "delete", "DELETE", m.api+"/users/"+esc(m.key(u)), nil, nil)
	if err != nil && !isKind(err, ErrNotFound) {
		return Result{}, err
	}
	return Result{ExternalID: u.ExternalID, Status: StatusDeleted}, nil
}

func (m *microsoft) member(ctx context.Context, op string, u UserSpec, g GroupRef, remove bool) (Result, error) {
	if g.ID == "" {
		return Result{}, newErr(ErrInvalid, "microsoft", op, "group id required")
	}
	if g.Kind == "license" {
		ex, err := m.get(ctx, op, u)
		if err != nil {
			return Result{}, err
		}
		if err := m.license(ctx, op, ex.ID, g.ID, remove); err != nil {
			return Result{}, err
		}
		return Result{ExternalID: g.ID, Status: map[bool]Status{true: StatusRemoved, false: StatusAdded}[remove]}, nil
	}
	ex, err := m.get(ctx, op, u)
	if err != nil {
		if remove && isKind(err, ErrNotFound) {
			return Result{ExternalID: g.ID, Status: StatusRemoved}, nil
		}
		return Result{}, err
	}
	if remove {
		_, err = m.c.call(ctx, op, "DELETE", m.api+"/groups/"+esc(g.ID)+"/members/"+esc(ex.ID)+"/$ref", nil, nil)
		if err != nil && !isKind(err, ErrNotFound) {
			return Result{}, err
		}
		return Result{ExternalID: g.ID, Status: StatusRemoved}, nil
	}
	_, err = m.c.call(ctx, op, "POST", m.api+"/groups/"+esc(g.ID)+"/members/$ref",
		map[string]string{"@odata.id": m.api + "/directoryObjects/" + ex.ID}, nil)
	// Graph returns 400 "One or more added object references already exist" when already a member.
	if err != nil && !isKind(err, ErrConflict) && !(isKind(err, ErrInvalid) && strings.Contains(strings.ToLower(err.Error()), "already exist")) {
		return Result{}, err
	}
	return Result{ExternalID: g.ID, Status: StatusAdded}, nil
}

func (m *microsoft) AddToGroup(ctx context.Context, u UserSpec, g GroupRef) (Result, error) {
	return m.member(ctx, "add_group", u, g, false)
}

func (m *microsoft) RemoveFromGroup(ctx context.Context, u UserSpec, g GroupRef) (Result, error) {
	return m.member(ctx, "remove_group", u, g, true)
}

func (m *microsoft) ListGroups(ctx context.Context) ([]GroupRef, error) {
	var out []GroupRef
	next := m.api + "/groups?$select=id,displayName&$top=100"
	for i := 0; i < 20 && next != ""; i++ {
		var r struct {
			Value []struct {
				ID          string `json:"id"`
				DisplayName string `json:"displayName"`
			} `json:"value"`
			Next string `json:"@odata.nextLink"`
		}
		if _, err := m.c.call(ctx, "list_groups", "GET", next, nil, &r); err != nil {
			return nil, err
		}
		for _, g := range r.Value {
			out = append(out, GroupRef{ID: g.ID, Name: g.DisplayName, Kind: "group"})
		}
		next = r.Next // validated again by the client allowlist before use
	}
	return out, nil
}

// FindAccount returns the Entra object id for a user principal name (users/{upn}). Read-only.
func (m *microsoft) FindAccount(ctx context.Context, email string) (string, bool, error) {
	if err := (UserSpec{Email: email}).Validate(); err != nil {
		return "", false, withOp(err, "microsoft", "find")
	}
	u, err := m.get(ctx, "find", UserSpec{Email: email})
	if err != nil {
		if isKind(err, ErrNotFound) {
			return "", false, nil
		}
		return "", false, err
	}
	if u == nil || u.ID == "" || email == "" || !(strings.EqualFold(u.UserPrincipalName, email) || strings.EqualFold(u.Mail, email)) {
		return "", false, nil
	}
	return u.ID, true, nil
}
