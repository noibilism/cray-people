package providers

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

// GitLabConfig configures GitLab (gitlab.com or self-managed).
type GitLabConfig struct {
	Token string // admin personal access token with api scope (secret)
	// DefaultAccessLevel for group membership: 10 guest, 20 reporter, 30 developer (default), 40 maintainer.
	DefaultAccessLevel int
	Options
}

type gitlab struct {
	c    *client
	cfg  GitLabConfig
	base string
}

// NewGitLab builds the GitLab provider.
func NewGitLab(cfg GitLabConfig) (Provider, error) {
	if err := requireSecret("gitlab", map[string]string{"token": cfg.Token}, "token"); err != nil {
		return nil, err
	}
	if cfg.DefaultAccessLevel == 0 {
		cfg.DefaultAccessLevel = 30
	}
	c, _ := newClient("gitlab", []string{"gitlab.com"}, cfg.Options, cfg.Token)
	base, err := c.origin("https://gitlab.com")
	if err != nil {
		return nil, err
	}
	c.auth = func(context.Context) (string, string, error) { return "PRIVATE-TOKEN", cfg.Token, nil }
	return &gitlab{c: c, cfg: cfg, base: base + "/api/v4"}, nil
}

func (g *gitlab) Name() string               { return "gitlab" }
func (g *gitlab) Capabilities() Capabilities { return Full() }

func (g *gitlab) Test(ctx context.Context) error {
	_, err := g.c.call(ctx, "test", "GET", g.base+"/user", nil, nil)
	return err
}

type glUser struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
	State string `json:"state"`
}

func (g *gitlab) find(ctx context.Context, op string, u UserSpec) (*glUser, error) {
	if u.ExternalID != "" {
		var out glUser
		_, err := g.c.call(ctx, op, "GET", g.base+"/users/"+esc(u.ExternalID), nil, &out)
		return &out, err
	}
	var out []glUser
	if _, err := g.c.call(ctx, op, "GET", g.base+"/users?per_page=20&search="+url.QueryEscape(u.Email), nil, &out); err != nil {
		return nil, err
	}
	for i := range out {
		// an empty email (hidden by the token's visibility) is never a match: it could be anybody the search term touched
		if out[i].Email != "" && strings.EqualFold(out[i].Email, u.Email) {
			return &out[i], nil
		}
	}
	return nil, newErr(ErrNotFound, "gitlab", op, "user not found")
}

