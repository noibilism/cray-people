// Package providers is a pure Go library of identity/app provisioning adapters
// (Google Workspace, Slack, Jira, GitHub, GitLab, Zoho Books, Microsoft 365 and
// manual-task providers), a deterministic simulator, webhook verification
// helpers, a registry and a joiner/mover/leaver lifecycle planner.
//
// It has no database and no framework imports. All outbound HTTP goes through
// a hardened client (https only, host allowlist, SSRF-safe dialer, bounded
// responses, retries with jitter, circuit breaker).
package providers

import (
	"context"
	"sort"
	"strings"
)

// Status is the normalized outcome of a provider operation.
type Status string

const (
	StatusCreated   Status = "created"   // account newly created
	StatusExists    Status = "exists"    // account already existed (idempotent create)
	StatusUpdated   Status = "updated"   // attributes updated
	StatusSuspended Status = "suspended" // account disabled
	StatusActive    Status = "active"    // account enabled
	StatusDeleted   Status = "deleted"   // account deleted (or already absent)
	StatusAdded     Status = "added"     // group/permission added (or already present)
	StatusRemoved   Status = "removed"   // group/permission removed (or already absent)
	StatusManual    Status = "manual"    // no API path: a manual task was emitted
)

// AccessItem is one entitlement inside an access pack, for example
// {Kind: "group", Ref: "eng@acme.com"} or {Kind: "license", Ref: "<skuId>"}.
type AccessItem struct {
	Kind string `json:"kind"` // group, license, role, team, org_role, channel, project
	Ref  string `json:"ref"`  // provider specific identifier
	Name string `json:"name,omitempty"`
}

// Key returns a stable identity for set comparisons.
func (a AccessItem) Key() string { return strings.ToLower(a.Kind) + ":" + a.Ref }

// UserSpec describes the person to provision. It carries no secrets.
type UserSpec struct {
	ExternalID  string       `json:"external_id,omitempty"` // provider id if already known
	Email       string       `json:"email"`
	FirstName   string       `json:"first_name,omitempty"`
	LastName    string       `json:"last_name,omitempty"`
	DisplayName string       `json:"display_name,omitempty"`
	Username    string       `json:"username,omitempty"` // handle, e.g. GitHub login
	Entity      string       `json:"entity,omitempty"`
	Department  string       `json:"department,omitempty"`
	Role        string       `json:"role,omitempty"`
	Title       string       `json:"title,omitempty"`
	Items       []AccessItem `json:"items,omitempty"` // access pack items for this provider
}

// FullName returns the best display name.
func (u UserSpec) FullName() string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	n := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if n == "" {
		return u.Email
	}
	return n
}

// Names returns first and last name, deriving them from the display name when needed.
func (u UserSpec) Names() (first, last string) {
	if u.FirstName != "" || u.LastName != "" {
		return u.FirstName, u.LastName
	}
	parts := strings.Fields(u.DisplayName)
	switch len(parts) {
	case 0:
		local := u.Email
		if i := strings.IndexByte(local, '@'); i > 0 {
			local = local[:i]
		}
		return local, "-"
	case 1:
		return parts[0], "-"
	}
	return parts[0], strings.Join(parts[1:], " ")
}

// Validate performs the minimal sanity checks shared by all adapters.
func (u UserSpec) Validate() error {
	e := strings.TrimSpace(u.Email)
	if e == "" || strings.ContainsAny(e, " \t\r\n<>,;\"") || strings.Count(e, "@") != 1 ||
		strings.HasPrefix(e, "@") || strings.HasSuffix(e, "@") || len(e) > 254 {
		return newErr(ErrInvalid, "", "validate", "invalid email")
	}
	return nil
}

// GroupRef identifies a group/team/license/role target.
type GroupRef struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Kind string `json:"kind,omitempty"`
}

// ManualTask is emitted when a provider has no API path for an action.
type ManualTask struct {
	Provider     string `json:"provider"`
	Action       string `json:"action"`
	Title        string `json:"title"`
	Instructions string `json:"instructions"`
	Email        string `json:"email"`
}

// Result is the typed outcome of an operation.
type Result struct {
	ExternalID string      `json:"external_id,omitempty"`
	Status     Status      `json:"status"`
	ManualTask *ManualTask `json:"manual_task,omitempty"`
}

