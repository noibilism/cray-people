package integrations

// Account linking: people who already held an account in an app before the platform managed it (the normal
// situation at go-live) get a row in integration_accounts so the leaver and mover plans act on it.
//
//	email apps  (Google Workspace, Slack, Jira, Microsoft 365): found by the work email on the employee record, state active.
//	handle apps (GitHub, GitLab, Zoho Books, Notion, Figma, Zoom, AWS): the person gives a handle, the link is pending and
//	            unverified (verified=false) until an admin confirms it. Unverified links are never planned against.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/providers"
)

const (
	linkModeEmail  = "email"
	linkModeHandle = "handle"

	permManage      = "integrations:manage"
	maxLinkEmployee = 2000
	inviteCooldown  = 7 * 24 * time.Hour
	lookupTimeout   = 15 * time.Second
	appsPagePath    = "/employee/apps"

	// One link-existing request may spend at most min(linkBudgetMax, linkBudgetShare of REQUEST_TIMEOUT) on provider calls:
	// the request transaction dies with the request, so the writes that follow the lookups need headroom.
	linkBudgetMax   = 20 * time.Second
	linkBudgetShare = 0.6

	// Provider lookups of the employee self link run inside the request transaction (one pooled connection each), so a
	// tenant gets a few at a time; the others wait briefly and then get a retryable 429.
	lookupSlotsPerTenant = 4
	lookupSlotWait       = 3 * time.Second
)

// Test hooks (set from export_test.go): zero means the production value.
var (
	linkBudgetOverride  atomic.Int64 // nanoseconds
	lookupSlotsOverride atomic.Int64
	lookupWaitOverride  atomic.Int64 // nanoseconds
)

// linkBudget is the time one link-existing request may spend on provider lookups.
func linkBudget() time.Duration {
	if o := linkBudgetOverride.Load(); o > 0 {
		return time.Duration(o)
	}
	rt := 30 * time.Second
	if cfg := core.AppConfig(); cfg != nil && cfg.RequestTimeout > 0 {
		rt = cfg.RequestTimeout
	}
	b := time.Duration(float64(rt) * linkBudgetShare)
	if b > linkBudgetMax {
		b = linkBudgetMax
	}
	return b
}

var lookupSlots = struct {
	mu  sync.Mutex
	cap int
	m   map[uuid.UUID]chan struct{}
}{m: map[uuid.UUID]chan struct{}{}}

// acquireLookupSlot reserves one of the tenant's provider lookup slots; release must be called exactly once.
func acquireLookupSlot(ctx context.Context, tenantID uuid.UUID) (func(), error) {
	n := lookupSlotsPerTenant
	if o := int(lookupSlotsOverride.Load()); o > 0 {
		n = o
	}
	lookupSlots.mu.Lock()
	if lookupSlots.cap != n {
		lookupSlots.cap, lookupSlots.m = n, map[uuid.UUID]chan struct{}{}
	}
	ch := lookupSlots.m[tenantID]
	if ch == nil {
		ch = make(chan struct{}, n)
		lookupSlots.m[tenantID] = ch
	}
	lookupSlots.mu.Unlock()
	wait := lookupSlotWait
	if o := lookupWaitOverride.Load(); o > 0 {
		wait = time.Duration(o)
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-t.C:
		return nil, core.ErrRateLimited(max(1, int(wait/time.Second)))
	case <-ctx.Done():
		return nil, core.ErrRateLimited(1)
	}
}

// emailLinkProviders can be matched by work email; every other provider is a handle provider.
var emailLinkProviders = map[string]bool{"google_workspace": true, "slack": true, "jira": true, "microsoft_365": true}

func linkMode(d *providerDef) string {
	if emailLinkProviders[d.ID] {
		return linkModeEmail
	}
	return linkModeHandle
}

var handleRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@+\-]{0,99}$`)

// validHandle checks a user supplied handle: 1 to 100 characters, letters, digits and . _ @ + -, starting alphanumeric.
func validHandle(h string) bool { return handleRe.MatchString(h) }

// ---------- shared helpers ----------

// accountRow is one integration_accounts row with its link metadata.
type accountRow struct {
	ID           uuid.UUID
	EmployeeID   uuid.UUID
	Provider     string
	ExternalID   string
	State        string
	Handle       string
	Source       string
	Verified     bool
	LinkedAt     *time.Time
	LastActionAt *time.Time
	UpdatedAt    time.Time
}

const accountCols = `id, employee_id, provider, external_id, state, handle, link_source, verified, linked_at, last_action_at, updated_at`

func scanAccount(r rowScanner) (accountRow, error) {
	var a accountRow
	var la, lt sql.NullTime
	if err := r.Scan(&a.ID, &a.EmployeeID, &a.Provider, &a.ExternalID, &a.State, &a.Handle, &a.Source, &a.Verified, &la, &lt, &a.UpdatedAt); err != nil {
		return a, err
	}
	if la.Valid {
		a.LinkedAt = &la.Time
	}
	if lt.Valid {
		a.LastActionAt = &lt.Time
	}
	return a, nil
}

// display is the value shown to people: the handle for handle links, otherwise the provider's id.
func (a accountRow) display() string {
	if a.Source == "linked_handle" && a.Handle != "" {
		return a.Handle
	}
	return a.ExternalID
}

func (a accountRow) linkedAt() *time.Time {
	if a.LinkedAt != nil {
		return a.LinkedAt
	}
	t := a.UpdatedAt
	return &t
}

// connectedConnectors returns the tenant's connectors that are not disconnected, by provider id.
func connectedConnectors(ctx context.Context, db core.DBTX, tenantID uuid.UUID) (map[string]*connector, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+connectorCols+` FROM integration_connectors WHERE tenant_id=$1 AND status <> 'disconnected'`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*connector{}
	for rows.Next() {
		c, err := scanConnector(rows)
		if err != nil {
			return nil, err
		}
		out[c.Def.ID] = c
	}
	return out, rows.Err()
}

// errAccountNotFound is the 404 code the self service link answers when the directory has no such account.
func errAccountNotFound(name string) *core.AppError {
	return &core.AppError{Status: 404, Code: "account_not_found", Message: "We could not find a " + name + " account for your work email"}
}

func errAppNotConnected(name string) *core.AppError {
	return &core.AppError{Status: 409, Code: "app_not_connected", Message: name + " is not connected to Happy People yet"}
}

// findAccount asks the connected directory for the account that owns email (read only, bounded, SSRF safe client).
// limit (when positive) caps the call below lookupTimeout so a batch never runs past its budget.
func findAccount(ctx context.Context, tenantID uuid.UUID, c *connector, email string, limit time.Duration) (string, bool, error) {
	p, err := providerFor(tenantID, c, loadPlatformConfig())
	if err != nil {
		return "", false, err
	}
	l, ok := p.(providers.AccountLookup)
	if !ok {
		return "", false, providers.ErrUnsupported
	}
	to := lookupTimeout
	if limit > 0 && limit < to {
		to = limit
	}
	cx, cancel := context.WithTimeout(ctx, to)
	defer cancel()
	return l.FindAccount(cx, email)
}

// selfUpstreamErr is the answer on employee (/me) paths: a fixed message, the provider's own text is only logged.
func selfUpstreamErr(ctx contractshttp.Context, provider string, err error) *core.AppError {
	core.LogFor(ctx).Warn("self link lookup failed", "provider", provider, "err", describeProviderError(err))
	return &core.AppError{Status: 502, Code: "app_unavailable", Message: "The app could not be reached. Try again in a few minutes."}
}

// ---------- employee self service ----------

type meEmployeeRow struct {
	ID       uuid.UUID
	Email    string
	Status   string
	EntityID uuid.UUID
}

// meEmployeeRec resolves the signed in user's own employee record. It never takes an id or an email from the client.
func meEmployeeRec(ctx contractshttp.Context) (*core.Principal, *meEmployeeRow, error) {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return nil, nil, core.ErrUnauthenticated("")
	}
	var e meEmployeeRow
	err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT id, work_email, status, entity_id FROM employees WHERE tenant_id=$1 AND user_id=$2`, p.TenantID, p.UserID).
		Scan(&e.ID, &e.Email, &e.Status, &e.EntityID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, core.ErrNotFound("Employee record")
	}
	if err != nil {
		return nil, nil, core.ErrInternal(err)
	}
	return p, &e, nil
}

