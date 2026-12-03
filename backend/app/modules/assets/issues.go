package assets

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/content/sqlb"
)

// listIssues returns issues in scope. status "" means every status; assetID narrows to one device.
func listIssues(ctx context.Context, db core.DBTX, tenant uuid.UUID, sc core.Scope, status string, assetID *uuid.UUID, pq core.PageQuery) ([]issueOut, error) {
	w, a := sc.SQL("", "a.entity_id", 2)
	b := sqlb.New(append([]any{tenant}, a...)...)
	b.Raw(w)
	if status != "" {
		b.And(`i.status = ?`, status)
	}
	if assetID != nil {
		b.And(`i.asset_id = ?`, *assetID)
	}
	rows, err := db.QueryContext(ctx, `SELECT i.id, i.asset_id, a.asset_tag, i.employee_id, e.first_name || ' ' || e.last_name, i.kind, i.description, i.status, i.resolution, i.created_at, i.resolved_at
		FROM asset_issues i
		JOIN assets a ON a.tenant_id=i.tenant_id AND a.id=i.asset_id
		JOIN employees e ON e.tenant_id=i.tenant_id AND e.id=i.employee_id
		WHERE i.tenant_id=$1`+b.Where()+` ORDER BY i.created_at DESC, i.id DESC LIMIT `+b.Ph(pq.Limit), b.Args...)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	out := []issueOut{}
	for rows.Next() {
		var x issueOut
		if err := rows.Scan(&x.ID, &x.AssetID, &x.AssetTag, &x.EmployeeID, &x.EmployeeName, &x.Kind, &x.Description, &x.Status, &x.Resolution, &x.CreatedAt, &x.ResolvedAt); err != nil {
			return nil, core.ErrInternal(err)
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// AdminIssues handles GET /admin/assets/issues?status=open|resolved.
func AdminIssues(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	st := ctx.Request().Query("status")
	if st != "" && st != "open" && st != "resolved" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "must be open or resolved"}))
	}
	out, err := listIssues(ctx, core.DBFor(ctx), p.TenantID, sc, st, nil, pq)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.PageReply(ctx, out, core.PageInfo{Limit: pq.Limit})
}

type resolveReq struct {
	Resolution string `json:"resolution" validate:"max=1000"`
}

// AdminResolveIssue handles POST /admin/assets/issues/{id}/resolve.
func AdminResolveIssue(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := routeID(ctx, "Issue")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req resolveReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	w, a := sc.SQL("", "a.entity_id", 3)
	var assetID, empID uuid.UUID
	var status string
	err = db.QueryRowContext(ctx, `SELECT i.asset_id, i.employee_id, i.status FROM asset_issues i JOIN assets a ON a.tenant_id=i.tenant_id AND a.id=i.asset_id
		WHERE i.tenant_id=$1 AND i.id=$2 AND `+w+` FOR UPDATE OF i`, append([]any{p.TenantID, id}, a...)...).Scan(&assetID, &empID, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return core.Fail(ctx, core.ErrNotFound("Issue"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if status == "resolved" {
		return core.Fail(ctx, core.ErrConflict("This issue is already resolved"))
	}
	if _, err := db.ExecContext(ctx, `UPDATE asset_issues SET status='resolved', resolution=$3, resolved_by=$4, resolved_at=now() WHERE tenant_id=$1 AND id=$2`,
		p.TenantID, id, strings.TrimSpace(req.Resolution), p.UserID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := recordEvent(ctx, db, p.TenantID, assetID, "issue_resolved", &empID, p.UserID, map[string]any{"issue_id": id.String()}); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	audit(ctx, "assets.issue.resolve", assetID, nil, map[string]any{"status": "open"}, map[string]any{"status": "resolved", "issue_id": id.String()})
	out, err := listIssues(ctx, db, p.TenantID, sc, "", nil, core.PageQuery{Limit: 100})
	if err != nil {
		return core.Fail(ctx, err)
	}
	for _, x := range out {
		if x.ID == id {
			return core.OK(ctx, x)
		}
	}
	return core.NoContent(ctx)
}

// ReportIssue records an employee-reported issue and returns it.
func ReportIssue(ctx context.Context, db core.DBTX, tenant, userID, employeeID, assetID uuid.UUID, kind, description string) (issueOut, error) {
	var x issueOut
	var tag string
	var entity uuid.UUID
	err := db.QueryRowContext(ctx, `SELECT asset_tag, entity_id FROM assets WHERE tenant_id=$1 AND id=$2 AND assigned_employee_id=$3 FOR SHARE`, tenant, assetID, employeeID).Scan(&tag, &entity)
	if errors.Is(err, sql.ErrNoRows) {
		return x, core.ErrNotFound("Device")
	}
	if err != nil {
		return x, core.ErrInternal(err)
	}
	// at most 10 open issues per device: a flood of reports is not a real workflow
	var open int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM asset_issues WHERE tenant_id=$1 AND asset_id=$2 AND status='open'`, tenant, assetID).Scan(&open); err != nil {
		return x, core.ErrInternal(err)
	}
	if open >= 10 {
		return x, core.ErrConflict("This device already has open issues; IT will be in touch")
	}
	var created time.Time
	err = db.QueryRowContext(ctx, `INSERT INTO asset_issues (tenant_id, asset_id, employee_id, reporter_user_id, kind, description) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id, created_at`,
		tenant, assetID, employeeID, userID, kind, description).Scan(&x.ID, &created)
	if err != nil {
		return x, core.ErrInternal(err)
	}
	x.AssetID, x.AssetTag, x.EmployeeID, x.Kind, x.Description, x.Status, x.CreatedAt = assetID, tag, employeeID, kind, description, "open", created
	if err := recordEvent(ctx, db, tenant, assetID, "issue_reported", &employeeID, userID, map[string]any{"kind": kind, "issue_id": x.ID.String()}); err != nil {
		return x, core.ErrInternal(err)
	}
	ent := entity
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "assets.issue.report", ObjectType: "asset", ObjectID: assetID.String(), EntityID: &ent, After: map[string]any{"kind": kind, "issue_id": x.ID.String()}})
	return x, nil
}