// Capabilities states what a provider can do through its API.
type Capabilities struct {
	API       bool // has any API path at all
	Create    bool
	Update    bool
	Suspend   bool
	Activate  bool
	Delete    bool
	Groups    bool
	ListGroup bool
}

// Full returns capabilities of a fully API-driven provider.
func Full() Capabilities {
	return Capabilities{API: true, Create: true, Update: true, Suspend: true, Activate: true, Delete: true, Groups: true, ListGroup: true}
}

// Supports reports whether an action kind can be done through the API.
func (c Capabilities) Supports(k ActionKind) bool {
	if !c.API {
		return false
	}
	switch k {
	case ActionCreate:
		return c.Create
	case ActionUpdate:
		return c.Update
	case ActionSuspend:
		return c.Suspend
	case ActionActivate:
		return c.Activate
	case ActionDelete:
		return c.Delete
	case ActionAddGroup, ActionRemoveGroup:
		return c.Groups
	}
	return false
}

// Provider is the contract every adapter (real, simulated, manual) implements.
// All mutating methods are idempotent: repeating them is safe and converges.
type Provider interface {
	Name() string
	Capabilities() Capabilities
	Test(ctx context.Context) error
	CreateUser(ctx context.Context, u UserSpec) (Result, error)
	UpdateUser(ctx context.Context, u UserSpec) (Result, error)
	SuspendUser(ctx context.Context, u UserSpec) (Result, error)
	ActivateUser(ctx context.Context, u UserSpec) (Result, error)
	DeleteUser(ctx context.Context, u UserSpec) (Result, error)
	AddToGroup(ctx context.Context, u UserSpec, g GroupRef) (Result, error)
	RemoveFromGroup(ctx context.Context, u UserSpec, g GroupRef) (Result, error)
	ListGroups(ctx context.Context) ([]GroupRef, error)
}

// Execute runs a planned Action against a provider. ErrUnsupported (or a
// provider without the capability) is converted into a manual task Result so a
// human can finish the job.
func Execute(ctx context.Context, p Provider, a Action) (Result, error) {
	if a.Manual || !p.Capabilities().Supports(a.Kind) {
		return Result{Status: StatusManual, ManualTask: manualTaskFor(p.Name(), a.Kind, a.User, a.Group)}, nil
	}
	var (
		res Result
		err error
	)
	g := GroupRef{}
	if a.Group != nil {
		g = *a.Group
	}
	switch a.Kind {
	case ActionCreate:
		res, err = p.CreateUser(ctx, a.User)
	case ActionUpdate:
		res, err = p.UpdateUser(ctx, a.User)
	case ActionSuspend:
		res, err = p.SuspendUser(ctx, a.User)
	case ActionActivate:
		res, err = p.ActivateUser(ctx, a.User)
	case ActionDelete:
		res, err = p.DeleteUser(ctx, a.User)
	case ActionAddGroup:
		res, err = p.AddToGroup(ctx, a.User, g)
	case ActionRemoveGroup:
		res, err = p.RemoveFromGroup(ctx, a.User, g)
	default:
		return Result{}, newErr(ErrInvalid, p.Name(), "execute", "unknown action kind "+string(a.Kind))
	}
	if err != nil && isKind(err, ErrUnsupported) {
		return Result{Status: StatusManual, ManualTask: manualTaskFor(p.Name(), a.Kind, a.User, a.Group)}, nil
	}
	return res, err
}

func sortedKeys[V any](m map[string]V) []string {
	k := make([]string, 0, len(m))
	for s := range m {
		k = append(k, s)
	}
	sort.Strings(k)
	return k
}

// UserLookup is implemented by directory providers that can say whether a user already exists.
// It is read-only and used before an address is offered or reserved.
type UserLookup interface {
	UserExists(ctx context.Context, email string) (bool, error)
}

// AccountLookup is implemented by directory providers that can find an existing account by work email.
// It is read-only: it never creates, changes or deletes anything. It is used to link accounts that
// already existed before the platform managed them, so leaver handling can act on them.
// Providers without an email lookup (GitHub, GitLab, Zoho Books and the manual apps) do not implement it.
type AccountLookup interface {
	// FindAccount returns the provider's own identifier for the account owning email.
	// found=false with a nil error means the directory has no such account.
	FindAccount(ctx context.Context, email string) (externalID string, found bool, err error)
}
