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

// target is what a reaction, comment or vote refers to.
type target struct {
	Type      string // news | post
	ID        uuid.UUID
	AuthorEmp *uuid.UUID
	Kind      string // post kind (post, kudos, question, poll)
	ClosesAt  *time.Time
}

// resolveTarget finds the news post or feed post the viewer is allowed to interact with.
// Anything unpublished, removed or addressed to someone else is a 404.
func resolveTarget(ctx context.Context, db core.DBTX, v viewer, id uuid.UUID) (target, error) {
	t := target{ID: id}
	var one int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM news_posts n WHERE n.tenant_id=$1 AND n.id=$2 AND n.status='published' AND `+audienceSQL("news_audience", "post_id", "n", "$3", "$4"),
		v.TenantID, id, v.EntityID, v.DepartmentID).Scan(&one)
	if err == nil {
		t.Type = "news"
		return t, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return t, core.ErrInternal(err)
	}
	err = db.QueryRowContext(ctx, `SELECT author_employee_id, kind, poll_closes_at FROM feed_posts WHERE tenant_id=$1 AND id=$2 AND status='published'`, v.TenantID, id).
		Scan(&t.AuthorEmp, &t.Kind, &t.ClosesAt)
	if errors.Is(err, sql.ErrNoRows) {
		return t, core.ErrNotFound("Post")
	}
	if err != nil {
		return t, core.ErrInternal(err)
	}
	t.Type = "post"
	return t, nil
}

type reactReq struct {
	Kind string `json:"kind" validate:"omitempty,oneof=like celebrate love insightful"`
}

// React handles POST /feed/posts/{id}/react: toggles the viewer's reaction (same kind again removes it).
func React(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Post")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req reactReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if req.Kind == "" {
		req.Kind = "like"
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
	t, err := resolveTarget(ctx, db, v, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	reacted := true
	res, err := db.ExecContext(ctx, `DELETE FROM feed_reactions WHERE tenant_id=$1 AND target_type=$2 AND target_id=$3 AND employee_id=$4 AND kind=$5`, p.TenantID, t.Type, id, emp, req.Kind)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n > 0 {
		reacted = false
	} else if _, err := db.ExecContext(ctx, `INSERT INTO feed_reactions (tenant_id, target_type, target_id, employee_id, kind) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (tenant_id, target_type, target_id, employee_id) DO UPDATE SET kind=EXCLUDED.kind`, p.TenantID, t.Type, id, emp, req.Kind); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM feed_reactions WHERE tenant_id=$1 AND target_id=$2`, p.TenantID, id).Scan(&n); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, map[string]any{"id": id, "reacted": reacted, "kind": req.Kind, "reaction_count": n})
}

type commentReq struct {
	Body string `json:"body" validate:"required,notblank,max=1000"`
}

