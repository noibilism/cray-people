package integrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/providers"
)

const (
	claimBatch  = 25
	leaseTime   = 5 * time.Minute
	runLimit    = 200 // actions per tenant per tick
	maxBackoff  = 30 * time.Minute
	baseBackoff = 30 * time.Second
)

// jitter adds up to 20% so retries of many actions do not synchronise. Replaced in tests.
var jitter = func(d time.Duration) time.Duration {
	return d + time.Duration(rand.Int64N(int64(d)/5+1)) // #nosec G404 -- retry jitter only, no security value
}

// backoff is the delay before retry number n (n counts attempts already made).
func backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	d := baseBackoff << min(attempts-1, 10)
	if d > maxBackoff || d <= 0 {
		d = maxBackoff
	}
	return jitter(d)
}

type actionRow struct {
	ID          uuid.UUID
	Key         string
	EmployeeID  *uuid.UUID
	PersonName  string
	PersonEmail string
	Provider    string
	Kind        string
	EventKind   string
	Title       string
	Manual      bool
	Spec        providers.UserSpec
	Group       *providers.GroupRef
	RunAt       time.Time
	Attempts    int
	MaxAttempts int
}

const claimSQL = `UPDATE integration_actions a SET status='running', attempts=a.attempts+1, started_at=$2, lease_until=$3, updated_at=$2
WHERE a.tenant_id=$1 AND a.id IN (
  SELECT c.id FROM integration_actions c
  WHERE c.tenant_id=$1 AND c.next_attempt_at <= $2 AND (c.status='pending' OR (c.status='running' AND c.lease_until < $2))
    AND NOT EXISTS (SELECT 1 FROM unnest(c.depends_on) k JOIN integration_actions d ON d.tenant_id=c.tenant_id AND d.idempotency_key=k WHERE d.status NOT IN ('done','manual'))
  ORDER BY c.next_attempt_at, c.id LIMIT $4 FOR UPDATE OF c SKIP LOCKED)
RETURNING a.id, a.idempotency_key, a.employee_id, a.person_name, a.person_email, a.provider, a.kind, a.event_kind, a.title, a.manual, a.user_spec, a.group_ref, a.run_at, a.attempts, a.max_attempts`

