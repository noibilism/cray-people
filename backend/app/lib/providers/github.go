package providers

import (
	"context"
	"strconv"
	"strings"
)

// GitHubConfig configures org membership management.
type GitHubConfig struct {
	Token string // fine-grained PAT or GitHub App installation token (secret)
	Org   string
	Options
}

type github struct {
	c    *client
	cfg  GitHubConfig
	base string
}

// NewGitHub builds the GitHub provider.
func NewGitHub(cfg GitHubConfig) (Provider, error) {
	if err := requireSecret("github", map[string]string{"token": cfg.Token}, "token"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.Org) == "" || strings.ContainsAny(cfg.Org, "/ ?#") {
		return nil, newErr(ErrInvalid, "github", "config", "org required")
	}
	c, _ := newClient("github", []string{"api.github.com"}, cfg.Options, cfg.Token)
	base, err := c.origin("https://api.github.com")
	if err != nil {
		return nil, err
	}
	c.auth = func(context.Context) (string, string, error) { return "Authorization", "Bearer " + cfg.Token, nil }
	return &github{c: c, cfg: cfg, base: base}, nil
}

func (g *github) Name() string               { return "github" }
func (g *github) Capabilities() Capabilities { return Full() }

func (g *github) req(ctx context.Context, op, method, path string, in, out any) (*response, error) {
	r, err := jsonReq(op, method, g.base+path, in)
	if err != nil {
		return nil, err
	}
	r.headers["Accept"] = "application/vnd.github+json"
	r.headers["X-GitHub-Api-Version"] = "2022-11-28"
	resp, err := g.c.callReq(ctx, r, out)
	if err != nil && resp != nil && resp.status == 403 && resp.header.Get("X-RateLimit-Remaining") == "0" {
		// GitHub signals primary rate limits with 403 + remaining 0.
		return resp, &Error{Kind: ErrRateLimited, Provider: "github", Op: op, HTTPStatus: 403, RetryAfter: parseRetryAfter(resp.header.Get("Retry-After"), g.c.opt.Now())}
	}
	return resp, err
}

func (g *github) orgPath(p string) string { return "/orgs/" + esc(g.cfg.Org) + p }

func (g *github) Test(ctx context.Context) error {
	_, err := g.req(ctx, "test", "GET", g.orgPath(""), nil, nil)
	return err
}

type ghInvite struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
	Email string `json:"email"`
}

func (g *github) invitations(ctx context.Context, op string) ([]ghInvite, error) {
	var out []ghInvite
	_, err := g.req(ctx, op, "GET", g.orgPath("/invitations?per_page=100"), nil, &out)
	return out, err
}

func teamIDs(items []AccessItem) []int64 {
	var ids []int64
	for _, i := range items {
		if i.Kind == "team" {
			if n, err := strconv.ParseInt(i.Ref, 10, 64); err == nil {
				ids = append(ids, n)
			}
		}
	}
	return ids
}

// CreateUser invites the person to the organization (by login when known,
// otherwise by email). Re-inviting an existing member or pending invitee is OK.
func (g *github) CreateUser(ctx context.Context, u UserSpec) (Result, error) {
	if u.Username != "" {
		var out struct {
			State string `json:"state"`
			User  struct {
				ID int64 `json:"id"`
			} `json:"user"`
		}
		_, err := g.req(ctx, "create", "PUT", g.orgPath("/memberships/"+esc(u.Username)), map[string]string{"role": "member"}, &out)
		if err != nil {
			return Result{}, err
		}
		st := StatusCreated
		if out.State == "active" {
			st = StatusExists
		}
		return Result{ExternalID: strconv.FormatInt(out.User.ID, 10), Status: st}, nil
	}
	if err := u.Validate(); err != nil {
		return Result{}, withOp(err, "github", "create")
	}
	in := map[string]any{"email": u.Email, "role": "direct_member"}
	if ids := teamIDs(u.Items); len(ids) > 0 {
		in["team_ids"] = ids
	}
	var out ghInvite
	_, err := g.req(ctx, "create", "POST", g.orgPath("/invitations"), in, &out)
	if err == nil {
		return Result{ExternalID: strconv.FormatInt(out.ID, 10), Status: StatusCreated}, nil
	}
	if isKind(err, ErrInvalid) && strings.Contains(strings.ToLower(err.Error()), "already") {
		return Result{ExternalID: u.ExternalID, Status: StatusExists}, nil
	}
	return Result{}, err
}

