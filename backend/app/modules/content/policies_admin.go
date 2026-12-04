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
	"crayhr/app/lib/content/sqlb"
)

// audCond is true for an employee row e inside the audience of policy row p.
const audCond = `(NOT EXISTS (SELECT 1 FROM policy_audience a WHERE a.tenant_id=p.tenant_id AND a.policy_id=p.id)
	OR EXISTS (SELECT 1 FROM policy_audience a WHERE a.tenant_id=p.tenant_id AND a.policy_id=p.id AND (a.entity_id=e.entity_id OR a.department_id IN (SELECT department_ancestors(e.department_id)))))`

type adminPolicyOut struct {
	ID                      uuid.UUID  `json:"id"`
	Kind                    string     `json:"kind"`
	Title                   string     `json:"title"`
	Category                string     `json:"category"`
	Owner                   string     `json:"owner"`
	Status                  string     `json:"status"`
	Version                 int        `json:"version"`
	RequiresAcknowledgement bool       `json:"requires_acknowledgement"`
	AckDueDays              int        `json:"ack_due_days"`
	ReviewDate              *string    `json:"review_date"`
	HasDraft                bool       `json:"has_draft"`
	AudienceCount           int        `json:"audience_count"`
	AcknowledgedCount       int        `json:"acknowledged_count"`
	AcknowledgedPct         int        `json:"acknowledged_pct"`
	UpdatedAt               time.Time  `json:"updated_at"`
	PublishedAt             *time.Time `json:"published_at"`
}

const adminPolicyCols = `p.id, p.kind, p.title, p.category, p.owner, p.status, p.current_version, p.requires_acknowledgement, p.ack_due_days,
	to_char(p.review_date,'YYYY-MM-DD'), EXISTS (SELECT 1 FROM policy_versions d WHERE d.tenant_id=p.tenant_id AND d.policy_id=p.id AND d.status='draft'),
	CASE WHEN p.status='published' THEN (SELECT count(*) FROM employees e WHERE e.tenant_id=p.tenant_id AND e.status<>'terminated' AND ` + audCond + `) ELSE 0 END,
	CASE WHEN p.status='published' THEN (SELECT count(*) FROM policy_acknowledgements k JOIN employees e ON e.tenant_id=k.tenant_id AND e.id=k.employee_id
		WHERE k.tenant_id=p.tenant_id AND k.policy_id=p.id AND k.version=p.current_version AND e.status<>'terminated' AND ` + audCond + `) ELSE 0 END,
	p.updated_at, p.published_at`

func scanAdminPolicy(r scanner) (adminPolicyOut, error) {
	var o adminPolicyOut
	err := r.Scan(&o.ID, &o.Kind, &o.Title, &o.Category, &o.Owner, &o.Status, &o.Version, &o.RequiresAcknowledgement, &o.AckDueDays, &o.ReviewDate, &o.HasDraft,
		&o.AudienceCount, &o.AcknowledgedCount, &o.UpdatedAt, &o.PublishedAt)
	if o.AudienceCount > 0 {
		o.AcknowledgedPct = o.AcknowledgedCount * 100 / o.AudienceCount
		if o.AcknowledgedPct > 100 {
			o.AcknowledgedPct = 100
		}
	}
	return o, err
}

