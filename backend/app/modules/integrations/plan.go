package integrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/providers"
)

// employeeInfo is the read-only slice of an employee the planner needs.
type employeeInfo struct {
	ID                        uuid.UUID
	First, Last, Email, Title string
	Status                    string
	StartDate                 time.Time
	EntityID                  uuid.UUID
	EntityCode, EntityName    string
	Timezone                  string
	DeptName, DeptCode        string
	DeptAncestors             []string
	GradeName, GradeCode      string
	UserID                    *uuid.UUID
}

func (e employeeInfo) attrs() attrs {
	return attrs{DeptName: e.DeptName, DeptCode: e.DeptCode, EntityName: e.EntityName, EntityCode: e.EntityCode, GradeName: e.GradeName, GradeCode: e.GradeCode, Title: e.Title, DeptAncestors: e.DeptAncestors}
}

func (e employeeInfo) fullName() string { return strings.TrimSpace(e.First + " " + e.Last) }

// loadEmployee reads the allowed employee columns (people foundation table) with entity, department and grade names.
func loadEmployee(ctx context.Context, db core.DBTX, tenantID, employeeID uuid.UUID) (*employeeInfo, error) {
	var e employeeInfo
	var uid uuid.NullUUID
	var ancJSON []byte
	err := db.QueryRowContext(ctx, `SELECT e.id, e.first_name, e.last_name, e.work_email, e.job_title, e.status, e.start_date, e.entity_id,
			en.code, en.name, en.timezone, coalesce(d.name,''), coalesce(d.code,''), coalesce(g.name,''), coalesce(g.code,''), e.user_id,
			coalesce((SELECT json_agg(v) FROM (SELECT a.name AS v FROM departments a WHERE a.tenant_id=e.tenant_id AND a.id IN (SELECT department_ancestors(e.department_id)) AND a.id IS DISTINCT FROM e.department_id
				UNION ALL SELECT a.code FROM departments a WHERE a.tenant_id=e.tenant_id AND a.id IN (SELECT department_ancestors(e.department_id)) AND a.id IS DISTINCT FROM e.department_id) q), '[]'::json)
		FROM employees e JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id
		LEFT JOIN departments d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
		LEFT JOIN grades g ON g.tenant_id=e.tenant_id AND g.id=e.grade_id
		WHERE e.tenant_id=$1 AND e.id=$2`, tenantID, employeeID).
		Scan(&e.ID, &e.First, &e.Last, &e.Email, &e.Title, &e.Status, &e.StartDate, &e.EntityID, &e.EntityCode, &e.EntityName, &e.Timezone,
			&e.DeptName, &e.DeptCode, &e.GradeName, &e.GradeCode, &uid, &ancJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if uid.Valid {
		e.UserID = &uid.UUID
	}
	_ = json.Unmarshal(ancJSON, &e.DeptAncestors)
	if _, lerr := time.LoadLocation(e.Timezone); lerr != nil || e.Timezone == "" {
		e.Timezone = "UTC"
	}
	return &e, nil
}

// accountsPack is the access an employee currently holds according to the accounts table.
// Unverified links (a self reported handle nobody has confirmed) are not access we can act on, so they are left out.
func accountsPack(ctx context.Context, db core.DBTX, tenantID, employeeID uuid.UUID) (providers.Pack, error) {
	rows, err := db.QueryContext(ctx, `SELECT provider, items FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND state <> 'deleted' AND verified ORDER BY provider`, tenantID, employeeID)
	if err != nil {
		return providers.Pack{}, err
	}
	defer rows.Close()
	pk := providers.Pack{Name: "current access"}
	for rows.Next() {
		var prov string
		var raw []byte
		if err := rows.Scan(&prov, &raw); err != nil {
			return pk, err
		}
		d, ok := lookupProvider(prov)
		if !ok {
			continue
		}
		var items []providers.AccessItem
		_ = json.Unmarshal(raw, &items)
		pk.Apps = append(pk.Apps, providers.AppAccess{Provider: d.Registry, Items: items})
	}
	return pk, rows.Err()
}

// mergePacks unions two packs (per provider, per item).
func mergePacks(a, b providers.Pack) providers.Pack {
	idx := map[string]map[string]providers.AccessItem{}
	order := []string{}
	for _, pk := range []providers.Pack{a, b} {
		for _, app := range pk.Apps {
			if idx[app.Provider] == nil {
				idx[app.Provider] = map[string]providers.AccessItem{}
				order = append(order, app.Provider)
			}
			for _, it := range app.Items {
				idx[app.Provider][it.Key()] = it
			}
		}
	}
	out := providers.Pack{Name: a.Name}
	for _, prov := range order {
		var items []providers.AccessItem
		for _, it := range idx[prov] {
			items = append(items, it)
		}
		out.Apps = append(out.Apps, providers.AppAccess{Provider: prov, Items: items})
	}
	return out
}

// PlanRequest asks for the provisioning of one lifecycle event.
type PlanRequest struct {
	EmployeeID  uuid.UUID
	Kind        providers.EventKind
	Date        time.Time // start date, effective date or last day (calendar date)
	Immediate   bool      // leaver only: bring the suspend forward to now
	RequestedBy *uuid.UUID
	Now         time.Time
}

// PlanResult summarises what planning did.
type PlanResult struct {
	Planned     int // new actions inserted
	Existing    int // actions that already existed
	Cancelled   int // superseded actions cancelled
	Accelerated int
}

func actionTitle(kind providers.ActionKind, d *providerDef, g *providers.GroupRef) string {
	what := map[providers.ActionKind]string{
		providers.ActionCreate: "Create account", providers.ActionUpdate: "Update account", providers.ActionSuspend: "Suspend account",
		providers.ActionActivate: "Activate account", providers.ActionDelete: "Delete account",
		providers.ActionAddGroup: "Grant access", providers.ActionRemoveGroup: "Revoke access",
	}[kind]
	t := what + " in " + d.Name
	if g != nil {
		n := g.Name
		if n == "" {
			n = g.ID
		}
		if n != "" {
			if kind == providers.ActionAddGroup {
				t = "Add to " + n + " in " + d.Name
			} else {
				t = "Remove from " + n + " in " + d.Name
			}
		}
	}
	return truncate(t, 300)
}

// Plan turns one lifecycle event into scheduled provisioning actions. It performs no network call:
// it only reads people data, resolves access packs, runs the pure planner and inserts rows
// (idempotent by the planner key). Safe to call from event handlers inside the emitter's transaction.
func Plan(ctx context.Context, db core.DBTX, tenantID uuid.UUID, req PlanRequest) (PlanResult, error) {
	var res PlanResult
	if req.Now.IsZero() {
		req.Now = time.Now().UTC()
	}
	emp, err := loadEmployee(ctx, db, tenantID, req.EmployeeID)
	if err != nil {
		return res, err
	}
	if emp == nil {
		return res, nil // unknown or foreign employee: nothing to provision
	}
	kind := string(req.Kind)
	anchor := time.Date(req.Date.Year(), req.Date.Month(), req.Date.Day(), 0, 0, 0, 0, time.UTC)

	// Fast path: the same event was already planned (joiner/leaver are one shot per date).
	if req.Kind != providers.EventMover {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND employee_id=$2 AND event_kind=$3 AND anchor_date=$4 AND status <> 'cancelled'`,
			tenantID, emp.ID, kind, anchor).Scan(&n); err != nil {
			return res, err
		}
		if n > 0 {
			res.Existing = n
			if req.Kind == providers.EventLeaver && req.Immediate {
				res.Accelerated, err = accelerate(ctx, db, tenantID, emp.ID, anchor, req.Now)
			}
			return res, err
		}
	}

	m, err := matchPacks(ctx, db, tenantID, emp.attrs(), true)
	if err != nil {
		return res, err
	}
	ev := providers.Event{
		Kind: req.Kind, EmployeeID: emp.ID.String(), Timezone: emp.Timezone, Date: anchor, Now: req.Now,
		User: providers.UserSpec{Email: emp.Email, FirstName: emp.First, LastName: emp.Last, DisplayName: emp.fullName(),
			Entity: emp.EntityCode, Department: emp.DeptName, Role: emp.Title, Title: emp.Title},
	}
	switch req.Kind {
	case providers.EventJoiner:
		ev.NewPack = m.Pack
	case providers.EventMover:
		ev.NewPack = m.Pack
		if ev.OldPack, err = accountsPack(ctx, db, tenantID, emp.ID); err != nil {
			return res, err
		}
	case providers.EventLeaver:
		cur, err := accountsPack(ctx, db, tenantID, emp.ID)
		if err != nil {
			return res, err
		}
		// what the person holds now, plus anything their packs would have granted
		all, err := matchPacks(ctx, db, tenantID, emp.attrs(), false)
		if err != nil {
			return res, err
		}
		ev.OldPack = mergePacks(cur, all.Pack)
	default:
		return res, fmt.Errorf("integrations: unsupported plan kind %q", req.Kind)
	}
	actions, err := providers.Plan(ev)
	if err != nil {
		return res, err
	}

	// Supersede stale plans before inserting the new one.
	if req.Kind == providers.EventJoiner || req.Kind == providers.EventLeaver {
		r, err := db.ExecContext(ctx, `UPDATE integration_actions SET status='cancelled', last_error='Superseded by a newer plan', updated_at=now()
			WHERE tenant_id=$1 AND employee_id=$2 AND event_kind=$3 AND anchor_date IS DISTINCT FROM $4 AND status IN ('pending','awaiting_approval')`, tenantID, emp.ID, kind, anchor)
		if err != nil {
			return res, err
		}
		n, _ := r.RowsAffected()
		res.Cancelled += int(n)
	}
	if req.Kind == providers.EventLeaver {
		r, err := db.ExecContext(ctx, `UPDATE integration_actions SET status='cancelled', last_error='Employee is leaving', updated_at=now()
			WHERE tenant_id=$1 AND employee_id=$2 AND event_kind IN ('joiner','mover') AND status IN ('pending','awaiting_approval')`, tenantID, emp.ID)
		if err != nil {
			return res, err
		}
		n, _ := r.RowsAffected()
		res.Cancelled += int(n)
	}

	var linked map[string]linkedRef
	if req.Kind == providers.EventLeaver {
		if linked, err = linkedRefs(ctx, db, tenantID, emp.ID); err != nil {
			return res, err
		}
	}
	for _, a := range actions {
		d, ok := catalogueByRegistry[a.Provider]
		if !ok {
			continue
		}
		status := "pending"
		if m.Approval[a.Provider] && req.Kind != providers.EventLeaver &&
			(a.Kind == providers.ActionCreate || a.Kind == providers.ActionAddGroup || a.Kind == providers.ActionActivate) {
			status = "awaiting_approval"
		}
		if lr, ok := linked[a.Provider]; ok {
			a.User = lr.apply(a.User)
		}
		inserted, err := insertAction(ctx, db, tenantID, emp, d, a, kind, &anchor, status, req.RequestedBy)
		if err != nil {
			return res, err
		}
		if inserted {
			res.Planned++
		} else {
			res.Existing++
		}
	}
	if req.Kind == providers.EventLeaver && req.Immediate {
		if res.Accelerated, err = accelerate(ctx, db, tenantID, emp.ID, anchor, req.Now); err != nil {
			return res, err
		}
	}
	if res.Planned > 0 || res.Cancelled > 0 {
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.provisioning.plan", ObjectType: "employee", ObjectID: emp.ID.String(), EntityID: &emp.EntityID,
			After: map[string]any{"kind": kind, "date": anchor.Format("2006-01-02"), "planned": res.Planned, "cancelled": res.Cancelled, "packs": m.Packs}})
	}
	return res, nil
}

// accelerate brings the pending suspend actions of a leaver forward to now (revoke access immediately).
func accelerate(ctx context.Context, db core.DBTX, tenantID, employeeID uuid.UUID, anchor, now time.Time) (int, error) {
	r, err := db.ExecContext(ctx, `UPDATE integration_actions SET run_at=LEAST(run_at,$4), next_attempt_at=LEAST(next_attempt_at,$4), updated_at=now(), reason=left(reason || ' (access revoked early)', 300)
		WHERE tenant_id=$1 AND employee_id=$2 AND event_kind='leaver' AND anchor_date=$3 AND kind='suspend' AND status='pending' AND run_at > $4`, tenantID, employeeID, anchor, now)
	if err != nil {
		return 0, err
	}
	n, _ := r.RowsAffected()
	return int(n), nil
}

// insertAction stores one planned action (idempotent by key). It reports whether a new row was written.
func insertAction(ctx context.Context, db core.DBTX, tenantID uuid.UUID, emp *employeeInfo, d *providerDef, a providers.Action, eventKind string, anchor *time.Time, status string, requestedBy *uuid.UUID) (bool, error) {
	spec, _ := json.Marshal(a.User)
	var gref any
	if a.Group != nil {
		gj, _ := json.Marshal(a.Group)
		gref = gj
	}
	deps := a.DependsOn
	if deps == nil {
		deps = []string{}
	}
	var anc any
	if anchor != nil {
		anc = *anchor
	}
	r, err := db.ExecContext(ctx, `INSERT INTO integration_actions (tenant_id, idempotency_key, employee_id, person_name, person_email, provider, kind, event_kind, anchor_date,
			title, status, manual, user_spec, group_ref, depends_on, run_at, next_attempt_at, reason, requested_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$16,$17,$18)
		ON CONFLICT (tenant_id, idempotency_key) DO NOTHING`,
		tenantID, a.Key, emp.ID, emp.fullName(), emp.Email, d.ID, string(a.Kind), eventKind, anc, actionTitle(a.Kind, d, a.Group), status, a.Manual,
		spec, gref, deps, a.RunAt, truncate(a.Reason, 300), requestedBy)
	if err != nil {
		return false, err
	}
	n, _ := r.RowsAffected()
	return n > 0, nil
}

// linkedRef is what we learned when an existing account was linked: the provider's own id and, for handle
// apps, the handle. Adapters use it instead of guessing the account from the email.
type linkedRef struct {
	ExternalID string
	Handle     string
	ByHandle   bool
}

func (l linkedRef) apply(u providers.UserSpec) providers.UserSpec {
	if l.ByHandle {
		if l.Handle != "" {
			u.Username = l.Handle
		}
		return u
	}
	if l.ExternalID != "" {
		u.ExternalID = l.ExternalID
	}
	return u
}

// linkedRefs returns the verified linked (not provisioned by us) accounts of an employee keyed by registry name.
func linkedRefs(ctx context.Context, db core.DBTX, tenantID, employeeID uuid.UUID) (map[string]linkedRef, error) {
	rows, err := db.QueryContext(ctx, `SELECT provider, external_id, handle, link_source FROM integration_accounts
		WHERE tenant_id=$1 AND employee_id=$2 AND verified AND state <> 'deleted' AND link_source <> 'provisioned'`, tenantID, employeeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]linkedRef{}
	for rows.Next() {
		var prov, ext, handle, src string
		if err := rows.Scan(&prov, &ext, &handle, &src); err != nil {
			return nil, err
		}
		if d, ok := lookupProvider(prov); ok {
			out[d.Registry] = linkedRef{ExternalID: ext, Handle: handle, ByHandle: src == "linked_handle"}
		}
	}
	return out, rows.Err()
}
