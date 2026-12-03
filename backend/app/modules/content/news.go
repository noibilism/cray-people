package content

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/content/clean"
	"crayhr/app/lib/content/notify"
	"crayhr/app/lib/content/sqlb"
)

type newsOut struct {
	ID            uuid.UUID    `json:"id"`
	Kind          string       `json:"kind"`
	Title         string       `json:"title"`
	Summary       string       `json:"summary"`
	Body          string       `json:"body,omitempty"`
	Status        string       `json:"status"`
	Pinned        bool         `json:"pinned"`
	AuthorID      *uuid.UUID   `json:"author_id"`
	Author        *authorOut   `json:"author"`
	Category      *string      `json:"category"`
	CategoryID    *uuid.UUID   `json:"category_id"`
	CategoryKey   *string      `json:"category_key"`
	ReadMinutes   int          `json:"read_minutes"`
	PublishedAt   *time.Time   `json:"published_at"`
	CreatedAt     time.Time    `json:"created_at"`
	UpdatedAt     time.Time    `json:"updated_at"`
	Audience      *Audience    `json:"audience,omitempty"`
	ReactionCount int          `json:"reaction_count"`
	Reacted       bool         `json:"reacted"`
	CommentCount  int          `json:"comment_count"`
	Comments      []commentOut `json:"comments,omitempty"`
}

const newsCols = `n.id, n.title, n.summary, n.body, n.status, n.pinned, n.author_id, u.name, ae.job_title, n.category_id, c.name, c.key, n.read_minutes, n.published_at, n.created_at, n.updated_at`
const newsFrom = ` FROM news_posts n
	LEFT JOIN news_categories c ON c.tenant_id=n.tenant_id AND c.id=n.category_id
	LEFT JOIN users u ON u.tenant_id=n.tenant_id AND u.id=n.author_id
	LEFT JOIN employees ae ON ae.tenant_id=u.tenant_id AND ae.user_id=u.id`

type scanner interface{ Scan(...any) error }

func scanNews(r scanner, withBody bool) (newsOut, error) {
	var n newsOut
	var aname, atitle *string
	err := r.Scan(&n.ID, &n.Title, &n.Summary, &n.Body, &n.Status, &n.Pinned, &n.AuthorID, &aname, &atitle, &n.CategoryID, &n.Category, &n.CategoryKey, &n.ReadMinutes, &n.PublishedAt, &n.CreatedAt, &n.UpdatedAt)
	if err != nil {
		return n, err
	}
	n.Kind = "news"
	if !withBody {
		n.Body = ""
	}
	if aname != nil {
		n.Author = &authorOut{ID: n.AuthorID, Name: *aname, Title: atitle}
	}
	return n, nil
}

func newsCursor(n newsOut) string {
	ts := n.CreatedAt
	if n.PublishedAt != nil {
		ts = *n.PublishedAt
	}
	return core.EncodeCursor(strconv.FormatBool(n.Pinned), ts.UTC().Format(time.RFC3339Nano), n.ID.String())
}