// AdminPolicies handles GET /admin/policies?status=&kind=&category=&q=.
func AdminPolicies(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	req := ctx.Request()
	b := sqlb.New(p.TenantID)
	if s := req.Query("status"); s != "" {
		if s != "draft" && s != "published" && s != "archived" {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "must be draft, published or archived"}))
		}
		b.And(`p.status = ?`, s)
	}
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
	q := `SELECT ` + adminPolicyCols + ` FROM policies p WHERE p.tenant_id=$1` + b.Where()
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		q += ` AND (p.updated_at, p.id) < (` + b.Ph(ts) + `,` + b.Ph(id) + `)`
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	q += ` ORDER BY p.updated_at DESC, p.id DESC LIMIT ` + b.Ph(pq.Limit+1)
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, b.Args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []adminPolicyOut{}
	for rows.Next() {
		o, err := scanAdminPolicy(rows)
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
		info.NextCursor = core.EncodeCursor(last.UpdatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

type adminPolicyDetail struct {
	adminPolicyOut
	Body          string       `json:"body"`
	PublishedBody *string      `json:"published_body"`
	ChangeNote    string       `json:"change_note"`
	Versions      []versionOut `json:"versions"`
	Audience      Audience     `json:"audience"`
	FileID        *uuid.UUID   `json:"file_id"`
	FileName      *string      `json:"file_name"`
	FileURL       *string      `json:"file_url"`
}

func loadAdminPolicy(ctx context.Context, db core.DBTX, p *core.Principal, id uuid.UUID) (adminPolicyDetail, error) {
	var d adminPolicyDetail
	row := db.QueryRowContext(ctx, `SELECT `+adminPolicyCols+`,
		coalesce(dr.body, pb.body, ''), pb.body, coalesce(dr.change_note, ''), f.id, f.original_name
		FROM policies p
		LEFT JOIN policy_versions dr ON dr.tenant_id=p.tenant_id AND dr.policy_id=p.id AND dr.status='draft'
		LEFT JOIN policy_versions pb ON pb.tenant_id=p.tenant_id AND pb.policy_id=p.id AND pb.status='published'
		LEFT JOIN policy_files f ON f.tenant_id=p.tenant_id AND f.id=coalesce(dr.file_id, pb.file_id)
		WHERE p.tenant_id=$1 AND p.id=$2`, p.TenantID, id)
	err := row.Scan(&d.ID, &d.Kind, &d.Title, &d.Category, &d.Owner, &d.Status, &d.Version, &d.RequiresAcknowledgement, &d.AckDueDays, &d.ReviewDate, &d.HasDraft,
		&d.AudienceCount, &d.AcknowledgedCount, &d.UpdatedAt, &d.PublishedAt, &d.Body, &d.PublishedBody, &d.ChangeNote, &d.FileID, &d.FileName)
	if errors.Is(err, sql.ErrNoRows) {
		return d, core.ErrNotFound("Policy")
	}
	if err != nil {
		return d, core.ErrInternal(err)
	}
	if d.AudienceCount > 0 {
		d.AcknowledgedPct = min(100, d.AcknowledgedCount*100/d.AudienceCount)
	}
	if d.Versions, err = versionsOf(ctx, db, p.TenantID, id, true); err != nil {
		return d, err
	}
	au, err := audiencesFor(ctx, db, p.TenantID, []uuid.UUID{id}, "policy_audience", "policy_id")
	if err != nil {
		return d, err
	}
	d.Audience = au[id]
	if d.FileID != nil {
		u := signedFileURL(p.TenantID, p.UserID, *d.FileID, time.Now())
		d.FileURL = &u
	}
	return d, nil
}

// AdminPolicyGet handles GET /admin/policies/{id}.
func AdminPolicyGet(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Policy")
	if err != nil {
		return core.Fail(ctx, err)
	}
	d, err := loadAdminPolicy(ctx, core.DBFor(ctx), core.PrincipalFrom(ctx), id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, d)
}

type policyCreateReq struct {
	Title                   string    `json:"title" validate:"required,notblank,max=200"`
	Kind                    string    `json:"kind" validate:"omitempty,oneof=policy document"`
	Body                    string    `json:"body" validate:"max=200000"`
	Owner                   string    `json:"owner" validate:"max=120"`
	Category                string    `json:"category" validate:"max=80"`
	RequiresAcknowledgement bool      `json:"requires_acknowledgement"`
	AckDueDays              int       `json:"ack_due_days" validate:"omitempty,min=1,max=365"`
	ReviewDate              string    `json:"review_date" validate:"omitempty,datetime=2006-01-02"`
	Publish                 bool      `json:"publish"`
	ChangeNote              string    `json:"change_note" validate:"max=500"`
	Audience                *Audience `json:"audience"`
}

// AdminPolicyCreate handles POST /admin/policies.
func AdminPolicyCreate(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	var req policyCreateReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if err := clean.Fields(map[string]string{"title": req.Title, "body": req.Body, "owner": req.Owner, "category": req.Category, "change_note": req.ChangeNote}); err != nil {
		return core.Fail(ctx, err)
	}
	if req.Kind == "" {
		req.Kind = "policy"
	}
	if req.Category = strings.TrimSpace(req.Category); req.Category == "" {
		req.Category = "General"
	}
	if req.AckDueDays == 0 {
		req.AckDueDays = 14
	}
	var review any
	if req.ReviewDate != "" {
		review = req.ReviewDate
	}
	db := core.DBFor(ctx)
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO policies (tenant_id, kind, title, category, owner, requires_acknowledgement, ack_due_days, review_date, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8::date,$9) RETURNING id`,
		p.TenantID, req.Kind, strings.TrimSpace(req.Title), req.Category, strings.TrimSpace(req.Owner), req.RequiresAcknowledgement, req.AckDueDays, review, p.UserID).Scan(&id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO policy_versions (tenant_id, policy_id, version, status, body, change_note, created_by) VALUES ($1,$2,1,'draft',$3,$4,$5)`,
		p.TenantID, id, req.Body, req.ChangeNote, p.UserID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if req.Audience != nil {
		if err := setAudience(ctx, db, p.TenantID, id, "policy_audience", "policy_id", *req.Audience); err != nil {
			return core.Fail(ctx, err)
		}
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.policy.create", ObjectType: "policy", ObjectID: id.String(), After: map[string]any{"title": req.Title, "kind": req.Kind, "publish": req.Publish}})
	if req.Publish {
		if err := publishAndAnnounce(ctx, db, p, polRow{ID: id, Kind: req.Kind, Title: req.Title, Status: "draft", Requires: req.RequiresAcknowledgement}); err != nil {
			return core.Fail(ctx, err)
		}
	}
	d, err := loadAdminPolicy(ctx, db, p, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, d)
}

func publishAndAnnounce(ctx context.Context, db core.DBTX, p *core.Principal, pol polRow) error {
	ver, err := publishDraft(ctx, db, p, pol)
	if err != nil {
		return err
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.policy.publish", ObjectType: "policy", ObjectID: pol.ID.String(), After: map[string]any{"version": ver}})
	if err := core.Emit(ctx, db, p.TenantID, core.DomainEvent{Name: "policy.published", ObjectType: "policy", ObjectID: pol.ID, ActorID: &p.UserID,
		Payload: map[string]any{"version": ver, "requires_acknowledgement": pol.Requires}}); err != nil {
		return core.ErrInternal(err)
	}
	if pol.Requires {
		notifyPublished(ctx, db, p.TenantID, pol, ver)
	}
	return nil
}

type policyPatchReq struct {
	Title                   *string   `json:"title" validate:"omitempty,notblank,max=200"`
	Body                    *string   `json:"body" validate:"omitempty,max=200000"`
	Owner                   *string   `json:"owner" validate:"omitempty,max=120"`
	Category                *string   `json:"category" validate:"omitempty,notblank,max=80"`
	RequiresAcknowledgement *bool     `json:"requires_acknowledgement"`
	AckDueDays              *int      `json:"ack_due_days" validate:"omitempty,min=1,max=365"`
	ReviewDate              *string   `json:"review_date" validate:"omitempty"`
	Status                  *string   `json:"status" validate:"omitempty,oneof=published archived"`
	Publish                 bool      `json:"publish"`
	ChangeNote              *string   `json:"change_note" validate:"omitempty,max=500"`
	Audience                *Audience `json:"audience"`
}

// AdminPolicyPatch handles PATCH /admin/policies/{id}. Text edits go to the draft version; publish:true
// promotes the draft; status archived|published archives or restores the policy.
func AdminPolicyPatch(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Policy")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req policyPatchReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	f := map[string]string{}
	for k, v := range map[string]*string{"title": req.Title, "body": req.Body, "owner": req.Owner, "category": req.Category, "change_note": req.ChangeNote} {
		if v != nil {
			f[k] = *v
		}
	}
	if err := clean.Fields(f); err != nil {
		return core.Fail(ctx, err)
	}
	var review any
	setReview := false
	if req.ReviewDate != nil {
		setReview = true
		if *req.ReviewDate != "" {
			if _, err := time.Parse("2006-01-02", *req.ReviewDate); err != nil {
				return core.Fail(ctx, core.ErrValidation(map[string]string{"review_date": "must be YYYY-MM-DD"}))
			}
			review = *req.ReviewDate
		}
	}
	db := core.DBFor(ctx)
	pol, err := lockPolicy(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	textEdit := req.Body != nil || req.ChangeNote != nil
	if pol.Status == "archived" && (textEdit || req.Publish) {
		return core.Fail(ctx, core.ErrConflict("Archived policies are read-only; restore it first"))
	}
	if req.Status != nil {
		if *req.Status == "published" && pol.Current == 0 && !req.Publish {
			return core.Fail(ctx, core.ErrConflict("This policy has never been published; send publish:true"))
		}
		if pol.Status != *req.Status && !PolicyTransition(pol.Status, *req.Status) {
			return core.Fail(ctx, core.ErrConflict("A "+pol.Status+" policy cannot become "+*req.Status))
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE policies SET title=coalesce($3,title), category=coalesce($4,category), owner=coalesce($5,owner),
		requires_acknowledgement=coalesce($6::boolean,requires_acknowledgement), ack_due_days=coalesce($7::integer,ack_due_days),
		review_date=CASE WHEN $8::boolean THEN $9::date ELSE review_date END, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		p.TenantID, id, trimPtr(req.Title), trimPtr(req.Category), trimPtr(req.Owner), req.RequiresAcknowledgement, req.AckDueDays, setReview, review); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if req.Title != nil {
		pol.Title = strings.TrimSpace(*req.Title)
	}
	if req.RequiresAcknowledgement != nil {
		pol.Requires = *req.RequiresAcknowledgement
	}
	if textEdit {
		if err := ensureDraft(ctx, db, p, pol); err != nil {
			return core.Fail(ctx, err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE policy_versions SET body=coalesce($3,body), change_note=coalesce($4,change_note) WHERE tenant_id=$1 AND policy_id=$2 AND status='draft'`,
			p.TenantID, id, req.Body, req.ChangeNote); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	if req.Audience != nil {
		if err := setAudience(ctx, db, p.TenantID, id, "policy_audience", "policy_id", *req.Audience); err != nil {
			return core.Fail(ctx, err)
		}
	}
	switch {
	case req.Publish:
		if err := publishAndAnnounce(ctx, db, p, pol); err != nil {
			return core.Fail(ctx, err)
		}
	case req.Status != nil && *req.Status == "archived" && pol.Status != "archived":
		if _, err := db.ExecContext(ctx, `UPDATE policies SET status='archived', updated_at=now() WHERE tenant_id=$1 AND id=$2`, p.TenantID, id); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.policy.archive", ObjectType: "policy", ObjectID: id.String()})
	case req.Status != nil && *req.Status == "published" && pol.Status == "archived":
		if _, err := db.ExecContext(ctx, `UPDATE policies SET status='published', updated_at=now() WHERE tenant_id=$1 AND id=$2`, p.TenantID, id); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.policy.restore", ObjectType: "policy", ObjectID: id.String()})
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.policy.update", ObjectType: "policy", ObjectID: id.String(), After: map[string]any{"fields": patchedFields(req)}})
	d, err := loadAdminPolicy(ctx, db, p, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, d)
}

func trimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	return &t
}

func patchedFields(r policyPatchReq) []string {
	var out []string
	add := func(ok bool, n string) {
		if ok {
			out = append(out, n)
		}
	}
	add(r.Title != nil, "title")
	add(r.Body != nil, "body")
	add(r.Owner != nil, "owner")
	add(r.Category != nil, "category")
	add(r.RequiresAcknowledgement != nil, "requires_acknowledgement")
	add(r.AckDueDays != nil, "ack_due_days")
	add(r.ReviewDate != nil, "review_date")
	add(r.Status != nil, "status")
	add(r.Publish, "publish")
	add(r.Audience != nil, "audience")
	return out
}

// AdminPolicyDelete handles DELETE /admin/policies/{id}: only never-published policies can be deleted.
func AdminPolicyDelete(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Policy")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	pol, err := lockPolicy(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if pol.Current > 0 {
		return core.Fail(ctx, core.ErrConflict("A published policy cannot be deleted; archive it instead"))
	}
	var keys []string
	rows, err := db.QueryContext(ctx, `SELECT storage_key FROM policy_files WHERE tenant_id=$1 AND policy_id=$2`, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err == nil {
			keys = append(keys, k)
		}
	}
	rows.Close()
	if _, err := db.ExecContext(ctx, `DELETE FROM policies WHERE tenant_id=$1 AND id=$2`, p.TenantID, id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for _, k := range keys {
		_ = storage().Delete(ctx, k)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.policy.delete", ObjectType: "policy", ObjectID: id.String(), Before: map[string]any{"title": pol.Title}})
	return core.NoContent(ctx)
}

type ackOut struct {
	EmployeeID     uuid.UUID  `json:"employee_id"`
	EmployeeName   string     `json:"employee_name"`
	Department     string     `json:"department"`
	Entity         string     `json:"entity"`
	Version        int        `json:"version"`
	AcknowledgedAt *time.Time `json:"acknowledged_at"`
}

// AdminPolicyAcks handles GET /admin/policies/{id}/acknowledgements?status=acknowledged|pending|all&version=.
func AdminPolicyAcks(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Policy")
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	st := ctx.Request().Query("status", "acknowledged")
	if st != "acknowledged" && st != "pending" && st != "all" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "must be acknowledged, pending or all"}))
	}
	db := core.DBFor(ctx)
	var cur int
	if err := db.QueryRowContext(ctx, `SELECT current_version FROM policies WHERE tenant_id=$1 AND id=$2`, p.TenantID, id).Scan(&cur); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return core.Fail(ctx, core.ErrNotFound("Policy"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	ver := cur
	if vq := ctx.Request().Query("version"); vq != "" {
		n := ctx.Request().QueryInt("version", 0)
		if n < 1 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"version": "must be a positive integer"}))
		}
		ver = n
	}
	b := sqlb.New(p.TenantID, id, ver)
	q := `SELECT e.id, e.first_name || ' ' || e.last_name, coalesce(d.name,''), en.name, $3::int, k.acknowledged_at
		FROM policies p JOIN employees e ON e.tenant_id=p.tenant_id AND e.status<>'terminated' AND ` + audCond + `
		LEFT JOIN policy_acknowledgements k ON k.tenant_id=p.tenant_id AND k.policy_id=p.id AND k.version=$3 AND k.employee_id=e.id
		LEFT JOIN departments d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
		JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id
		WHERE p.tenant_id=$1 AND p.id=$2`
	switch st {
	case "acknowledged":
		q += ` AND k.id IS NOT NULL`
	case "pending":
		q += ` AND k.id IS NULL`
	}
	if len(pq.Cursor) == 2 {
		eid, e := uuid.Parse(pq.Cursor[1])
		if e != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		q += ` AND (lower(e.first_name || ' ' || e.last_name), e.id) > (` + b.Ph(strings.ToLower(pq.Cursor[0])) + `,` + b.Ph(eid) + `)`
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	q += ` ORDER BY lower(e.first_name || ' ' || e.last_name), e.id LIMIT ` + b.Ph(pq.Limit+1)
	rows, err := db.QueryContext(ctx, q, b.Args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []ackOut{}
	for rows.Next() {
		var a ackOut
		if err := rows.Scan(&a.EmployeeID, &a.EmployeeName, &a.Department, &a.Entity, &a.Version, &a.AcknowledgedAt); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(strings.ToLower(last.EmployeeName), last.EmployeeID.String())
	}
	return core.PageReply(ctx, out, info)
}

// AdminPolicyRemind handles POST /admin/policies/{id}/remind: nudges everyone who has not acknowledged yet.
func AdminPolicyRemind(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Policy")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	pol, err := lockPolicy(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if pol.Status != "published" || !pol.Requires {
		return core.Fail(ctx, core.ErrConflict("Only published policies that require acknowledgement can be chased"))
	}
	n, err := remindPolicy(ctx, db, p.TenantID, pol)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.policy.remind", ObjectType: "policy", ObjectID: id.String(), After: map[string]any{"reminded": n}})
	return core.OK(ctx, map[string]any{"id": id, "reminded": n})
}