type meAppOut struct {
	Provider   string     `json:"provider"`
	Name       string     `json:"name"`
	Available  bool       `json:"available"`
	LinkMode   string     `json:"link_mode"`
	State      string     `json:"state"`
	ExternalID string     `json:"external_id"`
	LinkedAt   *time.Time `json:"linked_at"`
}

func meAppView(d *providerDef, available bool, a *accountRow) meAppOut {
	o := meAppOut{Provider: d.ID, Name: d.Name, Available: available, LinkMode: linkMode(d), State: "not_linked"}
	if a != nil {
		o.State, o.ExternalID, o.LinkedAt = a.State, a.display(), a.linkedAt()
	}
	return o
}

func loadEmployeeAccounts(ctx context.Context, db core.DBTX, tenantID, employeeID uuid.UUID) (map[string]accountRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+accountCols+` FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2`, tenantID, employeeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]accountRow{}
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out[a.Provider] = a
	}
	return out, rows.Err()
}

// MyApps handles GET /me/apps.
func MyApps(ctx contractshttp.Context) contractshttp.Response {
	p, emp, err := meEmployeeRec(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	conns, err := connectedConnectors(ctx, db, p.TenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	accts, err := loadEmployeeAccounts(ctx, db, p.TenantID, emp.ID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	out := make([]meAppOut, 0, len(catalogue))
	for i := range catalogue {
		d := &catalogue[i]
		var a *accountRow
		if r, ok := accts[d.ID]; ok {
			a = &r
		}
		out = append(out, meAppView(d, conns[d.ID] != nil, a))
	}
	return core.OK(ctx, out)
}

type linkReq struct {
	Handle string `json:"handle" validate:"max=100"`
}

// errHandleInUse is the 409 for a handle another person already holds confirmed in the same app.
func errHandleInUse() *core.AppError {
	return &core.AppError{Status: 409, Code: "handle_in_use", Message: "That username is already linked to another person. Check it, or ask HR to look into it"}
}

func errHandleLocked() *core.AppError {
	return &core.AppError{Status: 409, Code: "handle_locked", Message: "Your username is waiting for HR to confirm. If it is wrong, ask HR to reject it, then send the right one"}
}

// handleTaken reports whether a confirmed link of another employee already holds this handle (case insensitive).
func handleTaken(ctx context.Context, db core.DBTX, tenantID uuid.UUID, provider, handle string, except uuid.UUID) (bool, error) {
	var taken bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM integration_accounts WHERE tenant_id=$1 AND provider=$2 AND employee_id <> $3
		AND verified AND link_source='linked_handle' AND state <> 'deleted' AND lower(handle) = lower($4))`, tenantID, provider, except, handle).Scan(&taken)
	return taken, err
}

// MyLinkApp handles POST /me/apps/{provider}/link. Idempotent: a link that already exists is returned unchanged.
// Email apps are matched on the work email held on the employee record only. Handle apps record the handle as pending;
// once submitted the employee cannot replace it (HR rejects it first), so what HR confirms is what was shown to HR.
func MyLinkApp(ctx contractshttp.Context) contractshttp.Response {
	d, err := providerFromPath(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req linkReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, emp, err := meEmployeeRec(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if emp.Status == "terminated" {
		return core.Fail(ctx, core.ErrForbidden("Your employment has ended"))
	}
	db := core.DBFor(ctx)
	conns, err := connectedConnectors(ctx, db, p.TenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	c := conns[d.ID]
	if c == nil {
		return core.Fail(ctx, errAppNotConnected(d.Name))
	}
	byHandle := linkMode(d) == linkModeHandle

	// A verified, suspended or deleted link is never rewritten by the employee. Only the handle path holds a row lock
	// (it has no provider call in between); the email path looks up first and writes with a guarded upsert.
	lock := ""
	if byHandle {
		lock = " FOR UPDATE"
	}
	var cur *accountRow
	row, err := scanAccount(db.QueryRowContext(ctx, `SELECT `+accountCols+` FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider=$3`+lock, p.TenantID, emp.ID, d.ID))
	switch {
	case err == nil:
		cur = &row
	case errors.Is(err, sql.ErrNoRows):
	default:
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if cur != nil && (cur.Verified || cur.State != "pending") {
		return core.OK(ctx, meAppView(d, true, cur))
	}

	var n accountRow
	if byHandle {
		handle := strings.TrimSpace(req.Handle)
		if !validHandle(handle) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"handle": "must be 1 to 100 characters: letters, digits and . _ @ + -"}))
		}
		if cur != nil { // pending and unconfirmed: the same handle again is a no-op, a different one needs HR to reject first
			if cur.Handle == handle {
				return core.OK(ctx, meAppView(d, true, cur))
			}
			return core.Fail(ctx, errHandleLocked())
		}
		if taken, terr := handleTaken(ctx, db, p.TenantID, d.ID, handle, emp.ID); terr != nil {
			return core.Fail(ctx, core.ErrInternal(terr))
		} else if taken {
			return core.Fail(ctx, errHandleInUse())
		}
		n, err = scanAccount(db.QueryRowContext(ctx, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state, items, updated_at, link_source, handle, verified, linked_at, linked_by)
			VALUES ($1,$2,$3,'','pending','[]'::jsonb,now(),'linked_handle',$4,false,now(),$5)
			ON CONFLICT (tenant_id, employee_id, provider) DO NOTHING RETURNING `+accountCols, p.TenantID, emp.ID, d.ID, handle, p.UserID))
	} else {
		release, aerr := acquireLookupSlot(ctx, p.TenantID)
		if aerr != nil {
			return core.Fail(ctx, aerr)
		}
		id, found, ferr := findAccount(ctx, p.TenantID, c, emp.Email, 0)
		release()
		if ferr != nil {
			return core.Fail(ctx, selfUpstreamErr(ctx, d.ID, ferr))
		}
		if !found {
			return core.Fail(ctx, errAccountNotFound(d.Name))
		}
		n, err = scanAccount(db.QueryRowContext(ctx, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state, items, updated_at, link_source, handle, verified, linked_at, linked_by)
			VALUES ($1,$2,$3,$4,'active','[]'::jsonb,now(),'linked_email','',true,now(),$5)
			ON CONFLICT (tenant_id, employee_id, provider) DO UPDATE SET external_id=EXCLUDED.external_id, state='active', link_source='linked_email', handle='', verified=true, linked_at=now(), updated_at=now(), linked_by=EXCLUDED.linked_by
				WHERE integration_accounts.verified = false AND integration_accounts.state = 'pending'
			RETURNING `+accountCols, p.TenantID, emp.ID, d.ID, id, p.UserID))
	}
	if errors.Is(err, sql.ErrNoRows) { // lost a race: report what is there (a different pending handle is still locked)
		r, rerr := scanAccount(db.QueryRowContext(ctx, `SELECT `+accountCols+` FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider=$3`, p.TenantID, emp.ID, d.ID))
		if rerr != nil {
			return core.Fail(ctx, core.ErrInternal(rerr))
		}
		if byHandle && !r.Verified && r.State == "pending" && r.Handle != strings.TrimSpace(req.Handle) {
			return core.Fail(ctx, errHandleLocked())
		}
		return core.OK(ctx, meAppView(d, true, &r))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	ent := emp.EntityID
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.account.link", ObjectType: "integration_account", ObjectID: n.ID.String(), EntityID: &ent,
		After: map[string]any{"provider": d.ID, "state": n.State, "mode": linkMode(d), "employee_id": emp.ID.String(), "self_service": true}})
	return core.OK(ctx, meAppView(d, true, &n))
}

// ---------- admin: scope helpers ----------

type linkEmp struct {
	ID       uuid.UUID
	Name     string
	Email    string
	UserID   *uuid.UUID
	EntityID uuid.UUID
	Status   string
}

func manageScope(ctx contractshttp.Context) (*core.Principal, core.Scope, error) {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return nil, core.Scope{}, core.ErrUnauthenticated("")
	}
	sc, ok := p.ScopeFor(permManage)
	if !ok {
		return nil, core.Scope{}, core.ErrForbidden("")
	}
	return p, sc, nil
}

func pgUUIDArray(ids []uuid.UUID) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = id.String()
	}
	return "{" + strings.Join(s, ",") + "}"
}

// scopedEmployees returns employees inside the caller's scope. With ids it returns exactly those (404 when one is
// unknown, in another tenant or outside the scope: existence is never revealed); without ids it returns the
// non terminated employees of the scope, at most limit+1 rows so the caller can tell the list was cut.
// order is an optional list of provider ids: employees missing the most of them come first.
// after (when not Nil and no ids are given) resumes a default selection after that employee id.
func scopedEmployees(ctx context.Context, db core.DBTX, tenantID uuid.UUID, sc core.Scope, ids []uuid.UUID, after uuid.UUID, order []string, limit int) ([]linkEmp, error) {
	where, sargs := sc.SQL("e.user_id", "e.entity_id", 2)
	args := append([]any{tenantID}, sargs...)
	q := `SELECT e.id, trim(e.first_name || ' ' || e.last_name), e.work_email, e.user_id, e.entity_id, e.status FROM employees e WHERE e.tenant_id=$1 AND ` + where
	if len(ids) > 0 {
		args = append(args, pgUUIDArray(ids))
		q += fmt.Sprintf(` AND e.id = ANY($%d::uuid[])`, len(args))
	} else {
		q += ` AND e.status <> 'terminated'`
		if after != uuid.Nil {
			args = append(args, after)
			q += fmt.Sprintf(` AND e.id > $%d`, len(args))
		}
	}
	if len(order) > 0 {
		args = append(args, "{"+strings.Join(order, ",")+"}")
		q += fmt.Sprintf(` ORDER BY (SELECT count(*) FROM integration_accounts a WHERE a.tenant_id=e.tenant_id AND a.employee_id=e.id AND a.provider = ANY($%d::text[])), e.id`, len(args))
	} else {
		q += ` ORDER BY e.id`
	}
	args = append(args, limit+1)
	q += fmt.Sprintf(` LIMIT $%d`, len(args))
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []linkEmp
	for rows.Next() {
		var e linkEmp
		var uid uuid.NullUUID
		if err := rows.Scan(&e.ID, &e.Name, &e.Email, &uid, &e.EntityID, &e.Status); err != nil {
			return nil, err
		}
		if uid.Valid {
			id := uid.UUID
			e.UserID = &id
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func parseIDs(in []string, field string) ([]uuid.UUID, error) {
	seen := map[uuid.UUID]bool{}
	var out []uuid.UUID
	for i, s := range in {
		id, err := uuid.Parse(strings.TrimSpace(s))
		if err != nil {
			return nil, core.ErrValidation(map[string]string{fmt.Sprintf("%s[%d]", field, i): "must be a valid UUID"})
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if len(out) > maxLinkEmployee {
		return nil, core.ErrValidation(map[string]string{field: fmt.Sprintf("at most %d employees per request", maxLinkEmployee)})
	}
	return out, nil
}

// selectEmployees resolves the request's employee_ids (or the default set) and reports whether the default set was cut.
// The result is ordered by employee id (stable, so a resumed run can continue after the last id it finished).
func selectEmployees(ctx context.Context, db core.DBTX, tenantID uuid.UUID, sc core.Scope, rawIDs []string, rawAfter string, order []string) ([]linkEmp, bool, error) {
	ids, err := parseIDs(rawIDs, "employee_ids")
	if err != nil {
		return nil, false, err
	}
	after := uuid.Nil
	if rawAfter != "" {
		if after, err = uuid.Parse(strings.TrimSpace(rawAfter)); err != nil {
			return nil, false, core.ErrValidation(map[string]string{"after": "must be a valid UUID"})
		}
	}
	emps, err := scopedEmployees(ctx, db, tenantID, sc, ids, after, order, maxLinkEmployee)
	if err != nil {
		return nil, false, core.ErrInternal(err)
	}
	cut := false
	if len(ids) > 0 {
		if len(emps) != len(ids) {
			return nil, false, core.ErrNotFound("Employee")
		}
		if after != uuid.Nil { // resume: the ids stay validated as a whole, only the ones after the cursor are processed
			kept := emps[:0]
			for _, e := range emps {
				if e.ID.String() > after.String() {
					kept = append(kept, e)
				}
			}
			emps = kept
		}
	} else if len(emps) > maxLinkEmployee {
		emps, cut = emps[:maxLinkEmployee], true
	}
	sort.Slice(emps, func(i, j int) bool { return emps[i].ID.String() < emps[j].ID.String() })
	return emps, cut, nil
}

// ---------- admin: coverage ----------

type coverageOut struct {
	Provider  string `json:"provider"`
	Name      string `json:"name"`
	LinkMode  string `json:"link_mode"`
	Active    int    `json:"active"`
	Pending   int    `json:"pending"`
	NotLinked int    `json:"not_linked"`
	Total     int    `json:"total"`
}

// Coverage handles GET /admin/integrations/coverage: per connected app, how many employees in scope hold a linked
// account. active counts active and suspended accounts, pending counts accounts waiting (a handle nobody confirmed
// or a joiner account not yet activated), not_linked is everyone else. Terminated employees are not counted.
func Coverage(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := manageScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	conns, err := connectedConnectors(ctx, db, p.TenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var provs []string
	for i := range catalogue {
		if conns[catalogue[i].ID] != nil {
			provs = append(provs, catalogue[i].ID)
		}
	}
	out := []coverageOut{}
	if len(provs) == 0 {
		return core.OK(ctx, out)
	}
	where, sargs := sc.SQL("e.user_id", "e.entity_id", 3)
	args := append([]any{p.TenantID, "{" + strings.Join(provs, ",") + "}"}, sargs...)
	rows, err := db.QueryContext(ctx, `SELECT pr.provider,
			count(*) FILTER (WHERE a.state IN ('active','suspended')),
			count(*) FILTER (WHERE a.state = 'pending'),
			count(*)
		FROM unnest($2::text[]) AS pr(provider)
		CROSS JOIN employees e
		LEFT JOIN integration_accounts a ON a.tenant_id=e.tenant_id AND a.employee_id=e.id AND a.provider=pr.provider
		WHERE e.tenant_id=$1 AND e.status <> 'terminated' AND `+where+` GROUP BY pr.provider`, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	byProv := map[string]coverageOut{}
	for rows.Next() {
		var c coverageOut
		if err := rows.Scan(&c.Provider, &c.Active, &c.Pending, &c.Total); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		byProv[c.Provider] = c
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for _, id := range provs {
		d := catalogueByID[id]
		c := byProv[id] // an app with nobody in scope reports zeros
		c.Provider, c.Name, c.LinkMode = id, d.Name, linkMode(d)
		c.NotLinked = c.Total - c.Active - c.Pending
		out = append(out, c)
	}
	return core.OK(ctx, out)
}

// ---------- admin: link existing ----------

type linkExistingReq struct {
	EmployeeIDs []string `json:"employee_ids" validate:"max=2000"`
	Providers   []string `json:"providers" validate:"max=11"`
	DryRun      bool     `json:"dry_run"`
	After       string   `json:"after" validate:"max=40"` // resume cursor: summary.next_after of an earlier, cut short run
}

type linkRowOut struct {
	EmployeeID uuid.UUID `json:"employee_id"`
	Name       string    `json:"name"`
	Provider   string    `json:"provider"`
	Result     string    `json:"result"` // linked | already | not_found | unsupported | skipped | error
	ExternalID string    `json:"external_id,omitempty"`
	Error      string    `json:"error,omitempty"`
}

// pgTextArray renders values as a Postgres text[] literal with every element quoted.
func pgTextArray(vals []string) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, v := range vals {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('"')
		b.WriteString(strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v))
		b.WriteByte('"')
	}
	b.WriteByte('}')
	return b.String()
}

const maxAuditLinks = 500

// LinkExisting handles POST /admin/integrations/link-existing.
//
// Two phases: provider lookups first (read only, bounded by linkBudget so the request transaction has time left), then
// every found link is stored in ONE statement. A row is reported "linked" only when that statement stored it. When the
// budget runs out the rest is not attempted: summary.truncated is true, summary.remaining counts the employee and app
// pairs left and summary.next_after is the cursor to send as "after" to continue (running it again without it works
// too: rows that are already linked are skipped).
func LinkExisting(ctx contractshttp.Context) contractshttp.Response {
	var req linkExistingReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, sc, err := manageScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	conns, err := connectedConnectors(ctx, db, p.TenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var targets []*providerDef
	if len(req.Providers) == 0 {
		for i := range catalogue {
			if d := &catalogue[i]; conns[d.ID] != nil && linkMode(d) == linkModeEmail {
				targets = append(targets, d)
			}
		}
	} else {
		seen := map[string]bool{}
		for i, id := range req.Providers {
			d, ok := lookupProvider(id)
			switch {
			case !ok:
				return core.Fail(ctx, core.ErrValidation(map[string]string{fmt.Sprintf("providers[%d]", i): "is not a known app"}))
			case conns[d.ID] == nil:
				return core.Fail(ctx, core.ErrValidation(map[string]string{fmt.Sprintf("providers[%d]", i): d.Name + " is not connected"}))
			}
			if !seen[id] {
				seen[id] = true
				targets = append(targets, d)
			}
		}
	}
	ids := make([]string, len(targets))
	for i, d := range targets {
		ids[i] = d.ID
	}
	emps, cut, err := selectEmployees(ctx, db, p.TenantID, sc, req.EmployeeIDs, req.After, ids)
	if err != nil {
		return core.Fail(ctx, err)
	}

	// what is already there, one query
	existing := map[string]bool{}
	if len(emps) > 0 && len(targets) > 0 {
		eids := make([]uuid.UUID, len(emps))
		for i, e := range emps {
			eids[i] = e.ID
		}
		rows, err := db.QueryContext(ctx, `SELECT employee_id, provider FROM integration_accounts WHERE tenant_id=$1 AND employee_id = ANY($2::uuid[]) AND provider = ANY($3::text[])`,
			p.TenantID, pgUUIDArray(eids), "{"+strings.Join(ids, ",")+"}")
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		for rows.Next() {
			var e uuid.UUID
			var prov string
			if err := rows.Scan(&e, &prov); err != nil {
				rows.Close()
				return core.Fail(ctx, core.ErrInternal(err))
			}
			existing[e.String()+"|"+prov] = true
		}
		rows.Close()
	}

	// phase 1: lookups. Once the budget is spent nothing more is attempted (not listed, counted in remaining); an employee
	// that was only partly done is redone by the next run, which skips what is already linked.
	out := make([]linkRowOut, 0, len(emps)*len(targets))
	var hits []int // indexes into out of the rows to store
	sum := map[string]int{"linked": 0, "already": 0, "not_found": 0, "unsupported": 0, "skipped": 0, "error": 0}
	deadline := time.Now().Add(linkBudget())
	remaining, exhausted := 0, false
	lastDone := req.After
	for _, e := range emps {
		for _, d := range targets {
			if exhausted {
				remaining++
				continue
			}
			row := linkRowOut{EmployeeID: e.ID, Name: e.Name, Provider: d.ID}
			switch {
			case e.Status == "terminated":
				row.Result, row.Error = "skipped", "Left the company"
			case existing[e.ID.String()+"|"+d.ID]:
				row.Result = "already"
			case linkMode(d) != linkModeEmail:
				row.Result = "unsupported" // a handle cannot be discovered: the person links it themselves
			default:
				left := time.Until(deadline)
				if left <= 0 {
					exhausted = true
					remaining++
					continue
				}
				id, ok, ferr := findAccount(ctx, p.TenantID, conns[d.ID], e.Email, left)
				switch {
				case ferr != nil:
					row.Result, row.Error = "error", describeProviderError(ferr)
				case !ok:
					row.Result = "not_found"
				default:
					row.Result, row.ExternalID = "linked", id // would link; stored below unless dry_run
					hits = append(hits, len(out))
				}
			}
			sum[row.Result]++
			out = append(out, row)
		}
		if !exhausted {
			lastDone = e.ID.String()
		}
	}
	nextAfter := ""
	if exhausted {
		nextAfter = lastDone
	}

	// phase 2: store every found link in one statement; only rows it stored stay "linked"
	if !req.DryRun && len(hits) > 0 {
		emp, prov, ext := make([]string, len(hits)), make([]string, len(hits)), make([]string, len(hits))
		for i, h := range hits {
			emp[i], prov[i], ext[i] = out[h].EmployeeID.String(), out[h].Provider, out[h].ExternalID
		}
		stored := map[string]bool{}
		rows, err := db.QueryContext(ctx, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state, items, updated_at, link_source, verified, linked_at, linked_by)
			SELECT $1::uuid, x.emp, x.prov, x.ext, 'active', '[]'::jsonb, now(), 'linked_email', true, now(), $5::uuid FROM unnest($2::uuid[], $3::text[], $4::text[]) AS x(emp, prov, ext)
			ON CONFLICT (tenant_id, employee_id, provider) DO NOTHING RETURNING employee_id, provider`, p.TenantID, pgUUIDArray(parseUUIDs(emp)), pgTextArray(prov), pgTextArray(ext), p.UserID)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		for rows.Next() {
			var e uuid.UUID
			var pr string
			if err := rows.Scan(&e, &pr); err != nil {
				rows.Close()
				return core.Fail(ctx, core.ErrInternal(err))
			}
			stored[e.String()+"|"+pr] = true
		}
		rerr := rows.Err()
		rows.Close()
		if rerr != nil {
			return core.Fail(ctx, core.ErrInternal(rerr))
		}
		for _, h := range hits {
			r := &out[h]
			if !stored[r.EmployeeID.String()+"|"+r.Provider] { // a row appeared meanwhile: left untouched
				sum["linked"]--
				sum["already"]++
				r.Result, r.ExternalID = "already", ""
			}
		}
	}
	if !req.DryRun {
		var links []map[string]string
		for _, h := range hits {
			if r := out[h]; r.Result == "linked" && len(links) < maxAuditLinks {
				links = append(links, map[string]string{"employee_id": r.EmployeeID.String(), "provider": r.Provider})
			}
		}
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.account.link_existing", ObjectType: "integration", ObjectID: p.TenantID.String(),
			After: map[string]any{"employees": len(emps), "providers": ids, "linked": sum["linked"], "already": sum["already"], "not_found": sum["not_found"], "skipped": sum["skipped"], "errors": sum["error"],
				"remaining": remaining, "links": links}})
	}
	summary := map[string]any{
		"dry_run": req.DryRun, "employees": len(emps), "truncated": cut || exhausted, "remaining": remaining,
		"linked": sum["linked"], "already": sum["already"], "not_found": sum["not_found"], "unsupported": sum["unsupported"], "skipped": sum["skipped"], "error": sum["error"],
	}
	if exhausted {
		summary["next_after"] = nextAfter
	}
	return core.Raw(ctx, 200, map[string]any{"data": out, "summary": summary})
}