// listNews returns a page ordered by (pinned, published_at, id) desc. Employees only see published posts addressed to them.
func listNews(ctx contractshttp.Context, publishedOnly bool) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	b := sqlb.New(p.TenantID)
	req := ctx.Request()
	var v viewer
	if publishedOnly {
		if v, err = loadViewer(ctx, db, p); err != nil {
			return core.Fail(ctx, err)
		}
		b.Raw(`n.status='published'`)
		b.Raw(audienceSQL("news_audience", "post_id", "n", b.Ph(v.EntityID), b.Ph(v.DepartmentID)))
	} else if s := req.Query("status"); s != "" {
		if s != "draft" && s != "published" && s != "archived" {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "must be draft, published or archived"}))
		}
		b.And(`n.status = ?`, s)
	}
	if q, err := clean.Query("q", req.Query("q"), 100); err != nil {
		return core.Fail(ctx, err)
	} else if q != "" {
		b.And(`(n.title ILIKE ? ESCAPE '\' OR n.summary ILIKE ? ESCAPE '\')`, sqlb.Like(q), sqlb.Like(q))
	}
	if cat := req.Query("category"); cat != "" {
		if id, err := uuid.Parse(cat); err == nil {
			b.And(`n.category_id = ?`, id)
		} else {
			if _, err := clean.Query("category", cat, 40); err != nil {
				return core.Fail(ctx, err)
			}
			b.And(`c.key = ?`, strings.ToLower(cat))
		}
	}
	info := core.PageInfo{Limit: pq.Limit}
	q := `SELECT ` + newsCols + newsFrom + ` WHERE n.tenant_id=$1` + b.Where()
	if len(pq.Cursor) == 3 {
		pin, e0 := strconv.ParseBool(pq.Cursor[0])
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[1])
		id, e2 := uuid.Parse(pq.Cursor[2])
		if e0 != nil || e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		q += ` AND (n.pinned, coalesce(n.published_at, n.created_at), n.id) < (` + b.Ph(pin) + `,` + b.Ph(ts) + `,` + b.Ph(id) + `)`
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	q += ` ORDER BY n.pinned DESC, coalesce(n.published_at, n.created_at) DESC, n.id DESC LIMIT ` + b.Ph(pq.Limit+1)
	rows, err := db.QueryContext(ctx, q, b.Args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []newsOut{}
	for rows.Next() {
		n, err := scanNews(rows, false)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	rows.Close()
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		info.NextCursor = newsCursor(out[len(out)-1])
	}
	ids := make([]uuid.UUID, len(out))
	for i := range out {
		ids[i] = out[i].ID
	}
	if publishedOnly {
		soc, err := loadSocial(ctx, db, p.TenantID, v.EmployeeID, ids, 0)
		if err != nil {
			return core.Fail(ctx, err)
		}
		for i := range out {
			s := soc[out[i].ID]
			out[i].ReactionCount, out[i].Reacted, out[i].CommentCount = s.Reactions, s.Reacted, s.CommentCount
		}
	} else {
		auds, err := audiencesFor(ctx, db, p.TenantID, ids, "news_audience", "post_id")
		if err != nil {
			return core.Fail(ctx, err)
		}
		for i := range out {
			a := auds[out[i].ID]
			out[i].Audience = &a
		}
	}
	return core.PageReply(ctx, out, info)
}

func getNews(ctx contractshttp.Context, publishedOnly bool) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeUUID(ctx, "id", "News post")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	n, err := loadNews(ctx, db, p, id, publishedOnly)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, n)
}

// loadNews reads one post. Employees get published and addressed posts only (anything else is a 404).
func loadNews(ctx context.Context, db core.DBTX, p *core.Principal, id uuid.UUID, publishedOnly bool) (newsOut, error) {
	b := sqlb.New(p.TenantID, id)
	var v viewer
	if publishedOnly {
		var err error
		if v, err = loadViewer(ctx, db, p); err != nil {
			return newsOut{}, err
		}
		b.Raw(`n.status='published'`)
		b.Raw(audienceSQL("news_audience", "post_id", "n", b.Ph(v.EntityID), b.Ph(v.DepartmentID)))
	}
	n, err := scanNews(db.QueryRowContext(ctx, `SELECT `+newsCols+newsFrom+` WHERE n.tenant_id=$1 AND n.id=$2`+b.Where(), b.Args...), true)
	if errors.Is(err, sql.ErrNoRows) {
		return n, core.ErrNotFound("News post")
	}
	if err != nil {
		return n, core.ErrInternal(err)
	}
	if publishedOnly {
		soc, err := loadSocial(ctx, db, p.TenantID, v.EmployeeID, []uuid.UUID{id}, 20)
		if err != nil {
			return n, err
		}
		s := soc[id]
		n.ReactionCount, n.Reacted, n.CommentCount, n.Comments = s.Reactions, s.Reacted, s.CommentCount, s.Comments
		if n.Comments == nil {
			n.Comments = []commentOut{}
		}
	} else {
		a, err := audiencesFor(ctx, db, p.TenantID, []uuid.UUID{id}, "news_audience", "post_id")
		if err != nil {
			return n, err
		}
		au := a[id]
		n.Audience = &au
	}
	return n, nil
}

