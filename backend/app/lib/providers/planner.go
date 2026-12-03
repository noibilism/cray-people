package providers

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ActionKind is one provisioning step.
type ActionKind string

const (
	ActionCreate      ActionKind = "create"
	ActionUpdate      ActionKind = "update"
	ActionSuspend     ActionKind = "suspend"
	ActionActivate    ActionKind = "activate"
	ActionDelete      ActionKind = "delete"
	ActionAddGroup    ActionKind = "add_group"
	ActionRemoveGroup ActionKind = "remove_group"
)

// EventKind is the employee lifecycle event.
type EventKind string

const (
	EventJoiner EventKind = "joiner"
	EventMover  EventKind = "mover"
	EventLeaver EventKind = "leaver"
)

// Lifecycle rule constants (see docs/ARCHITECTURE.md section 8).
const (
	JoinerCreateLeadDays  = 3  // accounts created suspended this many days before start
	JoinerActivateHour    = 8  // activated at 08:00 local on the start date
	MoverRemoveAfterDays  = 14 // old pack removed this many days after the move
	MoverHour             = 8
	LeaverSuspendHour     = 17 // suspended 17:00 local on the last day
	LeaverDeleteAfterDays = 90 // deleted this many days after the last day
	LeaverDeleteHour      = 17
)

// AppAccess is one provider's slice of an access pack.
type AppAccess struct {
	Provider string       `json:"provider"`
	Items    []AccessItem `json:"items"`
}

// Pack is an access pack: role/department/entity mapped to app permissions.
type Pack struct {
	Name string      `json:"name"`
	Apps []AppAccess `json:"apps"`
}

// Event is the input of the planner.
type Event struct {
	Kind       EventKind
	EmployeeID string
	User       UserSpec // email, name, entity... (Items are ignored; packs are used)
	Timezone   string   // IANA zone of the employee, e.g. Africa/Lagos
	// Date is the start date (joiner), effective date (mover) or last working
	// day (leaver). Only year, month and day are used, read as a calendar date
	// in Timezone.
	Date    time.Time
	OldPack Pack // current pack (mover, leaver)
	NewPack Pack // target pack (joiner, mover)
	// Now is injected so planning is a pure function; actions that would be
	// scheduled in the past are clamped to Now.
	Now time.Time
	// Caps tells the planner which providers have API paths. Missing entries
	// use DefaultCapabilities; unknown providers are treated as manual.
	Caps map[string]Capabilities
}

// Action is one idempotent provisioning step.
type Action struct {
	Key        string     `json:"key"` // deterministic idempotency key
	Provider   string     `json:"provider"`
	Kind       ActionKind `json:"kind"`
	User       UserSpec   `json:"user"`
	Group      *GroupRef  `json:"group,omitempty"`
	RunAt      time.Time  `json:"run_at"` // UTC
	DependsOn  []string   `json:"depends_on,omitempty"`
	Manual     bool       `json:"manual,omitempty"` // provider lacks an API path
	Reason     string     `json:"reason"`
	LocalRunAt string     `json:"local_run_at"` // RFC3339 in the employee zone, for display
}

func manualTaskFor(provider string, kind ActionKind, u UserSpec, g *GroupRef) *ManualTask {
	what := map[ActionKind]string{
		ActionCreate: "Create account", ActionUpdate: "Update account", ActionSuspend: "Suspend account",
		ActionActivate: "Activate account", ActionDelete: "Delete account",
		ActionAddGroup: "Grant access", ActionRemoveGroup: "Revoke access",
	}[kind]
	title := fmt.Sprintf("%s in %s for %s", what, provider, u.Email)
	ins := fmt.Sprintf("%s has no provisioning API configured. Sign in to the %s admin console and %s for %s (%s).",
		provider, provider, strings.ToLower(what), u.FullName(), u.Email)
	if g != nil && (g.ID != "" || g.Name != "") {
		n := g.Name
		if n == "" {
			n = g.ID
		}
		ins += " Target: " + n + "."
	}
	if u.Role != "" || u.Department != "" || u.Entity != "" {
		ins += fmt.Sprintf(" Context: role %q, department %q, entity %q.", u.Role, u.Department, u.Entity)
	}
	ins += " Mark the task done once complete."
	return &ManualTask{Provider: provider, Action: string(kind), Title: title, Instructions: ins, Email: u.Email}
}