func claim(ctx context.Context, tenantID uuid.UUID, now time.Time, limit int) ([]actionRow, map[string]*connector, error) {
	var out []actionRow
	conns := map[string]*connector{}
	err := core.WithTenantTx(ctx, tenantID, func(c context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(c, claimSQL, tenantID, now, now.Add(leaseTime), limit)
		if err != nil {
			return err
		}
		for rows.Next() {
			var a actionRow
			var eid uuid.NullUUID
			var spec, grp []byte
			if err := rows.Scan(&a.ID, &a.Key, &eid, &a.PersonName, &a.PersonEmail, &a.Provider, &a.Kind, &a.EventKind, &a.Title, &a.Manual, &spec, &grp, &a.RunAt, &a.Attempts, &a.MaxAttempts); err != nil {
				rows.Close()
				return err
			}
			if eid.Valid {
				id := eid.UUID
				a.EmployeeID = &id
			}
			_ = json.Unmarshal(spec, &a.Spec)
			if len(grp) > 0 {
				var g providers.GroupRef
				if json.Unmarshal(grp, &g) == nil {
					a.Group = &g
				}
			}
			out = append(out, a)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(out) == 0 {
			return nil
		}
		crow, err := db.QueryContext(c, `SELECT `+connectorCols+` FROM integration_connectors WHERE tenant_id=$1`, tenantID)
		if err != nil {
			return err
		}
		defer crow.Close()
		for crow.Next() {
			cn, err := scanConnector(crow)
			if err != nil {
				return err
			}
			conns[cn.Def.ID] = cn
		}
		return crow.Err()
	})
	return out, conns, err
}

type outcome struct {
	res       providers.Result
	err       error
	simulated bool
	connError string // new connector status when the failure says the connector itself is broken
}

func executeAction(ctx context.Context, tenantID uuid.UUID, a actionRow, conns map[string]*connector, pc platformConfig) outcome {
	d, ok := lookupProvider(a.Provider)
	if !ok {
		return outcome{err: errors.New("unknown provider")}
	}
	var p providers.Provider
	sim := false
	c := conns[d.ID]
	if c == nil || c.Status == "disconnected" {
		p = manualProviderFor(d)
	} else {
		var err error
		if p, err = providerFor(tenantID, c, pc); err != nil {
			return outcome{err: err}
		}
		sim = c.Mode == "simulated" && !d.Manual
	}
	cctx, cancel := context.WithTimeout(ctx, providerCallTimeout)
	defer cancel()
	kind := providers.ActionKind(a.Kind)
	if sim && kind != providers.ActionCreate && kind != providers.ActionDelete && !a.Manual {
		// The simulated directory is in memory: make sure the account exists so every action converges.
		if _, err := p.CreateUser(cctx, a.Spec); err != nil {
			return outcome{err: err, simulated: sim}
		}
	}
	act := providers.Action{Key: a.Key, Provider: d.Registry, Kind: kind, User: a.Spec, Group: a.Group, Manual: a.Manual}
	res, err := providers.Execute(cctx, p, act)
	o := outcome{res: res, err: err, simulated: sim}
	if err != nil && errors.Is(err, providers.ErrAuth) {
		o.connError = "expired"
	}
	return o
}

func errText(err error) string { return truncate(err.Error(), 590) }

// finalize records the result of one action, its side effects and the audit trail.
func finalize(ctx context.Context, tenantID uuid.UUID, a actionRow, o outcome, now time.Time) error {
	return core.WithTenantTx(ctx, tenantID, func(c context.Context, db core.DBTX) error {
		switch {
		case o.err == nil && o.res.Status == providers.StatusManual && o.res.ManualTask != nil:
			r, err := db.ExecContext(c, `UPDATE integration_actions SET status='manual', finished_at=$3, last_error='', lease_until=NULL, updated_at=$3, simulated=false
				WHERE tenant_id=$1 AND id=$2 AND status='running'`, tenantID, a.ID, now)
			if err != nil {
				return err
			}
			if n, _ := r.RowsAffected(); n == 0 {
				return nil
			}
			mt := o.res.ManualTask
			due := a.RunAt
			if due.Before(now) {
				due = now
			}
			if _, err := db.ExecContext(c, `INSERT INTO integration_manual_tasks (tenant_id, provider, title, instructions, employee_id, person_name, person_email, action_id, due_date)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (tenant_id, action_id) WHERE action_id IS NOT NULL DO NOTHING`,
				tenantID, a.Provider, truncate(mt.Title, 300), truncate(mt.Instructions, 3000), a.EmployeeID, a.PersonName, a.PersonEmail, a.ID, due.UTC().Format("2006-01-02")); err != nil {
				return err
			}
			return core.Audit.Record(c, core.AuditEvent{TenantID: tenantID, Action: "integrations.action.manual", ObjectType: "integration_action", ObjectID: a.ID.String(),
				After: map[string]any{"provider": a.Provider, "kind": a.Kind, "title": a.Title}})
		case o.err == nil:
			r, err := db.ExecContext(c, `UPDATE integration_actions SET status='done', finished_at=$3, external_id=$4, simulated=$5, last_error='', lease_until=NULL, updated_at=$3
				WHERE tenant_id=$1 AND id=$2 AND status='running'`, tenantID, a.ID, now, truncate(o.res.ExternalID, 200), o.simulated)
			if err != nil {
				return err
			}
			if n, _ := r.RowsAffected(); n == 0 {
				return nil
			}
			if a.EmployeeID != nil {
				if err := applyAccount(c, db, tenantID, a, o.res, now); err != nil {
					return err
				}
			}
			if _, err := db.ExecContext(c, `UPDATE integration_connectors SET last_sync_at=$3, updated_at=now() WHERE tenant_id=$1 AND provider=$2`, tenantID, a.Provider, now); err != nil {
				return err
			}
			if err := core.Audit.Record(c, core.AuditEvent{TenantID: tenantID, Action: "integrations.action.done", ObjectType: "integration_action", ObjectID: a.ID.String(),
				After: map[string]any{"provider": a.Provider, "kind": a.Kind, "title": a.Title, "simulated": o.simulated}}); err != nil {
				return err
			}
			return emitDone(c, db, tenantID, a)
		default:
			retryable := providers.IsRetryable(o.err)
			msg := errText(o.err)
			if retryable && a.Attempts < a.MaxAttempts {
				delay := backoff(a.Attempts)
				if ra, ok := providers.RetryAfter(o.err); ok && ra > delay {
					delay = ra
				}
				_, err := db.ExecContext(c, `UPDATE integration_actions SET status='pending', next_attempt_at=$3, last_error=$4, lease_until=NULL, updated_at=$5
					WHERE tenant_id=$1 AND id=$2 AND status='running'`, tenantID, a.ID, now.Add(delay), msg, now)
				return err
			}
			r, err := db.ExecContext(c, `UPDATE integration_actions SET status='failed', finished_at=$3, last_error=$4, lease_until=NULL, updated_at=$3
				WHERE tenant_id=$1 AND id=$2 AND status='running'`, tenantID, a.ID, now, msg)
			if err != nil {
				return err
			}
			if n, _ := r.RowsAffected(); n == 0 {
				return nil
			}
			if o.connError != "" {
				if _, err := db.ExecContext(c, `UPDATE integration_connectors SET status=$3, last_test_ok=false, last_test_message=$4, updated_at=now()
					WHERE tenant_id=$1 AND provider=$2 AND status='connected'`, tenantID, a.Provider, o.connError, "The credentials were rejected. Re-authorise the app."); err != nil {
					return err
				}
			}
			return core.Audit.Record(c, core.AuditEvent{TenantID: tenantID, Action: "integrations.action.failed", ObjectType: "integration_action", ObjectID: a.ID.String(), Result: core.ResultSuccess,
				After: map[string]any{"provider": a.Provider, "kind": a.Kind, "title": a.Title, "error": msg, "attempts": a.Attempts}})
		}
	})
}

func emitDone(ctx context.Context, db core.DBTX, tenantID uuid.UUID, a actionRow) error {
	if a.EmployeeID == nil {
		return nil
	}
	return core.Emit(ctx, db, tenantID, core.DomainEvent{
		Name: "provisioning.action.done", ObjectType: "integration_action", ObjectID: a.ID,
		Payload:        map[string]any{"employee_id": a.EmployeeID.String(), "provider": a.Provider, "kind": a.Kind, "event_kind": a.EventKind, "action_id": a.ID.String()},
		IdempotencyKey: "action-done:" + a.ID.String(),
	})
}

// applyAccount keeps integration_accounts (the access a person currently holds) in step with a successful action.
func applyAccount(ctx context.Context, db core.DBTX, tenantID uuid.UUID, a actionRow, res providers.Result, now time.Time) error {
	var raw []byte
	var state, ext, source, handle string
	var verified bool
	err := db.QueryRowContext(ctx, `SELECT items, state, external_id, link_source, handle, verified FROM integration_accounts WHERE tenant_id=$1 AND employee_id=$2 AND provider=$3 FOR UPDATE`, tenantID, *a.EmployeeID, a.Provider).
		Scan(&raw, &state, &ext, &source, &handle, &verified)
	exists := true
	if errors.Is(err, sql.ErrNoRows) {
		exists, state, ext, source, handle, verified = false, "pending", "", "provisioned", "", true
	} else if err != nil {
		return err
	}
	var items []providers.AccessItem
	_ = json.Unmarshal(raw, &items)
	wasDeleted := exists && state == "deleted"
	if res.ExternalID != "" && a.Kind != string(providers.ActionAddGroup) && a.Kind != string(providers.ActionRemoveGroup) {
		ext = res.ExternalID
	}
	switch providers.ActionKind(a.Kind) {
	case providers.ActionCreate:
		if state == "deleted" || !exists {
			state = "pending"
		}
		source, handle, verified = ownedBySystem(source, handle, verified, wasDeleted)
	case providers.ActionActivate:
		state = "active"
		source, handle, verified = ownedBySystem(source, handle, verified, false)
	case providers.ActionSuspend:
		state = "suspended"
	case providers.ActionDelete:
		state, items = "deleted", nil
	case providers.ActionAddGroup:
		if a.Group != nil {
			it := providers.AccessItem{Kind: a.Group.Kind, Ref: a.Group.ID, Name: a.Group.Name}
			dup := false
			for _, x := range items {
				if x.Key() == it.Key() {
					dup = true
				}
			}
			if !dup {
				items = append(items, it)
			}
		}
	case providers.ActionRemoveGroup:
		if a.Group != nil {
			k := providers.AccessItem{Kind: a.Group.Kind, Ref: a.Group.ID}.Key()
			kept := items[:0]
			for _, x := range items {
				if x.Key() != k {
					kept = append(kept, x)
				}
			}
			items = kept
		}
	}
	if items == nil {
		items = []providers.AccessItem{}
	}
	ij, _ := json.Marshal(items)
	_, err = db.ExecContext(ctx, `INSERT INTO integration_accounts (tenant_id, employee_id, provider, external_id, state, items, last_action_at, updated_at, link_source, handle, verified)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$7,$8,$9,$10)
		ON CONFLICT (tenant_id, employee_id, provider) DO UPDATE SET external_id=EXCLUDED.external_id, state=EXCLUDED.state, items=EXCLUDED.items, last_action_at=EXCLUDED.last_action_at, updated_at=EXCLUDED.updated_at,
			link_source=EXCLUDED.link_source, handle=EXCLUDED.handle, verified=EXCLUDED.verified`,
		tenantID, *a.EmployeeID, a.Provider, ext, state, ij, now, source, handle, verified)
	return err
}

// ownedBySystem decides the link metadata when the provisioner itself creates or activates access. A row that was only a
// self reported, unconfirmed handle (or a deleted account that is created anew) now stands for access the platform
// provisioned: it becomes verified and 'provisioned' so the leaver plan covers it, and the stale handle is dropped. A
// confirmed link (linked_email or linked_handle) keeps its source: it is the same account the people already had.
func ownedBySystem(source, handle string, verified, fresh bool) (string, string, bool) {
	if fresh || !verified {
		return "provisioned", "", true
	}
	return source, handle, verified
}

// RunDue executes the due actions of one tenant (claim, call the adapter outside any transaction,
// record the result). It is safe to run concurrently on several instances. Returns the number processed.
func RunDue(ctx context.Context, tenantID uuid.UUID, now time.Time, limit int) (int, error) {
	if limit <= 0 {
		limit = runLimit
	}
	pc := loadPlatformConfig()
	total := 0
	for total < limit {
		batch := min(claimBatch, limit-total)
		acts, conns, err := claim(ctx, tenantID, now, batch)
		if err != nil {
			return total, err
		}
		if len(acts) == 0 {
			return total, nil
		}
		for _, a := range acts {
			o := executeAction(ctx, tenantID, a, conns, pc)
			if err := finalize(ctx, tenantID, a, o, now); err != nil {
				core.Log().Error("provisioning finalize failed", "action", a.ID.String(), "err", err.Error())
			}
			total++
		}
	}
	return total, nil
}

// RunAllTenants runs RunDue for every active tenant.
func RunAllTenants(ctx context.Context, now time.Time) (int, error) {
	var ids []uuid.UUID
	if err := core.WithSystemTx(ctx, func(c context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(c, `SELECT id FROM tenants WHERE status='active' ORDER BY id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	}); err != nil {
		return 0, err
	}
	total := 0
	for _, id := range ids {
		n, err := RunDue(ctx, id, now, 0)
		total += n
		if err != nil {
			core.Log().Error("provisioning run failed", "tenant", id.String(), "err", err.Error())
		}
	}
	return total, nil
}

// PruneWebhookEvents removes delivery records older than the replay window needs (30 days).
func PruneWebhookEvents(ctx context.Context) error {
	var ids []uuid.UUID
	if err := core.WithSystemTx(ctx, func(c context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(c, `SELECT id FROM tenants WHERE status='active'`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	}); err != nil {
		return err
	}
	for _, id := range ids {
		if err := core.WithTenantTx(ctx, id, func(c context.Context, db core.DBTX) error {
			_, e := db.ExecContext(c, `DELETE FROM integration_webhook_events WHERE tenant_id=$1 AND received_at < now() - interval '30 days'`, id)
			return e
		}); err != nil {
			return err
		}
	}
	return nil
}

var jobsOnce sync.Once

// StartJobs runs the provisioning worker until ctx ends. It is started once per process: Register
// starts it automatically (disabled in tests and by INTEGRATIONS_WORKER=false); calling it again is a no-op.
func StartJobs(ctx context.Context) {
	jobsOnce.Do(func() {
		interval := 15 * time.Second
		if s := os.Getenv("INTEGRATIONS_WORKER_INTERVAL_SECONDS"); s != "" {
			if n, err := strconv.Atoi(s); err == nil && n >= 1 && n <= 3600 {
				interval = time.Duration(n) * time.Second
			}
		}
		go func() {
			t := time.NewTicker(interval)
			defer t.Stop()
			lastPrune := time.Time{}
			for {
				if n, err := RunAllTenants(ctx, time.Now().UTC()); err != nil {
					core.Log().Error("provisioning worker tick failed", "err", err.Error())
				} else if n > 0 {
					core.Log().Info("provisioning actions processed", "count", n)
				}
				if time.Since(lastPrune) > 24*time.Hour {
					if err := PruneWebhookEvents(ctx); err == nil {
						lastPrune = time.Now()
					}
				}
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	})
}