func glUsername(u UserSpec) string {
	n := u.Username
	if n == "" {
		n = scimUserName(u.Email)
	}
	var b strings.Builder
	for _, r := range strings.ToLower(n) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

func (g *gitlab) CreateUser(ctx context.Context, u UserSpec) (Result, error) {
	if err := u.Validate(); err != nil {
		return Result{}, withOp(err, "gitlab", "create")
	}
	in := map[string]any{
		"email": u.Email, "name": u.FullName(), "username": glUsername(u), "force_random_password": true,
		"reset_password": false, "skip_confirmation": false, "title": u.Title, "organization": u.Entity,
	}
	var out glUser
	_, err := g.c.call(ctx, "create", "POST", g.base+"/users", in, &out)
	if err == nil {
		// created blocked: the planner activates on the start date.
		if _, berr := g.c.call(ctx, "create", "POST", g.base+"/users/"+strconv.FormatInt(out.ID, 10)+"/block", nil, nil); berr != nil && !isKind(berr, ErrAuth) {
			return Result{}, berr
		}
		return Result{ExternalID: strconv.FormatInt(out.ID, 10), Status: StatusCreated}, nil
	}
	if isKind(err, ErrConflict) {
		ex, ferr := g.find(ctx, "create", UserSpec{Email: u.Email})
		if ferr != nil {
			return Result{}, err // genuine conflict (e.g. username taken by someone else)
		}
		return Result{ExternalID: strconv.FormatInt(ex.ID, 10), Status: StatusExists}, nil
	}
	return Result{}, err
}

func (g *gitlab) UpdateUser(ctx context.Context, u UserSpec) (Result, error) {
	ex, err := g.find(ctx, "update", u)
	if err != nil {
		return Result{}, err
	}
	id := strconv.FormatInt(ex.ID, 10)
	if _, err := g.c.call(ctx, "update", "PUT", g.base+"/users/"+id, map[string]any{"name": u.FullName(), "title": u.Title, "organization": u.Entity}, nil); err != nil {
		return Result{}, err
	}
	return Result{ExternalID: id, Status: StatusUpdated}, nil
}

func (g *gitlab) setBlocked(ctx context.Context, op string, u UserSpec, block bool, st Status) (Result, error) {
	ex, err := g.find(ctx, op, u)
	if err != nil {
		return Result{}, err
	}
	id := strconv.FormatInt(ex.ID, 10)
	if (block && ex.State == "blocked") || (!block && ex.State == "active") {
		return Result{ExternalID: id, Status: st}, nil // already there
	}
	act := "unblock"
	if block {
		act = "block"
	}
	if _, err := g.c.call(ctx, op, "POST", g.base+"/users/"+id+"/"+act, nil, nil); err != nil {
		return Result{}, err
	}
	return Result{ExternalID: id, Status: st}, nil
}

func (g *gitlab) SuspendUser(ctx context.Context, u UserSpec) (Result, error) {
	return g.setBlocked(ctx, "suspend", u, true, StatusSuspended)
}

func (g *gitlab) ActivateUser(ctx context.Context, u UserSpec) (Result, error) {
	return g.setBlocked(ctx, "activate", u, false, StatusActive)
}

func (g *gitlab) DeleteUser(ctx context.Context, u UserSpec) (Result, error) {
	ex, err := g.find(ctx, "delete", u)
	if err != nil {
		if isKind(err, ErrNotFound) {
			return Result{Status: StatusDeleted}, nil
		}
		return Result{}, err
	}
	id := strconv.FormatInt(ex.ID, 10)
	if _, err := g.c.call(ctx, "delete", "DELETE", g.base+"/users/"+id+"?hard_delete=false", nil, nil); err != nil && !isKind(err, ErrNotFound) {
		return Result{}, err
	}
	return Result{ExternalID: id, Status: StatusDeleted}, nil
}

func (g *gitlab) AddToGroup(ctx context.Context, u UserSpec, gr GroupRef) (Result, error) {
	if gr.ID == "" {
		return Result{}, newErr(ErrInvalid, "gitlab", "add_group", "group id required")
	}
	ex, err := g.find(ctx, "add_group", u)
	if err != nil {
		return Result{}, err
	}
	in := map[string]any{"user_id": ex.ID, "access_level": g.cfg.DefaultAccessLevel}
	_, err = g.c.call(ctx, "add_group", "POST", g.base+"/groups/"+esc(gr.ID)+"/members", in, nil)
	if err != nil && !isKind(err, ErrConflict) {
		return Result{}, err
	}
	return Result{ExternalID: gr.ID, Status: StatusAdded}, nil
}

func (g *gitlab) RemoveFromGroup(ctx context.Context, u UserSpec, gr GroupRef) (Result, error) {
	ex, err := g.find(ctx, "remove_group", u)
	if err != nil {
		if isKind(err, ErrNotFound) {
			return Result{ExternalID: gr.ID, Status: StatusRemoved}, nil
		}
		return Result{}, err
	}
	_, err = g.c.call(ctx, "remove_group", "DELETE", g.base+"/groups/"+esc(gr.ID)+"/members/"+strconv.FormatInt(ex.ID, 10), nil, nil)
	if err != nil && !isKind(err, ErrNotFound) {
		return Result{}, err
	}
	return Result{ExternalID: gr.ID, Status: StatusRemoved}, nil
}

func (g *gitlab) ListGroups(ctx context.Context) ([]GroupRef, error) {
	var out []GroupRef
	for page := 1; page <= 10; page++ {
		var gs []struct {
			ID       int64
			FullPath string `json:"full_path"`
			Name     string
		}
		if _, err := g.c.call(ctx, "list_groups", "GET", g.base+"/groups?per_page=100&page="+strconv.Itoa(page), nil, &gs); err != nil {
			return nil, err
		}
		for _, x := range gs {
			out = append(out, GroupRef{ID: strconv.FormatInt(x.ID, 10), Name: x.FullPath, Kind: "group"})
		}
		if len(gs) < 100 {
			break
		}
	}
	return out, nil
}
