package integrations

import (
	"context"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// ProviderLabel returns the display name for a contract provider id (or the id when unknown).
func ProviderLabel(provider string) string {
	if d, ok := catalogueByID[provider]; ok {
		return d.Name
	}
	return provider
}

// ActionSummary is the cross-module, read-only view of one provisioning action.
type ActionSummary struct {
	ID         uuid.UUID  `json:"id"`
	Provider   string     `json:"provider"`
	App        string     `json:"app"`
	Kind       string     `json:"kind"`
	EventKind  string     `json:"event_kind"`
	Status     string     `json:"status"`  // raw status: awaiting_approval, pending, running, done, failed, manual
	Retries    int        `json:"retries"` // successful retries so far
	Title      string     `json:"title"`   //
	RunAt      time.Time  `json:"run_at"`  // when the worker will (or did) run it
	FinishedAt *time.Time `json:"finished_at"`
	LastError  string     `json:"last_error"`
}

// ActionsForEmployee lists the non-cancelled provisioning actions of one employee for an event kind
// (joiner, mover, leaver; empty for all), oldest run time first. Read-only; safe from any module's tenant tx.
func ActionsForEmployee(ctx context.Context, db core.DBTX, tenantID, employeeID uuid.UUID, eventKind string) ([]ActionSummary, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, provider, kind, event_kind, status, retries, title, run_at, finished_at, last_error FROM integration_actions
		WHERE tenant_id=$1 AND employee_id=$2 AND status <> 'cancelled' AND ($3 = '' OR event_kind=$3)
		ORDER BY run_at, created_at, id LIMIT 200`, tenantID, employeeID, eventKind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ActionSummary{}
	for rows.Next() {
		var a ActionSummary
		var fin *time.Time
		if err := rows.Scan(&a.ID, &a.Provider, &a.Kind, &a.EventKind, &a.Status, &a.Retries, &a.Title, &a.RunAt, &fin, &a.LastError); err != nil {
			return nil, err
		}
		a.FinishedAt = fin
		a.App = ProviderLabel(a.Provider)
		out = append(out, a)
	}
	return out, rows.Err()
}

// PackNamesForEmployee returns the names of the access packs that apply to an employee (baseline first).
func PackNamesForEmployee(ctx context.Context, db core.DBTX, tenantID, employeeID uuid.UUID) ([]string, error) {
	e, err := loadEmployee(ctx, db, tenantID, employeeID)
	if err != nil || e == nil {
		return nil, err
	}
	m, err := matchPacks(ctx, db, tenantID, e.attrs(), true)
	if err != nil {
		return nil, err
	}
	return m.Packs, nil
}

// Health is a dashboard roll-up of provisioning state for a tenant.
type Health struct {
	Done, Queued, Failed, Manual, AwaitingApproval int
	OpenManualTasks                                int
}

// ProvisioningHealth counts actions by state over the last 30 days plus open manual tasks.
func ProvisioningHealth(ctx context.Context, db core.DBTX, tenantID uuid.UUID) (Health, error) {
	var h Health
	err := db.QueryRowContext(ctx, `SELECT
		count(*) FILTER (WHERE status='done'),
		count(*) FILTER (WHERE status IN ('pending','running')),
		count(*) FILTER (WHERE status='failed'),
		count(*) FILTER (WHERE status='manual'),
		count(*) FILTER (WHERE status='awaiting_approval')
		FROM integration_actions WHERE tenant_id=$1 AND created_at > now() - interval '30 days'`, tenantID).
		Scan(&h.Done, &h.Queued, &h.Failed, &h.Manual, &h.AwaitingApproval)
	if err != nil {
		return h, err
	}
	err = db.QueryRowContext(ctx, `SELECT count(*) FROM integration_manual_tasks WHERE tenant_id=$1 AND status='open'`, tenantID).Scan(&h.OpenManualTasks)
	return h, err
}

// ActionCounts is the per-employee tally of provisioning actions by raw status.
type ActionCounts map[string]int

// ActionCountsFor tallies non-cancelled actions per employee for an event kind in one query.
func ActionCountsFor(ctx context.Context, db core.DBTX, tenantID uuid.UUID, employeeIDs []uuid.UUID, eventKind string) (map[uuid.UUID]ActionCounts, error) {
	out := map[uuid.UUID]ActionCounts{}
	if len(employeeIDs) == 0 {
		return out, nil
	}
	ids := make([]string, len(employeeIDs))
	for i, id := range employeeIDs {
		ids[i] = id.String()
	}
	rows, err := db.QueryContext(ctx, `SELECT employee_id, status, count(*) FROM integration_actions
		WHERE tenant_id=$1 AND employee_id = ANY($2::uuid[]) AND status <> 'cancelled' AND ($3 = '' OR event_kind=$3)
		GROUP BY employee_id, status`, tenantID, "{"+joinCSV(ids)+"}", eventKind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var st string
		var n int
		if err := rows.Scan(&id, &st, &n); err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = ActionCounts{}
		}
		out[id][st] = n
	}
	return out, rows.Err()
}

func joinCSV(s []string) string {
	b := make([]byte, 0, len(s)*37)
	for i, v := range s {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, v...)
	}
	return string(b)
}