func (g *github) UpdateUser(context.Context, UserSpec) (Result, error) {
	// Org membership has no profile attributes to sync.
	return Result{Status: StatusUpdated}, nil
}

// remove drops org membership, or cancels a pending invitation found by email.
func (g *github) remove(ctx context.Context, op string, u UserSpec, st Status) (Result, error) {
	if u.Username != "" {
		_, err := g.req(ctx, op, "DELETE", g.orgPath("/memberships/"+esc(u.Username)), nil, nil)
		if err != nil && !isKind(err, ErrNotFound) {
			return Result{}, err
		}
		return Result{ExternalID: u.ExternalID, Status: st}, nil
	}
	invs, err := g.invitations(ctx, op)
	if err != nil {
		return Result{}, err
	}
	for _, i := range invs {
		if strings.EqualFold(i.Email, u.Email) {
			if _, err := g.req(ctx, op, "DELETE", g.orgPath("/invitations/"+strconv.FormatInt(i.ID, 10)), nil, nil); err != nil && !isKind(err, ErrNotFound) {
				return Result{}, err
			}
			return Result{ExternalID: strconv.FormatInt(i.ID, 10), Status: st}, nil
		}
	}
	// Cannot resolve an active member from an email alone: a human must finish this.
	return Result{}, newErr(ErrUnsupported, "github", op, "github login required to remove an active member")
}

// SuspendUser removes access immediately (membership is restored by ActivateUser).
func (g *github) SuspendUser(ctx context.Context, u UserSpec) (Result, error) {
	return g.remove(ctx, "suspend", u, StatusSuspended)
}

func (g *github) ActivateUser(ctx context.Context, u UserSpec) (Result, error) {
	r, err := g.CreateUser(ctx, u)
	if err == nil {
		r.Status = StatusActive
	}
	return r, err
}

func (g *github) DeleteUser(ctx context.Context, u UserSpec) (Result, error) {
	r, err := g.remove(ctx, "delete", u, StatusDeleted)
	if err != nil && isKind(err, ErrUnsupported) {
		return Result{}, err
	}
	return r, err
}

func (g *github) AddToGroup(ctx context.Context, u UserSpec, gr GroupRef) (Result, error) {
	if u.Username == "" {
		return Result{}, newErr(ErrUnsupported, "github", "add_group", "github login required for team membership")
	}
	if gr.ID == "" {
		return Result{}, newErr(ErrInvalid, "github", "add_group", "team slug required")
	}
	_, err := g.req(ctx, "add_group", "PUT", g.orgPath("/teams/"+esc(gr.ID)+"/memberships/"+esc(u.Username)), map[string]string{"role": "member"}, nil)
	if err != nil {
		return Result{}, err
	}
	return Result{ExternalID: gr.ID, Status: StatusAdded}, nil
}

func (g *github) RemoveFromGroup(ctx context.Context, u UserSpec, gr GroupRef) (Result, error) {
	if u.Username == "" {
		return Result{}, newErr(ErrUnsupported, "github", "remove_group", "github login required for team membership")
	}
	_, err := g.req(ctx, "remove_group", "DELETE", g.orgPath("/teams/"+esc(gr.ID)+"/memberships/"+esc(u.Username)), nil, nil)
	if err != nil && !isKind(err, ErrNotFound) {
		return Result{}, err
	}
	return Result{ExternalID: gr.ID, Status: StatusRemoved}, nil
}

func (g *github) ListGroups(ctx context.Context) ([]GroupRef, error) {
	var out []GroupRef
	for page := 1; page <= 10; page++ {
		var teams []struct {
			Slug, Name string
		}
		if _, err := g.req(ctx, "list_groups", "GET", g.orgPath("/teams?per_page=100&page="+strconv.Itoa(page)), nil, &teams); err != nil {
			return nil, err
		}
		for _, t := range teams {
			out = append(out, GroupRef{ID: t.Slug, Name: t.Name, Kind: "team"})
		}
		if len(teams) < 100 {
			break
		}
	}
	return out, nil
}