// Comment handles POST /feed/posts/{id}/comment.
func Comment(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Post")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req commentReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if err := clean.Fields(map[string]string{"body": req.Body}); err != nil {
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
	t, err := resolveTarget(ctx, db, v, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var out commentOut
	var title string
	err = db.QueryRowContext(ctx, `WITH c AS (INSERT INTO feed_comments (tenant_id, target_type, target_id, author_employee_id, body) VALUES ($1,$2,$3,$4,$5) RETURNING id, body, created_at)
		SELECT c.id, c.body, c.created_at, e.first_name || ' ' || e.last_name, e.job_title FROM c, employees e WHERE e.tenant_id=$1 AND e.id=$4`,
		p.TenantID, t.Type, id, emp, req.Body).Scan(&out.ID, &out.Body, &out.CreatedAt, &out.Author.Name, &title)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	out.Author.ID, out.Author.Title, out.AuthorName, out.Mine = &emp, &title, out.Author.Name, true
	if t.AuthorEmp != nil && *t.AuthorEmp != emp {
		_, _ = notify.ToEmployees(ctx, db, p.TenantID, []uuid.UUID{*t.AuthorEmp}, notify.Message{Kind: "feed.comment", Title: p.Name + " commented on your post", Body: truncate(req.Body, 200), Link: "/"})
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM feed_comments WHERE tenant_id=$1 AND target_id=$2 AND status='published'`, p.TenantID, id).Scan(&n); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.JSON(ctx, 201, map[string]any{"data": out, "comment_count": n})
}

// Comments handles GET /feed/posts/{id}/comments (newest first, cursor paginated).
func Comments(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Post")
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	v, err := loadViewer(ctx, db, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if _, err := resolveTarget(ctx, db, v, id); err != nil {
		return core.Fail(ctx, err)
	}
	b := sqlb.New(p.TenantID, id)
	q := `SELECT c.id, c.body, c.created_at, c.author_employee_id, e.first_name || ' ' || e.last_name, e.job_title
		FROM feed_comments c JOIN employees e ON e.tenant_id=c.tenant_id AND e.id=c.author_employee_id
		WHERE c.tenant_id=$1 AND c.target_id=$2 AND c.status='published'`
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		cid, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		q += ` AND (c.created_at, c.id) < (` + b.Ph(ts) + `,` + b.Ph(cid) + `)`
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	q += ` ORDER BY c.created_at DESC, c.id DESC LIMIT ` + b.Ph(pq.Limit+1)
	rows, err := db.QueryContext(ctx, q, b.Args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []commentOut{}
	for rows.Next() {
		var c commentOut
		var aid uuid.UUID
		var title string
		if err := rows.Scan(&c.ID, &c.Body, &c.CreatedAt, &aid, &c.Author.Name, &title); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		c.Author.ID, c.Author.Title, c.AuthorName = &aid, &title, c.Author.Name
		c.Mine = v.EmployeeID != nil && *v.EmployeeID == aid
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

type voteReq struct {
	OptionID string `json:"option_id" validate:"required,uuid"`
}

// Vote handles POST /feed/posts/{id}/vote: one vote per employee per poll; repeating the same vote is a no-op.
func Vote(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Post")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req voteReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	opt, _ := uuid.Parse(req.OptionID)
	db := core.DBFor(ctx)
	v, err := loadViewer(ctx, db, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	emp, err := v.needEmployee()
	if err != nil {
		return core.Fail(ctx, err)
	}
	t, err := resolveTarget(ctx, db, v, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if t.Type != "post" || t.Kind != "poll" {
		return core.Fail(ctx, core.ErrNotFound("Poll"))
	}
	if t.ClosesAt != nil && time.Now().After(*t.ClosesAt) {
		return core.Fail(ctx, core.ErrConflict("This poll is closed"))
	}
	var one int
	if err := db.QueryRowContext(ctx, `SELECT 1 FROM feed_poll_options WHERE tenant_id=$1 AND post_id=$2 AND id=$3`, p.TenantID, id, opt).Scan(&one); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"option_id": "is not an option of this poll"}))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	res, err := db.ExecContext(ctx, `INSERT INTO feed_poll_votes (tenant_id, post_id, option_id, employee_id) VALUES ($1,$2,$3,$4) ON CONFLICT (post_id, employee_id) DO NOTHING`, p.TenantID, id, opt, emp)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var prev uuid.UUID
		if err := db.QueryRowContext(ctx, `SELECT option_id FROM feed_poll_votes WHERE tenant_id=$1 AND post_id=$2 AND employee_id=$3`, p.TenantID, id, emp).Scan(&prev); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if prev != opt {
			return core.Fail(ctx, core.ErrConflict("You have already voted in this poll"))
		}
	}
	polls, err := loadPolls(ctx, db, p.TenantID, &emp, []uuid.UUID{id}, map[uuid.UUID]*time.Time{id: t.ClosesAt})
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, map[string]any{"id": id, "poll": polls[id]})
}

// DeleteOwnPost handles DELETE /feed/posts/{id}: authors remove their own posts (soft delete).
func DeleteOwnPost(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Post")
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
	res, err := db.ExecContext(ctx, `UPDATE feed_posts SET status='removed', removed_by=$3, removed_at=now() WHERE tenant_id=$1 AND id=$2 AND author_employee_id=$4 AND status='published'`, p.TenantID, id, p.UserID, emp)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrNotFound("Post"))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.feed.post_delete", ObjectType: "feed_post", ObjectID: id.String()})
	return core.NoContent(ctx)
}

// DeleteOwnComment handles DELETE /feed/comments/{id}.
func DeleteOwnComment(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Comment")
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
	res, err := db.ExecContext(ctx, `UPDATE feed_comments SET status='removed', removed_by=$3, removed_at=now() WHERE tenant_id=$1 AND id=$2 AND author_employee_id=$4 AND status='published'`, p.TenantID, id, p.UserID, emp)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrNotFound("Comment"))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.feed.comment_delete", ObjectType: "feed_comment", ObjectID: id.String()})
	return core.NoContent(ctx)
}

type reportReq struct {
	Reason string `json:"reason" validate:"max=500"`
}

func report(kind string) func(contractshttp.Context) contractshttp.Response {
	return func(ctx contractshttp.Context) contractshttp.Response {
		p := core.PrincipalFrom(ctx)
		id, err := routeUUID(ctx, "id", "Item")
		if err != nil {
			return core.Fail(ctx, err)
		}
		var req reportReq
		if err := bindOptional(ctx, &req); err != nil {
			return core.Fail(ctx, err)
		}
		if err := clean.Fields(map[string]string{"reason": req.Reason}); err != nil {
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
		var one int
		q := `SELECT 1 FROM feed_posts WHERE tenant_id=$1 AND id=$2 AND status='published'`
		if kind == "comment" {
			q = `SELECT 1 FROM feed_comments WHERE tenant_id=$1 AND id=$2 AND status='published'`
		}
		if err := db.QueryRowContext(ctx, q, p.TenantID, id).Scan(&one); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return core.Fail(ctx, core.ErrNotFound("Item"))
			}
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO feed_reports (tenant_id, target_type, target_id, reporter_employee_id, reason) VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`,
			p.TenantID, kind, id, emp, strings.TrimSpace(req.Reason)); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.feed.report", ObjectType: "feed_" + kind, ObjectID: id.String()})
		return core.JSON(ctx, 202, map[string]any{"data": map[string]any{"reported": true}})
	}
}