func parseUUIDs(in []string) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(in))
	for _, s := range in {
		if id, err := uuid.Parse(s); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// ---------- admin: invites ----------

type inviteReq struct {
	EmployeeIDs []string `json:"employee_ids" validate:"max=2000"`
}

// LinkInvites handles POST /admin/integrations/link-invites: asks employees who have connected-but-unlinked apps to
// link them from /employee/apps. In app notification always, email through the configured mailer; nobody is invited
// twice within seven days.
//
// Concurrent requests of one tenant are serialised by an advisory lock held until commit, so the cooldown check and the
// invite rows cannot interleave (the loser sees the winner's rows). The invite rows are written first and the mails go out
// only after the transaction committed: at most once, a rolled back request never mails and a mail is never re-sent.
func LinkInvites(ctx contractshttp.Context) contractshttp.Response {
	var req inviteReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, sc, err := manageScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	conns, err := connectedConnectors(ctx, db, p.TenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var avail []string
	for i := range catalogue {
		if conns[catalogue[i].ID] != nil {
			avail = append(avail, catalogue[i].ID)
		}
	}
	emps, _, err := selectEmployees(ctx, db, p.TenantID, sc, req.EmployeeIDs, "", nil)
	if err != nil {
		return core.Fail(ctx, err)
	}
	invited, skipped := 0, 0
	reasons := map[string]int{"no_user": 0, "nothing_to_link": 0, "recently_invited": 0, "terminated": 0}
	if len(emps) == 0 || len(avail) == 0 {
		return core.OK(ctx, map[string]any{"invited": 0, "skipped": len(emps), "reasons": map[string]int{"no_user": 0, "nothing_to_link": len(emps), "recently_invited": 0, "terminated": 0}})
	}
	if _, err := db.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "link-invites:"+p.TenantID.String()); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	eids := make([]uuid.UUID, len(emps))
	for i, e := range emps {
		eids[i] = e.ID
	}
	arr := pgUUIDArray(eids)
	have := map[string]map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT employee_id, provider FROM integration_accounts WHERE tenant_id=$1 AND employee_id = ANY($2::uuid[])`, p.TenantID, arr)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for rows.Next() {
		var e uuid.UUID
		var prov string
		if err := rows.Scan(&e, &prov); err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if have[e.String()] == nil {
			have[e.String()] = map[string]bool{}
		}
		have[e.String()][prov] = true
	}
	rows.Close()
	recent := map[uuid.UUID]bool{}
	rows, err = db.QueryContext(ctx, `SELECT DISTINCT employee_id FROM integration_link_invites WHERE tenant_id=$1 AND employee_id = ANY($2::uuid[]) AND invited_at > $3`,
		p.TenantID, arr, time.Now().Add(-inviteCooldown))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for rows.Next() {
		var e uuid.UUID
		if err := rows.Scan(&e); err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		recent[e] = true
	}
	rows.Close()

	webURL := strings.TrimRight(core.Svc().Cfg.WebURL, "/")
	const title = "Connect your apps to Happy People"
	var mails []core.Message
	for _, e := range emps {
		var names []string
		for _, id := range avail {
			if !have[e.ID.String()][id] {
				names = append(names, catalogueByID[id].Name)
			}
		}
		switch {
		case e.Status == "terminated":
			skipped++
			reasons["terminated"]++
			continue
		case e.UserID == nil:
			skipped++
			reasons["no_user"]++
			continue
		case len(names) == 0:
			skipped++
			reasons["nothing_to_link"]++
			continue
		case recent[e.ID]:
			skipped++
			reasons["recently_invited"]++
			continue
		}
		body := "Link your existing work accounts (" + strings.Join(names, ", ") + ") so access is managed in one place and switched off correctly when someone leaves."
		if _, err := db.ExecContext(ctx, `INSERT INTO integration_link_invites (tenant_id, employee_id, invited_by) VALUES ($1,$2,$3)`, p.TenantID, e.ID, p.UserID); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if err := core.Notify(ctx, *e.UserID, "integrations.link_invite", title, body, appsPagePath); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		first := strings.Fields(e.Name)
		hello := "Hello"
		if len(first) > 0 {
			hello += " " + first[0]
		}
		mails = append(mails, core.Message{To: e.Email, Subject: title, Body: fmt.Sprintf("%s,\n\n%s\n\nOpen %s to link them. It takes a minute.\n", hello, body, webURL+appsPagePath)})
		invited++
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.account.link_invite", ObjectType: "integration", ObjectID: p.TenantID.String(),
		After: map[string]any{"invited": invited, "skipped": skipped}})
	if len(mails) > 0 {
		core.AfterCommit(ctx, func() {
			mc, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			for _, m := range mails {
				if merr := core.Mail().Send(mc, m); merr != nil {
					core.Log().Warn("link invite email failed")
				}
			}
		})
	}
	return core.OK(ctx, map[string]any{"invited": invited, "skipped": skipped, "reasons": reasons})
}

// ---------- admin: confirm / reject a pending link ----------

type accountOut struct {
	ID           uuid.UUID  `json:"id"`
	EmployeeID   uuid.UUID  `json:"employee_id"`
	Provider     string     `json:"provider"`
	Name         string     `json:"name"`
	State        string     `json:"state"`
	ExternalID   string     `json:"external_id"`
	Handle       string     `json:"handle"`      // the username the employee submitted (handle links only)
	ProfileURL   string     `json:"profile_url"` // where an admin can look the username up (when the app has public profiles)
	Verified     bool       `json:"verified"`
	LinkSource   string     `json:"link_source"`
	CanDisable   bool       `json:"can_disable"`
	LastActionAt *time.Time `json:"last_action_at"`
}

var profileHandleRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)

// profileURL is a public profile address for a submitted handle, so an admin can check who owns it before confirming.
// Only apps with stable public profile URLs have one; anything else (or an unusual handle) gives "".
func profileURL(provider, handle string) string {
	if !profileHandleRe.MatchString(handle) {
		return ""
	}
	switch provider {
	case "github":
		return "https://github.com/" + url.PathEscape(handle)
	case "gitlab":
		return "https://gitlab.com/" + url.PathEscape(handle)
	}
	return ""
}

func accountView(a accountRow) accountOut {
	name := a.Provider
	if d, ok := lookupProvider(a.Provider); ok {
		name = d.Name
	}
	o := accountOut{ID: a.ID, EmployeeID: a.EmployeeID, Provider: a.Provider, Name: name, State: a.State, ExternalID: a.display(), Verified: a.Verified,
		LinkSource: a.Source, CanDisable: a.Verified && (a.State == "active" || a.State == "pending"), LastActionAt: a.LastActionAt}
	if a.Source == "linked_handle" {
		o.Handle, o.ProfileURL = a.Handle, profileURL(a.Provider, a.Handle)
	}
	return o
}

// lockAccount loads one account FOR UPDATE inside the caller's scope. Unknown, foreign tenant and out of scope are all 404.
func lockAccount(ctx contractshttp.Context, sc core.Scope, tenantID uuid.UUID) (*accountRow, uuid.UUID, error) {
	id, err := pathUUID(ctx, "id", "Account")
	if err != nil {
		return nil, uuid.Nil, err
	}
	db := core.DBFor(ctx)
	var ent uuid.UUID
	a, err := scanAccount(db.QueryRowContext(ctx, `SELECT `+accountCols+` FROM integration_accounts WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, uuid.Nil, core.ErrNotFound("Account")
	}
	if err != nil {
		return nil, uuid.Nil, core.ErrInternal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT entity_id FROM employees WHERE tenant_id=$1 AND id=$2`, tenantID, a.EmployeeID).Scan(&ent); err != nil {
		return nil, uuid.Nil, core.ErrInternal(err)
	}
	if !sc.Allows(uuid.Nil, &ent, false) {
		return nil, uuid.Nil, core.ErrNotFound("Account")
	}
	return &a, ent, nil
}

type confirmReq struct {
	Handle string `json:"handle" validate:"max=100"`
}

func errHandleChanged() *core.AppError {
	return &core.AppError{Status: 409, Code: "handle_changed", Message: "The username is not the one you reviewed. Reload the person and check it again"}
}

// ConfirmAccount handles POST /admin/integrations/accounts/{id}/confirm {handle}: an admin checked the handle and says
// so by sending it back; pending -> active. The handle in the body must equal the stored one, and the update is guarded on
// it too, so what is confirmed is exactly what the admin looked at.
func ConfirmAccount(ctx contractshttp.Context) contractshttp.Response {
	var req confirmReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, sc, err := manageScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	a, ent, err := lockAccount(ctx, sc, p.TenantID)
	if err != nil { // unknown, other tenant, out of scope: 404 before anything about the body is said
		return core.Fail(ctx, err)
	}
	handle := strings.TrimSpace(req.Handle)
	if handle == "" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"handle": "is required: send the username you reviewed"}))
	}
	if a.Verified && a.State != "pending" {
		if a.Source == "linked_handle" && a.Handle != handle {
			return core.Fail(ctx, errHandleChanged())
		}
		return core.OK(ctx, accountView(*a)) // idempotent
	}
	if a.Verified || a.State != "pending" {
		return core.Fail(ctx, core.ErrConflict("This account is not a link waiting for confirmation"))
	}
	if a.Handle != handle {
		return core.Fail(ctx, errHandleChanged())
	}
	db := core.DBFor(ctx)
	sp, err := core.BeginSavepoint(ctx, db, "confirm_link")
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	n, err := scanAccount(db.QueryRowContext(ctx, `UPDATE integration_accounts SET state='active', verified=true, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 AND handle=$3 AND verified=false AND state='pending' RETURNING `+accountCols, p.TenantID, a.ID, handle))
	switch {
	case core.IsUniqueViolation(err): // another person already holds this username confirmed
		_ = sp.Rollback(ctx, db)
		return core.Fail(ctx, errHandleInUse())
	case errors.Is(err, sql.ErrNoRows):
		_ = sp.Rollback(ctx, db)
		return core.Fail(ctx, errHandleChanged())
	case err != nil:
		_ = sp.Rollback(ctx, db)
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := sp.Release(ctx, db); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.account.confirm", ObjectType: "integration_account", ObjectID: n.ID.String(), EntityID: &ent,
		After: map[string]any{"provider": n.Provider, "employee_id": n.EmployeeID.String(), "handle": handle}})
	return core.OK(ctx, accountView(n))
}

// RejectAccount handles POST /admin/integrations/accounts/{id}/reject: removes a pending, unconfirmed link.
func RejectAccount(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := manageScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	a, ent, err := lockAccount(ctx, sc, p.TenantID)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if a.Verified || a.State != "pending" {
		return core.Fail(ctx, core.ErrConflict("Only a link waiting for confirmation can be rejected"))
	}
	if _, err := core.DBFor(ctx).ExecContext(ctx, `DELETE FROM integration_accounts WHERE tenant_id=$1 AND id=$2 AND verified=false AND state='pending'`, p.TenantID, a.ID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.account.reject", ObjectType: "integration_account", ObjectID: a.ID.String(), EntityID: &ent,
		After: map[string]any{"provider": a.Provider, "employee_id": a.EmployeeID.String()}})
	return core.NoContent(ctx)
}

// ---------- admin: one person's accounts and disable ----------

// personForAccounts resolves {id} to an employee the caller may see through BOTH people:read and integrations:manage
// scopes. Anything else is 404 (never 403: existence of other tenants' or entities' people is not revealed).
func personForAccounts(ctx contractshttp.Context) (*core.Principal, *employeeInfo, error) {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return nil, nil, core.ErrUnauthenticated("")
	}
	isc, ok := p.ScopeFor(permManage)
	if !ok {
		return nil, nil, core.ErrForbidden("")
	}
	psc, ok := p.ScopeFor("people:read")
	if !ok {
		return nil, nil, core.ErrForbidden("")
	}
	id, err := pathUUID(ctx, "id", "Employee")
	if err != nil {
		return nil, nil, err
	}
	emp, err := loadEmployee(ctx, core.DBFor(ctx), p.TenantID, id)
	if err != nil {
		return nil, nil, core.ErrInternal(err)
	}
	if emp == nil || !isc.Allows(uuid.Nil, &emp.EntityID, false) || !psc.Allows(uuid.Nil, &emp.EntityID, false) {
		return nil, nil, core.ErrNotFound("Employee")
	}
	return p, emp, nil
}

// PersonAccounts handles GET /admin/people/{id}/accounts.
func PersonAccounts(ctx contractshttp.Context) contractshttp.Response {
	p, emp, err := personForAccounts(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	m, err := loadEmployeeAccounts(ctx, core.DBFor(ctx), p.TenantID, emp.ID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	out := make([]accountOut, 0, len(m))
	for i := range catalogue { // catalogue order is stable
		if a, ok := m[catalogue[i].ID]; ok {
			out = append(out, accountView(a))
		}
	}
	return core.OK(ctx, out)
}

type disableReq struct {
	Confirm bool   `json:"confirm"`
	Reason  string `json:"reason" validate:"max=300"`
}

const minDisableReason = 5

// leaverStatuses are the employment statuses for which switching an account off is the expected thing to do.
var leaverStatuses = map[string]bool{"terminated": true, "notice": true}

// adminIdentitySettings are connector settings that name the account the platform itself acts as.
var adminIdentitySettings = []string{"admin_email"}

func errDisableRefused(code, msg string) *core.AppError {
	return &core.AppError{Status: 422, Code: code, Message: msg}
}

// DisableAccount handles POST /admin/people/{id}/accounts/{provider}/disable {confirm?, reason?}: plans the provider's
// suspend action for this one account right now, through the same action table and worker as a leaver plan. The leaver
// plan never gates suspensions behind approval, so neither does this; it runs on the next worker tick.
//
// Guards, because this cuts access at once: it needs BOTH integrations:manage and people:read on the person (a plain
// IT admin gets 403); it refuses the acting admin's own record (cannot_disable_self) and the account the connector
// itself runs as (cannot_disable_admin_identity, for apps whose connector config names one, like Google's admin_email);
// and for a person who is not leaving (status other than notice or terminated) it needs {confirm:true, reason} with a
// reason of at least 5 characters, which is written to the audit log. An open request for the account is returned as is;
// after one failed or was cancelled a new one can be issued.
func DisableAccount(ctx contractshttp.Context) contractshttp.Response {
	d, err := providerFromPath(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req disableReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, emp, err := personForAccounts(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	a, err := scanAccount(db.QueryRowContext(ctx, `SELECT `+accountCols+` FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider=$3 FOR UPDATE`, p.TenantID, emp.ID, d.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return core.Fail(ctx, core.ErrNotFound("Account"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	switch {
	case !a.Verified:
		return core.Fail(ctx, core.ErrConflict("Confirm the link before disabling the account"))
	case a.State == "suspended" || a.State == "deleted":
		return core.Fail(ctx, core.ErrConflict("This account is already "+a.State))
	}
	if emp.UserID != nil && *emp.UserID == p.UserID {
		return core.Fail(ctx, errDisableRefused("cannot_disable_self", "You cannot disable your own account. Ask another administrator"))
	}
	conns, err := connectedConnectors(ctx, db, p.TenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if c := conns[d.ID]; c != nil {
		for _, k := range adminIdentitySettings {
			admin := strings.TrimSpace(c.Settings[k])
			if admin != "" && (strings.EqualFold(admin, emp.Email) || strings.EqualFold(admin, a.ExternalID) || strings.EqualFold(admin, a.Handle)) {
				return core.Fail(ctx, errDisableRefused("cannot_disable_admin_identity", "This is the account Happy People uses to manage "+d.Name+". Disabling it would stop all access changes in that app"))
			}
		}
	}
	reason := strings.TrimSpace(req.Reason)
	if !leaverStatuses[emp.Status] {
		fields := map[string]string{}
		if !req.Confirm {
			fields["confirm"] = "must be true: this person is not leaving, so disabling their account needs an explicit confirmation"
		}
		if len([]rune(reason)) < minDisableReason {
			fields["reason"] = fmt.Sprintf("is required for someone who is not leaving (at least %d characters)", minDisableReason)
		}
		if len(fields) > 0 {
			return core.Fail(ctx, core.ErrValidation(fields))
		}
	}

	// An open request for this account is returned as is (repeating a click is harmless).
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `SELECT id FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND provider=$3 AND kind='suspend' AND event_kind='manual'
		AND status IN ('awaiting_approval','pending','running','manual') ORDER BY created_at DESC LIMIT 1`, p.TenantID, emp.ID, d.ID).Scan(&id)
	switch {
	case err == nil:
	case errors.Is(err, sql.ErrNoRows):
		// New request. The key counts the earlier ones (the account row is locked, so the count is stable) instead of
		// hashing a timestamp: a request that failed or was cancelled never blocks issuing the next one.
		var prior int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND idempotency_key LIKE $3`,
			p.TenantID, emp.ID, "manual-disable:"+emp.ID.String()+":"+d.Registry+":%").Scan(&prior); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		spec := providers.UserSpec{Email: emp.Email, FirstName: emp.First, LastName: emp.Last, DisplayName: emp.fullName(),
			Entity: emp.EntityCode, Department: emp.DeptName, Role: emp.Title, Title: emp.Title}
		if a.Source != "provisioned" {
			spec = linkedRef{ExternalID: a.ExternalID, Handle: a.Handle, ByHandle: a.Source == "linked_handle"}.apply(spec)
		}
		why := "Disabled by an administrator"
		if reason != "" {
			why += ": " + reason
		}
		act := providers.Action{
			Key:      fmt.Sprintf("manual-disable:%s:%s:%d", emp.ID, d.Registry, prior+1),
			Provider: d.Registry, Kind: providers.ActionSuspend, User: spec, RunAt: time.Now().UTC(),
			Manual: !providers.DefaultCapabilities[d.Registry].Supports(providers.ActionSuspend),
			Reason: why,
		}
		inserted, err := insertAction(ctx, db, p.TenantID, emp, d, act, "manual", nil, "pending", &p.UserID)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if err := db.QueryRowContext(ctx, `SELECT id FROM integration_actions WHERE tenant_id=$1 AND idempotency_key=$2`, p.TenantID, act.Key).Scan(&id); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if inserted {
			ent := emp.EntityID
			after := map[string]any{"provider": d.ID, "employee_id": emp.ID.String(), "action_id": id.String(), "leaver": leaverStatuses[emp.Status]}
			if reason != "" {
				after["reason"] = reason
			}
			_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.account.disable", ObjectType: "integration_account", ObjectID: a.ID.String(), EntityID: &ent, After: after})
		}
	default:
		return core.Fail(ctx, core.ErrInternal(err))
	}
	act2, err := loadActivity(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, act2)
}