func (e Event) caps(provider string) Capabilities {
	if c, ok := e.Caps[provider]; ok {
		return c
	}
	if c, ok := DefaultCapabilities[provider]; ok {
		return c
	}
	return Capabilities{}
}

type planner struct {
	ev      Event
	loc     *time.Location
	actions []Action
	seq     map[string]int
}

func (p *planner) localAt(days, hour int) time.Time {
	d := p.ev.Date
	y, m, day := d.Date()
	return time.Date(y, m, day+days, hour, 0, 0, 0, p.loc)
}

func (p *planner) clamp(t time.Time) time.Time {
	if !p.ev.Now.IsZero() && t.Before(p.ev.Now) {
		return p.ev.Now
	}
	return t
}

func (p *planner) key(provider string, kind ActionKind, ref string) string {
	h := sha256.Sum256([]byte(strings.Join([]string{
		p.ev.EmployeeID, string(p.ev.Kind), p.ev.Date.Format("2006-01-02"), provider, string(kind), ref,
	}, "|")))
	return hex.EncodeToString(h[:16])
}

func (p *planner) add(provider string, kind ActionKind, at time.Time, g *AccessItem, reason string, deps ...string) string {
	at = p.clamp(at)
	ref := ""
	var gr *GroupRef
	if g != nil {
		ref = g.Key()
		gr = &GroupRef{ID: g.Ref, Name: g.Name, Kind: g.Kind}
	}
	u := p.ev.User
	u.Items = nil
	k := p.key(provider, kind, ref)
	var d []string
	for _, x := range deps {
		if x != "" {
			d = append(d, x)
		}
	}
	p.actions = append(p.actions, Action{
		Key: k, Provider: provider, Kind: kind, User: u, Group: gr, RunAt: at.UTC(),
		LocalRunAt: at.In(p.loc).Format(time.RFC3339), DependsOn: d, Reason: reason,
		Manual: !p.ev.caps(provider).Supports(kind),
	})
	p.seq[k] = len(p.actions)
	return k
}

func packIndex(pk Pack) (map[string]map[string]AccessItem, []string) {
	m := map[string]map[string]AccessItem{}
	for _, a := range pk.Apps {
		if m[a.Provider] == nil {
			m[a.Provider] = map[string]AccessItem{}
		}
		for _, it := range a.Items {
			m[a.Provider][it.Key()] = it
		}
	}
	return m, sortedKeys(m)
}

func sortedItems(m map[string]AccessItem) []AccessItem {
	out := make([]AccessItem, 0, len(m))
	for _, k := range sortedKeys(m) {
		out = append(out, m[k])
	}
	return out
}

// Plan turns an employee lifecycle event into an ordered, idempotent list of
// provisioning actions with scheduled times. It is a pure function of its
// input: same event in, same actions (and keys) out.
//
//	joiner: create (suspended) 3 days before start 08:00 local, add pack items
//	        right after, activate on the start date 08:00 local.
//	mover:  add new-pack items (and create/activate new apps) on the effective
//	        date 08:00 local; remove old-pack items 14 days later; apps absent
//	        from the new pack are suspended at the same time.
//	leaver: suspend every app 17:00 local on the last day; delete 90 days later.
//
// Providers without an API path (or without the needed capability) produce
// actions flagged Manual, which Execute turns into manual tasks.
func Plan(ev Event) ([]Action, error) {
	if ev.EmployeeID == "" {
		return nil, newErr(ErrInvalid, "", "plan", "employee id required")
	}
	if err := ev.User.Validate(); err != nil {
		return nil, err
	}
	if ev.Date.IsZero() {
		return nil, newErr(ErrInvalid, "", "plan", "event date required")
	}
	loc, err := time.LoadLocation(ev.Timezone)
	if err != nil || ev.Timezone == "" {
		return nil, newErr(ErrInvalid, "", "plan", "invalid timezone")
	}
	p := &planner{ev: ev, loc: loc, seq: map[string]int{}}
	switch ev.Kind {
	case EventJoiner:
		p.joiner()
	case EventMover:
		p.mover()
	case EventLeaver:
		p.leaver()
	default:
		return nil, newErr(ErrInvalid, "", "plan", "unknown event kind")
	}
	sort.SliceStable(p.actions, func(i, j int) bool {
		a, b := p.actions[i], p.actions[j]
		if !a.RunAt.Equal(b.RunAt) {
			return a.RunAt.Before(b.RunAt)
		}
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		if kindOrder[a.Kind] != kindOrder[b.Kind] {
			return kindOrder[a.Kind] < kindOrder[b.Kind]
		}
		return a.Key < b.Key
	})
	return p.actions, nil
}