// ReportPost handles POST /feed/posts/{id}/report.
var ReportPost = report("post")

// ReportComment handles POST /feed/comments/{id}/report.
var ReportComment = report("comment")

// ---------- admin moderation ----------

type reportOut struct {
	ID          uuid.UUID  `json:"id"`
	TargetType  string     `json:"target_type"`
	TargetID    uuid.UUID  `json:"target_id"`
	Reason      string     `json:"reason"`
	Status      string     `json:"status"`
	Reporter    string     `json:"reporter"`
	Author      *string    `json:"author"`
	Excerpt     *string    `json:"excerpt"`
	TargetState *string    `json:"target_status"`
	CreatedAt   time.Time  `json:"created_at"`
	ResolvedAt  *time.Time `json:"resolved_at"`
}

// AdminReports handles GET /admin/feed/reports?status=open|removed|dismissed|all.
func AdminReports(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	st := ctx.Request().Query("status", "open")
	if st != "all" && st != "open" && st != "removed" && st != "dismissed" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "must be open, removed, dismissed or all"}))
	}
	b := sqlb.New(p.TenantID)
	if st != "all" {
		b.And(`r.status = ?`, st)
	}
	info := core.PageInfo{Limit: pq.Limit}
	q := `SELECT r.id, r.target_type, r.target_id, r.reason, r.status, rep.first_name || ' ' || rep.last_name,
		coalesce(pa.first_name || ' ' || pa.last_name, ca.first_name || ' ' || ca.last_name), left(coalesce(fp.body, fc.body), 300), coalesce(fp.status, fc.status), r.created_at, r.resolved_at
		FROM feed_reports r
		JOIN employees rep ON rep.tenant_id=r.tenant_id AND rep.id=r.reporter_employee_id
		LEFT JOIN feed_posts fp ON r.target_type='post' AND fp.tenant_id=r.tenant_id AND fp.id=r.target_id
		LEFT JOIN employees pa ON pa.tenant_id=fp.tenant_id AND pa.id=fp.author_employee_id
		LEFT JOIN feed_comments fc ON r.target_type='comment' AND fc.tenant_id=r.tenant_id AND fc.id=r.target_id
		LEFT JOIN employees ca ON ca.tenant_id=fc.tenant_id AND ca.id=fc.author_employee_id
		WHERE r.tenant_id=$1` + b.Where()
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		rid, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		q += ` AND (r.created_at, r.id) < (` + b.Ph(ts) + `,` + b.Ph(rid) + `)`
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	q += ` ORDER BY r.created_at DESC, r.id DESC LIMIT ` + b.Ph(pq.Limit+1)
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, b.Args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []reportOut{}
	for rows.Next() {
		var r reportOut
		if err := rows.Scan(&r.ID, &r.TargetType, &r.TargetID, &r.Reason, &r.Status, &r.Reporter, &r.Author, &r.Excerpt, &r.TargetState, &r.CreatedAt, &r.ResolvedAt); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

type resolveReportReq struct {
	Action string `json:"action" validate:"required,oneof=remove dismiss"`
	Note   string `json:"note" validate:"max=500"`
}

func removeTarget(ctx context.Context, db core.DBTX, tenant uuid.UUID, typ string, id, by uuid.UUID) (bool, error) {
	table := "feed_posts"
	if typ == "comment" {
		table = "feed_comments"
	}
	res, err := db.ExecContext(ctx, `UPDATE `+table+` SET status='removed', removed_by=$3, removed_at=now() WHERE tenant_id=$1 AND id=$2 AND status='published'`, tenant, id, by)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// AdminResolveReport handles POST /admin/feed/reports/{id}/resolve {action: remove|dismiss}.
func AdminResolveReport(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Report")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req resolveReportReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if err := clean.Fields(map[string]string{"note": req.Note}); err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	var typ, status string
	var tid uuid.UUID
	err = db.QueryRowContext(ctx, `SELECT target_type, target_id, status FROM feed_reports WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, p.TenantID, id).Scan(&typ, &tid, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return core.Fail(ctx, core.ErrNotFound("Report"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if status != "open" {
		return core.Fail(ctx, core.ErrConflict("This report is already resolved"))
	}
	newStatus := "dismissed"
	if req.Action == "remove" {
		newStatus = "removed"
		if _, err := removeTarget(ctx, db, p.TenantID, typ, tid, p.UserID); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	// every open report on the same target is settled together
	if _, err := db.ExecContext(ctx, `UPDATE feed_reports SET status=$4, resolved_by=$5, resolved_at=now(), note=$6 WHERE tenant_id=$1 AND target_type=$2 AND target_id=$3 AND status='open'`,
		p.TenantID, typ, tid, newStatus, p.UserID, strings.TrimSpace(req.Note)); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.moderation.resolve", ObjectType: "feed_" + typ, ObjectID: tid.String(), After: map[string]any{"action": req.Action, "report_id": id.String()}})
	return core.OK(ctx, map[string]any{"id": id, "status": newStatus})
}

// AdminRemovePost handles POST /admin/feed/posts/{id}/remove.
func AdminRemovePost(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Post")
	if err != nil {
		return core.Fail(ctx, err)
	}
	ok, err := removeTarget(ctx, core.DBFor(ctx), p.TenantID, "post", id, p.UserID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Post"))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.moderation.remove_post", ObjectType: "feed_post", ObjectID: id.String()})
	return core.NoContent(ctx)
}

// AdminRestorePost handles POST /admin/feed/posts/{id}/restore.
func AdminRestorePost(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Post")
	if err != nil {
		return core.Fail(ctx, err)
	}
	res, err := core.DBFor(ctx).ExecContext(ctx, `UPDATE feed_posts SET status='published', removed_by=NULL, removed_at=NULL WHERE tenant_id=$1 AND id=$2 AND status='removed'`, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrNotFound("Post"))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.moderation.restore_post", ObjectType: "feed_post", ObjectID: id.String()})
	return core.NoContent(ctx)
}

// AdminRemoveComment handles DELETE /admin/feed/comments/{id}.
func AdminRemoveComment(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Comment")
	if err != nil {
		return core.Fail(ctx, err)
	}
	ok, err := removeTarget(ctx, core.DBFor(ctx), p.TenantID, "comment", id, p.UserID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Comment"))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.moderation.remove_comment", ObjectType: "feed_comment", ObjectID: id.String()})
	return core.NoContent(ctx)
}

type pinReq struct {
	Pinned bool `json:"pinned"`
}

// AdminPinPost handles PATCH /admin/feed/posts/{id} {pinned}.
func AdminPinPost(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "Post")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req pinReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	res, err := core.DBFor(ctx).ExecContext(ctx, `UPDATE feed_posts SET pinned=$3 WHERE tenant_id=$1 AND id=$2`, p.TenantID, id, req.Pinned)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrNotFound("Post"))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.moderation.pin_post", ObjectType: "feed_post", ObjectID: id.String(), After: map[string]any{"pinned": req.Pinned}})
	return core.OK(ctx, map[string]any{"id": id, "pinned": req.Pinned})
}

type adminPostOut struct {
	ID        uuid.UUID `json:"id"`
	Kind      string    `json:"kind"`
	Body      string    `json:"body"`
	Status    string    `json:"status"`
	Pinned    bool      `json:"pinned"`
	Author    string    `json:"author"`
	CreatedAt time.Time `json:"created_at"`
	Comments  int       `json:"comment_count"`
	Reports   int       `json:"open_reports"`
}

// AdminPosts handles GET /admin/feed/posts?status=&kind=&q=.
func AdminPosts(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	req := ctx.Request()
	b := sqlb.New(p.TenantID)
	if s := req.Query("status"); s != "" {
		if s != "published" && s != "removed" {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "must be published or removed"}))
		}
		b.And(`f.status = ?`, s)
	}
	if k := req.Query("kind"); k != "" {
		if k != "post" && k != "kudos" && k != "question" && k != "poll" {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"kind": "must be post, kudos, question or poll"}))
		}
		b.And(`f.kind = ?`, k)
	}
	if q, err := clean.Query("q", req.Query("q"), 100); err != nil {
		return core.Fail(ctx, err)
	} else if q != "" {
		b.And(`f.body ILIKE ? ESCAPE '\'`, sqlb.Like(q))
	}
	info := core.PageInfo{Limit: pq.Limit}
	q := `SELECT f.id, f.kind, f.body, f.status, f.pinned, a.first_name || ' ' || a.last_name, f.created_at,
		(SELECT count(*) FROM feed_comments c WHERE c.tenant_id=f.tenant_id AND c.target_id=f.id AND c.status='published'),
		(SELECT count(*) FROM feed_reports r WHERE r.tenant_id=f.tenant_id AND r.target_type='post' AND r.target_id=f.id AND r.status='open')
		FROM feed_posts f JOIN employees a ON a.tenant_id=f.tenant_id AND a.id=f.author_employee_id WHERE f.tenant_id=$1` + b.Where()
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		pid, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		q += ` AND (f.created_at, f.id) < (` + b.Ph(ts) + `,` + b.Ph(pid) + `)`
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	q += ` ORDER BY f.created_at DESC, f.id DESC LIMIT ` + b.Ph(pq.Limit+1)
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, b.Args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []adminPostOut{}
	for rows.Next() {
		var x adminPostOut
		if err := rows.Scan(&x.ID, &x.Kind, &x.Body, &x.Status, &x.Pinned, &x.Author, &x.CreatedAt, &x.Comments, &x.Reports); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}