// News handles GET /news (published, addressed to the viewer, filter by category and q).
func News(ctx contractshttp.Context) contractshttp.Response { return listNews(ctx, true) }

// GetNews handles GET /news/{id} (published and addressed to the viewer only).
func GetNews(ctx contractshttp.Context) contractshttp.Response { return getNews(ctx, true) }

// AdminList handles GET /admin/news?status=&q=&category=.
func AdminList(ctx contractshttp.Context) contractshttp.Response { return listNews(ctx, false) }

// AdminGet handles GET /admin/news/{id}.
func AdminGet(ctx contractshttp.Context) contractshttp.Response { return getNews(ctx, false) }

type newsCreateReq struct {
	Title      string    `json:"title" validate:"required,notblank,max=200"`
	Summary    string    `json:"summary" validate:"max=500"`
	Body       string    `json:"body" validate:"max=50000"`
	Status     string    `json:"status" validate:"omitempty,oneof=draft published archived"`
	Pinned     bool      `json:"pinned"`
	CategoryID string    `json:"category_id" validate:"omitempty,uuid"`
	Audience   *Audience `json:"audience"`
	Notify     bool      `json:"notify"`
}

func validCategory(ctx context.Context, db core.DBTX, tenant uuid.UUID, raw string) (*uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, core.ErrValidation(map[string]string{"category_id": "must be a category id"})
	}
	var one int
	if err := db.QueryRowContext(ctx, `SELECT 1 FROM news_categories WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&one); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, core.ErrValidation(map[string]string{"category_id": "category not found"})
		}
		return nil, core.ErrInternal(err)
	}
	return &id, nil
}

// AdminCreate handles POST /admin/news.
func AdminCreate(ctx contractshttp.Context) contractshttp.Response {
	var req newsCreateReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if err := clean.Fields(map[string]string{"title": req.Title, "summary": req.Summary, "body": req.Body}); err != nil {
		return core.Fail(ctx, err)
	}
	if req.Status == "" {
		req.Status = "draft"
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	cat, err := validCategory(ctx, db, p.TenantID, req.CategoryID)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx,
		`INSERT INTO news_posts (tenant_id, title, summary, body, status, pinned, author_id, category_id, read_minutes, published_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9, CASE WHEN $5='published' THEN now() END) RETURNING id`,
		p.TenantID, req.Title, req.Summary, req.Body, req.Status, req.Pinned, p.UserID, cat, readMinutes(req.Body)).Scan(&id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if req.Audience != nil {
		if err := setAudience(ctx, db, p.TenantID, id, "news_audience", "post_id", *req.Audience); err != nil {
			return core.Fail(ctx, err)
		}
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.news.create", ObjectType: "news_post", ObjectID: id.String(), After: map[string]any{"title": req.Title, "status": req.Status}})
	if req.Status == "published" && req.Notify {
		announceNews(ctx, db, p.TenantID, id, req.Title)
	}
	n, err := loadNews(ctx, db, p, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, n)
}

// announceNews notifies the audience of a published post (best effort inside the same transaction).
func announceNews(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, title string) {
	users, err := audienceUsers(ctx, db, tenant, id, "news_audience", "post_id")
	if err != nil {
		return
	}
	_, _ = notify.ToUsers(ctx, users, notify.Message{Kind: "news.published", Title: "News: " + title, Link: "/news/" + id.String()})
}

type newsPatchReq struct {
	Title      *string   `json:"title" validate:"omitempty,notblank,max=200"`
	Summary    *string   `json:"summary" validate:"omitempty,max=500"`
	Body       *string   `json:"body" validate:"omitempty,max=50000"`
	Status     *string   `json:"status" validate:"omitempty,oneof=draft published archived"`
	Pinned     *bool     `json:"pinned"`
	CategoryID *string   `json:"category_id" validate:"omitempty"`
	Audience   *Audience `json:"audience"`
	Notify     bool      `json:"notify"`
}

// AdminPatch handles PATCH /admin/news/{id}. category_id "" clears the category.
func AdminPatch(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "News post")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req newsPatchReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	f := map[string]string{}
	for k, v := range map[string]*string{"title": req.Title, "summary": req.Summary, "body": req.Body} {
		if v != nil {
			f[k] = *v
		}
	}
	if err := clean.Fields(f); err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	setCat := req.CategoryID != nil
	var cat *uuid.UUID
	if setCat {
		if cat, err = validCategory(ctx, db, p.TenantID, *req.CategoryID); err != nil {
			return core.Fail(ctx, err)
		}
	}
	var rm any
	if req.Body != nil {
		rm = readMinutes(*req.Body)
	}
	var prev string
	if err := db.QueryRowContext(ctx, `SELECT status FROM news_posts WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, p.TenantID, id).Scan(&prev); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return core.Fail(ctx, core.ErrNotFound("News post"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := db.ExecContext(ctx,
		`UPDATE news_posts SET title=coalesce($3,title), summary=coalesce($4,summary), body=coalesce($5,body),
		   status=coalesce($6,status), pinned=coalesce($7,pinned),
		   category_id = CASE WHEN $8::boolean THEN $9::uuid ELSE category_id END,
		   read_minutes = coalesce($10::int, read_minutes),
		   published_at = CASE WHEN coalesce($6,status)='published' AND published_at IS NULL THEN now() ELSE published_at END,
		   updated_at=now()
		 WHERE tenant_id=$1 AND id=$2`,
		p.TenantID, id, req.Title, req.Summary, req.Body, req.Status, req.Pinned, setCat, cat, rm); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if req.Audience != nil {
		if err := setAudience(ctx, db, p.TenantID, id, "news_audience", "post_id", *req.Audience); err != nil {
			return core.Fail(ctx, err)
		}
	}
	n, err := loadNews(ctx, db, p, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.news.update", ObjectType: "news_post", ObjectID: id.String(), Before: map[string]any{"status": prev}, After: map[string]any{"title": n.Title, "status": n.Status}})
	if req.Notify && n.Status == "published" && prev != "published" {
		announceNews(ctx, db, p.TenantID, id, n.Title)
	}
	return core.OK(ctx, n)
}

// AdminDelete handles DELETE /admin/news/{id}; reactions, comments and reports of the post go with it.
func AdminDelete(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "News post")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	res, err := db.ExecContext(ctx, `DELETE FROM news_posts WHERE tenant_id=$1 AND id=$2`, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrNotFound("News post"))
	}
	for _, q := range []string{
		`DELETE FROM feed_reactions WHERE tenant_id=$1 AND target_type='news' AND target_id=$2`,
		`DELETE FROM feed_comments WHERE tenant_id=$1 AND target_type='news' AND target_id=$2`,
	} {
		if _, err := db.ExecContext(ctx, q, p.TenantID, id); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.news.delete", ObjectType: "news_post", ObjectID: id.String()})
	return core.NoContent(ctx)
}

// ---------- categories ----------

type categoryOut struct {
	ID       uuid.UUID `json:"id"`
	Key      string    `json:"key"`
	Name     string    `json:"name"`
	Position int       `json:"position"`
	Posts    int       `json:"posts"`
}

func listCategories(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT c.id, c.key, c.name, c.position,
		(SELECT count(*) FROM news_posts n WHERE n.tenant_id=c.tenant_id AND n.category_id=c.id AND n.status='published')
		FROM news_categories c WHERE c.tenant_id=$1 ORDER BY c.position, lower(c.name)`, p.TenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []categoryOut{}
	for rows.Next() {
		var c categoryOut
		if err := rows.Scan(&c.ID, &c.Key, &c.Name, &c.Position, &c.Posts); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}

// Categories handles GET /news/categories and GET /admin/news/categories.
func Categories(ctx contractshttp.Context) contractshttp.Response { return listCategories(ctx) }

type categoryReq struct {
	Key      string `json:"key" validate:"omitempty,max=40"`
	Name     string `json:"name" validate:"required,notblank,max=60"`
	Position *int   `json:"position" validate:"omitempty,min=0,max=1000"`
}

func slugify(s string) string {
	var sb strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			sb.WriteRune(r)
			dash = false
		default:
			if !dash && sb.Len() > 0 {
				sb.WriteByte('-')
				dash = true
			}
		}
	}
	out := strings.Trim(sb.String(), "-")
	if len(out) > 40 {
		out = strings.Trim(out[:40], "-")
	}
	return out
}

// AdminCategoryCreate handles POST /admin/news/categories.
func AdminCategoryCreate(ctx contractshttp.Context) contractshttp.Response {
	var req categoryReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if err := clean.Fields(map[string]string{"name": req.Name, "key": req.Key}); err != nil {
		return core.Fail(ctx, err)
	}
	key := req.Key
	if key == "" {
		key = slugify(req.Name)
	}
	if key == "" || slugify(key) != key {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"key": "must be lowercase letters, digits and dashes"}))
	}
	pos := 0
	if req.Position != nil {
		pos = *req.Position
	}
	p := core.PrincipalFrom(ctx)
	var c categoryOut
	err := core.DBFor(ctx).QueryRowContext(ctx, `INSERT INTO news_categories (tenant_id, key, name, position) VALUES ($1,$2,$3,$4) RETURNING id, key, name, position`,
		p.TenantID, key, strings.TrimSpace(req.Name), pos).Scan(&c.ID, &c.Key, &c.Name, &c.Position)
	if err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("A category with this name or key already exists"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.news_category.create", ObjectType: "news_category", ObjectID: c.ID.String(), After: map[string]any{"name": c.Name}})
	return core.Created(ctx, c)
}

type categoryPatch struct {
	Name     *string `json:"name" validate:"omitempty,notblank,max=60"`
	Position *int    `json:"position" validate:"omitempty,min=0,max=1000"`
}

// AdminCategoryPatch handles PATCH /admin/news/categories/{id}.
func AdminCategoryPatch(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Category")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req categoryPatch
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if req.Name != nil {
		if err := clean.Fields(map[string]string{"name": *req.Name}); err != nil {
			return core.Fail(ctx, err)
		}
	}
	p := core.PrincipalFrom(ctx)
	var c categoryOut
	err = core.DBFor(ctx).QueryRowContext(ctx, `UPDATE news_categories SET name=coalesce($3,name), position=coalesce($4,position) WHERE tenant_id=$1 AND id=$2 RETURNING id, key, name, position`,
		p.TenantID, id, req.Name, req.Position).Scan(&c.ID, &c.Key, &c.Name, &c.Position)
	if errors.Is(err, sql.ErrNoRows) {
		return core.Fail(ctx, core.ErrNotFound("Category"))
	}
	if err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("A category with this name already exists"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.news_category.update", ObjectType: "news_category", ObjectID: id.String(), After: map[string]any{"name": c.Name}})
	return core.OK(ctx, c)
}

// AdminCategoryDelete handles DELETE /admin/news/categories/{id}; posts keep existing, uncategorised.
func AdminCategoryDelete(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Category")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	res, err := core.DBFor(ctx).ExecContext(ctx, `DELETE FROM news_categories WHERE tenant_id=$1 AND id=$2`, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrNotFound("Category"))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.news_category.delete", ObjectType: "news_category", ObjectID: id.String()})
	return core.NoContent(ctx)
}

var _ = http.StatusOK
