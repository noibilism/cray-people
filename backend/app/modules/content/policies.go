package content

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/content/clean"
	"crayhr/app/lib/content/notify"
	"crayhr/app/lib/content/sqlb"
)

// polRow is the locked state of a policy that every mutation works from.
type polRow struct {
	ID       uuid.UUID
	Kind     string
	Title    string
	Status   string
	Requires bool
	Current  int
}

// PolicyTransition enforces the policy lifecycle: draft -> published -> archived -> published (restore).
func PolicyTransition(from, to string) bool {
	switch from {
	case "draft":
		return to == "published" || to == "archived"
	case "published":
		return to == "archived" || to == "published"
	case "archived":
		return to == "published"
	}
	return false
}

func lockPolicy(ctx context.Context, db core.DBTX, tenant, id uuid.UUID) (polRow, error) {
	r := polRow{ID: id}
	err := db.QueryRowContext(ctx, `SELECT kind, title, status, requires_acknowledgement, current_version FROM policies WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id).
		Scan(&r.Kind, &r.Title, &r.Status, &r.Requires, &r.Current)
	if errors.Is(err, sql.ErrNoRows) {
		return r, core.ErrNotFound("Policy")
	}
	if err != nil {
		return r, core.ErrInternal(err)
	}
	return r, nil
}

// ensureDraft makes sure the policy has exactly one draft version, cloned from the published text.
func ensureDraft(ctx context.Context, db core.DBTX, p *core.Principal, pol polRow) error {
	_, err := db.ExecContext(ctx, `INSERT INTO policy_versions (tenant_id, policy_id, version, status, body, file_id, created_by)
		SELECT $1::uuid, $2::uuid, (SELECT coalesce(max(version),0)+1 FROM policy_versions WHERE tenant_id=$1 AND policy_id=$2), 'draft', coalesce(pv.body,''), pv.file_id, $3::uuid
		FROM (SELECT 1) x LEFT JOIN policy_versions pv ON pv.tenant_id=$1 AND pv.policy_id=$2 AND pv.status='published'
		WHERE NOT EXISTS (SELECT 1 FROM policy_versions WHERE tenant_id=$1 AND policy_id=$2 AND status='draft')`, p.TenantID, pol.ID, p.UserID)
	if err != nil {
		return core.ErrInternal(err)
	}
	return nil
}

// publishDraft promotes the draft version, supersedes the previous one and returns the new version number.
func publishDraft(ctx context.Context, db core.DBTX, p *core.Principal, pol polRow) (int, error) {
	if pol.Status == "archived" {
		return 0, core.ErrConflict("Restore the policy before publishing a new version")
	}
	var has bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM policy_versions WHERE tenant_id=$1 AND policy_id=$2 AND status='draft')`, p.TenantID, pol.ID).Scan(&has); err != nil {
		return 0, core.ErrInternal(err)
	}
	if !has {
		return 0, core.ErrConflict("There is no draft to publish")
	}
	if _, err := db.ExecContext(ctx, `UPDATE policy_versions SET status='superseded' WHERE tenant_id=$1 AND policy_id=$2 AND status='published'`, p.TenantID, pol.ID); err != nil {
		return 0, core.ErrInternal(err)
	}
	var ver int
	if err := db.QueryRowContext(ctx, `UPDATE policy_versions SET status='published', published_at=now(), published_by=$3 WHERE tenant_id=$1 AND policy_id=$2 AND status='draft' RETURNING version`,
		p.TenantID, pol.ID, p.UserID).Scan(&ver); err != nil {
		return 0, core.ErrInternal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE policies SET status='published', current_version=$3, published_at=now(), updated_at=now(), last_reminded_at=NULL WHERE tenant_id=$1 AND id=$2`, p.TenantID, pol.ID, ver); err != nil {
		return 0, core.ErrInternal(err)
	}
	return ver, nil
}

// notifyPublished tells the audience a policy needs reading (best effort, same transaction).
func notifyPublished(ctx context.Context, db core.DBTX, tenant uuid.UUID, pol polRow, ver int) {
	users, err := audienceUsers(ctx, db, tenant, pol.ID, "policy_audience", "policy_id")
	if err != nil {
		return
	}
	title := "New policy: " + pol.Title
	if ver > 1 {
		title = "Policy updated: " + pol.Title
	}
	_, _ = notify.ToUsers(ctx, users, notify.Message{Kind: "policy.published", Title: title, Body: "Please read and acknowledge it.", Link: "/policies?doc=" + pol.ID.String()})
}

// ---------- employee side ----------

type policyOut struct {
	ID                      uuid.UUID  `json:"id"`
	Kind                    string     `json:"kind"`
	Title                   string     `json:"title"`
	Category                string     `json:"category"`
	Owner                   string     `json:"owner"`
	Version                 int        `json:"version"`
	UpdatedAt               time.Time  `json:"updated_at"`
	RequiresAcknowledgement bool       `json:"requires_acknowledgement"`
	AcknowledgedAt          *time.Time `json:"acknowledged_at"`
	DueDate                 *string    `json:"due_date"`
}

const policyCols = `p.id, p.kind, p.title, p.category, p.owner, p.current_version, p.updated_at, p.requires_acknowledgement, k.acknowledged_at,
	CASE WHEN p.requires_acknowledgement AND p.published_at IS NOT NULL THEN to_char(p.published_at + p.ack_due_days * interval '1 day', 'YYYY-MM-DD') END`

func scanPolicy(r scanner) (policyOut, error) {
	var o policyOut
	err := r.Scan(&o.ID, &o.Kind, &o.Title, &o.Category, &o.Owner, &o.Version, &o.UpdatedAt, &o.RequiresAcknowledgement, &o.AcknowledgedAt, &o.DueDate)
	return o, err
}

// Policies handles GET /policies?kind=&category=&q=&pending=true.
func Policies(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	v, err := loadViewer(ctx, db, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	b := sqlb.New(p.TenantID, v.EmployeeID, v.EntityID, v.DepartmentID)
	req := ctx.Request()
	if k := req.Query("kind"); k != "" {
		if k != "policy" && k != "document" {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"kind": "must be policy or document"}))
		}
		b.And(`p.kind = ?`, k)
	}
	if c, err := clean.Query("category", req.Query("category"), 80); err != nil {
		return core.Fail(ctx, err)
	} else if c != "" {
		b.And(`p.category = ?`, c)
	}
	if q, err := clean.Query("q", req.Query("q"), 100); err != nil {
		return core.Fail(ctx, err)
	} else if q != "" {
		b.And(`p.title ILIKE ? ESCAPE '\'`, sqlb.Like(q))
	}
	if req.Query("pending") == "true" {
		b.Raw(`p.requires_acknowledgement AND k.acknowledged_at IS NULL`)
	}
	q := `SELECT ` + policyCols + ` FROM policies p
		LEFT JOIN policy_acknowledgements k ON k.tenant_id=p.tenant_id AND k.policy_id=p.id AND k.version=p.current_version AND k.employee_id=$2::uuid
		WHERE p.tenant_id=$1 AND p.status='published' AND ` + audienceSQL("policy_audience", "policy_id", "p", "$3", "$4") + b.Where()
	if len(pq.Cursor) == 2 {
		id, e := uuid.Parse(pq.Cursor[1])
		if e != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		q += ` AND (lower(p.title), p.id) > (` + b.Ph(strings.ToLower(pq.Cursor[0])) + `,` + b.Ph(id) + `)`
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	q += ` ORDER BY lower(p.title), p.id LIMIT ` + b.Ph(pq.Limit+1)
	rows, err := db.QueryContext(ctx, q, b.Args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []policyOut{}
	for rows.Next() {
		o, err := scanPolicy(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(strings.ToLower(last.Title), last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

type versionOut struct {
	Version     int        `json:"version"`
	Status      string     `json:"status"`
	ChangeNote  string     `json:"change_note"`
	PublishedAt *time.Time `json:"published_at"`
}

type policyDetail struct {
	policyOut
	Body     string       `json:"body"`
	Versions []versionOut `json:"versions"`
	FileURL  *string      `json:"file_url"`
	FileName *string      `json:"file_name"`
}

// GetPolicy handles GET /policies/{id}: the published text of a policy the viewer may see.
func GetPolicy(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Policy")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	v, err := loadViewer(ctx, db, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	row := db.QueryRowContext(ctx, `SELECT `+policyCols+`, pv.body, f.id, f.original_name FROM policies p
		JOIN policy_versions pv ON pv.tenant_id=p.tenant_id AND pv.policy_id=p.id AND pv.version=p.current_version
		LEFT JOIN policy_files f ON f.tenant_id=pv.tenant_id AND f.id=pv.file_id
		LEFT JOIN policy_acknowledgements k ON k.tenant_id=p.tenant_id AND k.policy_id=p.id AND k.version=p.current_version AND k.employee_id=$5::uuid
		WHERE p.tenant_id=$1 AND p.id=$2 AND p.status='published' AND `+audienceSQL("policy_audience", "policy_id", "p", "$3", "$4"),
		p.TenantID, id, v.EntityID, v.DepartmentID, v.EmployeeID)
	var d policyDetail
	var fid *uuid.UUID
	if err := row.Scan(&d.ID, &d.Kind, &d.Title, &d.Category, &d.Owner, &d.Version, &d.UpdatedAt, &d.RequiresAcknowledgement, &d.AcknowledgedAt, &d.DueDate, &d.Body, &fid, &d.FileName); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return core.Fail(ctx, core.ErrNotFound("Policy"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if fid != nil {
		u := signedFileURL(p.TenantID, p.UserID, *fid, time.Now())
		d.FileURL = &u
	}
	vs, err := versionsOf(ctx, db, p.TenantID, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	d.Versions = vs
	return core.OK(ctx, d)
}

func versionsOf(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, withDraft bool) ([]versionOut, error) {
	q := `SELECT version, status, change_note, published_at FROM policy_versions WHERE tenant_id=$1 AND policy_id=$2`
	if !withDraft {
		q += ` AND status <> 'draft'`
	}
	rows, err := db.QueryContext(ctx, q+` ORDER BY version DESC LIMIT 100`, tenant, id)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	out := []versionOut{}
	for rows.Next() {
		var x versionOut
		if err := rows.Scan(&x.Version, &x.Status, &x.ChangeNote, &x.PublishedAt); err != nil {
			return nil, core.ErrInternal(err)
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// pendingPolicies returns published, audience-visible policies the employee still has to acknowledge.
func pendingPolicies(ctx context.Context, db core.DBTX, v viewer, limit int) ([]policyOut, error) {
	if v.EmployeeID == nil {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT `+policyCols+` FROM policies p
		LEFT JOIN policy_acknowledgements k ON k.tenant_id=p.tenant_id AND k.policy_id=p.id AND k.version=p.current_version AND k.employee_id=$2::uuid
		WHERE p.tenant_id=$1 AND p.status='published' AND p.requires_acknowledgement AND k.id IS NULL AND `+audienceSQL("policy_audience", "policy_id", "p", "$3", "$4")+`
		ORDER BY p.published_at, p.id LIMIT $5`, v.TenantID, v.EmployeeID, v.EntityID, v.DepartmentID, limit)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	out := []policyOut{}
	for rows.Next() {
		o, err := scanPolicy(rows)
		if err != nil {
			return nil, core.ErrInternal(err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// Acknowledge handles POST /policies/{id}/acknowledge. It records the acknowledgement of the CURRENT version
// once; repeating the call is a no-op that returns the original timestamp.
func Acknowledge(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Policy")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	v, err := loadViewer(ctx, db, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	emp, err := v.needEmployee()
	if err != nil {
		return core.Fail(ctx, err)
	}
	var ver int
	err = db.QueryRowContext(ctx, `SELECT p.current_version FROM policies p WHERE p.tenant_id=$1 AND p.id=$2 AND p.status='published' AND `+audienceSQL("policy_audience", "policy_id", "p", "$3", "$4"),
		p.TenantID, id, v.EntityID, v.DepartmentID).Scan(&ver)
	if errors.Is(err, sql.ErrNoRows) {
		return core.Fail(ctx, core.ErrNotFound("Policy"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	res, err := db.ExecContext(ctx, `INSERT INTO policy_acknowledgements (tenant_id, policy_id, version, employee_id, user_id, ip) VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (tenant_id, policy_id, version, employee_id) DO NOTHING`, p.TenantID, id, ver, emp, p.UserID, truncate(ctx.Request().Ip(), 64))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	first := false
	if n, _ := res.RowsAffected(); n > 0 {
		first = true
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.policy.acknowledge", ObjectType: "policy", ObjectID: id.String(), After: map[string]any{"version": ver}})
	}
	var at time.Time
	if err := db.QueryRowContext(ctx, `SELECT acknowledged_at FROM policy_acknowledgements WHERE tenant_id=$1 AND policy_id=$2 AND version=$3 AND employee_id=$4`, p.TenantID, id, ver, emp).Scan(&at); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, map[string]any{"id": id, "version": ver, "acknowledged": true, "acknowledged_at": at, "already_acknowledged": !first})
}