var kindOrder = map[ActionKind]int{
	ActionCreate: 0, ActionUpdate: 1, ActionAddGroup: 2, ActionActivate: 3,
	ActionRemoveGroup: 4, ActionSuspend: 5, ActionDelete: 6,
}

func (p *planner) joiner() {
	idx, provs := packIndex(p.ev.NewPack)
	createAt := p.localAt(-JoinerCreateLeadDays, JoinerActivateHour)
	activateAt := p.localAt(0, JoinerActivateHour)
	for _, prov := range provs {
		ck := p.add(prov, ActionCreate, createAt, nil, "joiner: create suspended account ahead of start date")
		deps := []string{ck}
		for _, it := range sortedItems(idx[prov]) {
			it := it
			deps = append(deps, p.add(prov, ActionAddGroup, createAt, &it, "joiner: access pack item", ck))
		}
		p.add(prov, ActionActivate, activateAt, nil, "joiner: activate on start date", deps...)
	}
}

func (p *planner) mover() {
	oldIdx, oldProv := packIndex(p.ev.OldPack)
	newIdx, newProv := packIndex(p.ev.NewPack)
	at := p.localAt(0, MoverHour)
	removeAt := p.localAt(MoverRemoveAfterDays, MoverHour)
	for _, prov := range newProv {
		var dep string
		if _, had := oldIdx[prov]; !had {
			ck := p.add(prov, ActionCreate, at, nil, "mover: new app in target pack")
			dep = ck
		}
		var deps []string
		deps = append(deps, dep)
		for _, k := range sortedKeys(newIdx[prov]) {
			if _, already := oldIdx[prov][k]; already {
				continue
			}
			it := newIdx[prov][k]
			deps = append(deps, p.add(prov, ActionAddGroup, at, &it, "mover: add new pack access", dep))
		}
		if dep != "" {
			p.add(prov, ActionActivate, at, nil, "mover: activate new app", deps...)
		}
	}
	for _, prov := range oldProv {
		var adds []string
		for _, a := range p.actions {
			if a.Provider == prov && (a.Kind == ActionAddGroup || a.Kind == ActionCreate) {
				adds = append(adds, a.Key)
			}
		}
		_, keep := newIdx[prov]
		for _, k := range sortedKeys(oldIdx[prov]) {
			if _, still := newIdx[prov][k]; still {
				continue
			}
			it := oldIdx[prov][k]
			p.add(prov, ActionRemoveGroup, removeAt, &it, "mover: remove old pack access after grace period", adds...)
		}
		if !keep {
			p.add(prov, ActionSuspend, removeAt, nil, "mover: app no longer in pack, suspend after grace period", adds...)
		}
	}
}

func (p *planner) leaver() {
	_, provs := packIndex(p.ev.OldPack)
	suspendAt := p.localAt(0, LeaverSuspendHour)
	deleteAt := p.localAt(LeaverDeleteAfterDays, LeaverDeleteHour)
	for _, prov := range provs {
		sk := p.add(prov, ActionSuspend, suspendAt, nil, "leaver: suspend on last day")
		p.add(prov, ActionDelete, deleteAt, nil, "leaver: delete after 90 day retention", sk)
	}
}

// DefaultCapabilities lists static capabilities of the built-in providers.
var DefaultCapabilities = map[string]Capabilities{
	"google":    Full(),
	"slack":     Full(),
	"jira":      Full(),
	"github":    Full(), // suspend = remove org membership, activate = re-invite
	"gitlab":    Full(),
	"zoho":      {API: true, Create: true, Update: true, Suspend: true, Activate: true, Delete: true},
	"microsoft": Full(),
	"notion":    {},
	"figma":     {},
	"zoom":      {},
	"aws_iam":   {},
}
