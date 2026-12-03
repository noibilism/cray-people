package content

import (
	"context"
	"strconv"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/content/clean"
	"crayhr/app/lib/content/notify"
	"crayhr/app/lib/content/sqlb"
)

type commentOut struct {
	ID         uuid.UUID `json:"id"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
	Author     authorOut `json:"author"`
	AuthorName string    `json:"author_name"`
	Mine       bool      `json:"mine"`
}

// social holds the reaction and comment aggregates of one feed item.
type social struct {
	Reactions    int
	Reacted      bool
	CommentCount int
	Comments     []commentOut
}

// loadSocial reads reactions and comments for many items in at most three queries (no N+1).
// commentLimit 0 skips the comment bodies (counts only).
func loadSocial(ctx context.Context, db core.DBTX, tenant uuid.UUID, me *uuid.UUID, ids []uuid.UUID, commentLimit int) (map[uuid.UUID]*social, error) {
	out := make(map[uuid.UUID]*social, len(ids))
	for _, id := range ids {
		out[id] = &social{}
	}
	if len(ids) == 0 {
		return out, nil
	}
	arr := uuidArrayLit(ids)
	rows, err := db.QueryContext(ctx, `SELECT target_id, count(*), coalesce(bool_or(employee_id = $3::uuid), false) FROM feed_reactions
		WHERE tenant_id=$1 AND target_id = ANY($2::uuid[]) GROUP BY target_id`, tenant, arr, me)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		var n int
		var mine bool
		if err := rows.Scan(&id, &n, &mine); err != nil {
			rows.Close()
			return nil, core.ErrInternal(err)
		}
		if s := out[id]; s != nil {
			s.Reactions, s.Reacted = n, mine
		}
	}
	rows.Close()
	rows, err = db.QueryContext(ctx, `SELECT target_id, count(*) FROM feed_comments WHERE tenant_id=$1 AND target_id = ANY($2::uuid[]) AND status='published' GROUP BY target_id`, tenant, arr)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			rows.Close()
			return nil, core.ErrInternal(err)
		}
		if s := out[id]; s != nil {
			s.CommentCount = n
		}
	}
	rows.Close()
	if commentLimit > 0 {
		rows, err = db.QueryContext(ctx, `SELECT x.target_id, x.id, x.body, x.created_at, x.author_employee_id, x.name, x.job_title FROM (
			SELECT c.target_id, c.id, c.body, c.created_at, c.author_employee_id, e.first_name || ' ' || e.last_name AS name, e.job_title,
			  row_number() OVER (PARTITION BY c.target_id ORDER BY c.created_at DESC, c.id DESC) AS rn
			FROM feed_comments c JOIN employees e ON e.tenant_id=c.tenant_id AND e.id=c.author_employee_id
			WHERE c.tenant_id=$1 AND c.target_id = ANY($2::uuid[]) AND c.status='published') x
			WHERE x.rn <= $3 ORDER BY x.target_id, x.created_at ASC, x.id ASC`, tenant, arr, commentLimit)
		if err != nil {
			return nil, core.ErrInternal(err)
		}
		for rows.Next() {
			var tid uuid.UUID
			var c commentOut
			var aid uuid.UUID
			var title string
			if err := rows.Scan(&tid, &c.ID, &c.Body, &c.CreatedAt, &aid, &c.Author.Name, &title); err != nil {
				rows.Close()
				return nil, core.ErrInternal(err)
			}
			c.Author.ID, c.Author.Title, c.AuthorName = &aid, &title, c.Author.Name
			c.Mine = me != nil && *me == aid
			if s := out[tid]; s != nil {
				s.Comments = append(s.Comments, c)
			}
		}
		rows.Close()
	}
	return out, nil
}

type pollOption struct {
	ID    uuid.UUID `json:"id"`
	Label string    `json:"label"`
	Votes int       `json:"votes"`
}

type pollOut struct {
	Options    []pollOption `json:"options"`
	TotalVotes int          `json:"total_votes"`
	ClosesAt   *time.Time   `json:"closes_at"`
	Closed     bool         `json:"closed"`
	MyVote     *uuid.UUID   `json:"my_vote"`
}

// loadPolls reads options, tallies and the viewer's vote for the given poll posts in two queries.
func loadPolls(ctx context.Context, db core.DBTX, tenant uuid.UUID, me *uuid.UUID, ids []uuid.UUID, closes map[uuid.UUID]*time.Time) (map[uuid.UUID]*pollOut, error) {
	out := map[uuid.UUID]*pollOut{}
	if len(ids) == 0 {
		return out, nil
	}
	arr := uuidArrayLit(ids)
	rows, err := db.QueryContext(ctx, `SELECT o.post_id, o.id, o.label, count(v.employee_id) FROM feed_poll_options o
		LEFT JOIN feed_poll_votes v ON v.tenant_id=o.tenant_id AND v.option_id=o.id
		WHERE o.tenant_id=$1 AND o.post_id = ANY($2::uuid[]) GROUP BY o.post_id, o.id, o.label, o.position ORDER BY o.post_id, o.position`, tenant, arr)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	now := time.Now()
	for rows.Next() {
		var pid uuid.UUID
		var o pollOption
		if err := rows.Scan(&pid, &o.ID, &o.Label, &o.Votes); err != nil {
			rows.Close()
			return nil, core.ErrInternal(err)
		}
		po := out[pid]
		if po == nil {
			po = &pollOut{Options: []pollOption{}, ClosesAt: closes[pid]}
			po.Closed = po.ClosesAt != nil && now.After(*po.ClosesAt)
			out[pid] = po
		}
		po.Options = append(po.Options, o)
		po.TotalVotes += o.Votes
	}
	rows.Close()
	if me != nil {
		rows, err = db.QueryContext(ctx, `SELECT post_id, option_id FROM feed_poll_votes WHERE tenant_id=$1 AND employee_id=$2 AND post_id = ANY($3::uuid[])`, tenant, *me, arr)
		if err != nil {
			return nil, core.ErrInternal(err)
		}
		for rows.Next() {
			var pid, oid uuid.UUID
			if err := rows.Scan(&pid, &oid); err != nil {
				rows.Close()
				return nil, core.ErrInternal(err)
			}
			if po := out[pid]; po != nil {
				po.MyVote = &oid
			}
		}
		rows.Close()
	}
	return out, nil
}

// FeedItem is one entry of the home feed: a news post or a colleague post.
type FeedItem struct {
	ID            uuid.UUID    `json:"id"`
	Kind          string       `json:"kind"`
	Title         string       `json:"title,omitempty"`
	Summary       string       `json:"summary,omitempty"`
	Body          string       `json:"body,omitempty"`
	Category      *string      `json:"category,omitempty"`
	Pinned        bool         `json:"pinned"`
	Author        *authorOut   `json:"author"`
	AuthorName    string       `json:"author_name,omitempty"`
	To            *authorOut   `json:"to,omitempty"`
	PublishedAt   time.Time    `json:"published_at"`
	CreatedAt     time.Time    `json:"created_at"`
	NewsID        *uuid.UUID   `json:"news_id,omitempty"`
	ReadMinutes   *int         `json:"read_minutes,omitempty"`
	ReactionCount int          `json:"reaction_count"`
	Reacted       bool         `json:"reacted"`
	CommentCount  int          `json:"comment_count"`
	Comments      []commentOut `json:"comments"`
	Poll          *pollOut     `json:"poll,omitempty"`
	Mine          bool         `json:"mine"`
	closes        *time.Time
}

var feedKinds = []string{"all", "news", "post", "kudos", "question", "poll"}

// Feed handles GET /feed?kind=&limit=&cursor=: news and colleague posts, pinned first then newest.
func Feed(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	kind := ctx.Request().Query("kind", "all")
	ok := false
	for _, k := range feedKinds {
		ok = ok || k == kind
	}
	if !ok {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"kind": "must be one of " + "all, news, post, kudos, question, poll"}))
	}
	db := core.DBFor(ctx)
	v, err := loadViewer(ctx, db, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	b := sqlb.New(p.TenantID)
	if kind == "news" || kind == "all" {
		b = sqlb.New(p.TenantID, v.EntityID, v.DepartmentID) // $2 and $3 are only bound when the news branch uses them
	}
	newsBranch := `SELECT 'news' AS item_type, n.id, n.pinned, coalesce(n.published_at, n.created_at) AS ts FROM news_posts n
		WHERE n.tenant_id=$1 AND n.status='published' AND ` + audienceSQL("news_audience", "post_id", "n", "$2", "$3")
	postBranch := `SELECT 'post' AS item_type, f.id, f.pinned, f.created_at AS ts FROM feed_posts f WHERE f.tenant_id=$1 AND f.status='published'`
	var branches string
	switch kind {
	case "news":
		branches = newsBranch
	case "all":
		branches = newsBranch + ` UNION ALL ` + postBranch
	default:
		branches = postBranch + ` AND f.kind=` + b.Ph(kind)
	}
	q := `SELECT item_type, id, pinned, ts FROM (` + branches + `) f`
	if len(pq.Cursor) == 3 {
		pin, e0 := strconv.ParseBool(pq.Cursor[0])
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[1])
		id, e2 := uuid.Parse(pq.Cursor[2])
		if e0 != nil || e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		q += ` WHERE (pinned, ts, id) < (` + b.Ph(pin) + `,` + b.Ph(ts) + `,` + b.Ph(id) + `)`
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	q += ` ORDER BY pinned DESC, ts DESC, id DESC LIMIT ` + b.Ph(pq.Limit+1)
	rows, err := db.QueryContext(ctx, q, b.Args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	type key struct {
		typ    string
		id     uuid.UUID
		pinned bool
		ts     time.Time
	}
	var keys []key
	for rows.Next() {
		var k key
		if err := rows.Scan(&k.typ, &k.id, &k.pinned, &k.ts); err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return core.Fail(ctx, core.ErrInternal(err))
	}
	rows.Close()
	info := core.PageInfo{Limit: pq.Limit}
	if len(keys) > pq.Limit {
		keys = keys[:pq.Limit]
		last := keys[len(keys)-1]
		info.NextCursor = core.EncodeCursor(strconv.FormatBool(last.pinned), last.ts.UTC().Format(time.RFC3339Nano), last.id.String())
	}
	var newsIDs, postIDs, all []uuid.UUID
	for _, k := range keys {
		all = append(all, k.id)
		if k.typ == "news" {
			newsIDs = append(newsIDs, k.id)
		} else {
			postIDs = append(postIDs, k.id)
		}
	}
	items := map[uuid.UUID]*FeedItem{}
	if len(newsIDs) > 0 {
		rows, err := db.QueryContext(ctx, `SELECT `+newsCols+newsFrom+` WHERE n.tenant_id=$1 AND n.id = ANY($2::uuid[])`, p.TenantID, uuidArrayLit(newsIDs))
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		for rows.Next() {
			n, err := scanNews(rows, false)
			if err != nil {
				rows.Close()
				return core.Fail(ctx, core.ErrInternal(err))
			}
			rm := n.ReadMinutes
			nid := n.ID
			pub := n.CreatedAt
			if n.PublishedAt != nil {
				pub = *n.PublishedAt
			}
			items[n.ID] = &FeedItem{ID: n.ID, Kind: "news", Title: n.Title, Summary: n.Summary, Category: n.Category, Pinned: n.Pinned, Author: n.Author,
				PublishedAt: pub, CreatedAt: n.CreatedAt, NewsID: &nid, ReadMinutes: &rm, Comments: []commentOut{}}
			if n.Author != nil {
				items[n.ID].AuthorName = n.Author.Name
			}
		}
		rows.Close()
	}
	if len(postIDs) > 0 {
		rows, err := db.QueryContext(ctx, `SELECT f.id, f.kind, f.body, f.pinned, f.created_at, f.poll_closes_at, f.author_employee_id, a.first_name || ' ' || a.last_name, a.job_title,
			f.to_employee_id, t.first_name || ' ' || t.last_name, t.job_title
			FROM feed_posts f JOIN employees a ON a.tenant_id=f.tenant_id AND a.id=f.author_employee_id
			LEFT JOIN employees t ON t.tenant_id=f.tenant_id AND t.id=f.to_employee_id
			WHERE f.tenant_id=$1 AND f.id = ANY($2::uuid[])`, p.TenantID, uuidArrayLit(postIDs))
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		for rows.Next() {
			var it FeedItem
			var aid uuid.UUID
			var an, at string
			var toID *uuid.UUID
			var tn, tt *string
			if err := rows.Scan(&it.ID, &it.Kind, &it.Body, &it.Pinned, &it.CreatedAt, &it.closes, &aid, &an, &at, &toID, &tn, &tt); err != nil {
				rows.Close()
				return core.Fail(ctx, core.ErrInternal(err))
			}
			it.PublishedAt = it.CreatedAt
			it.Author = &authorOut{ID: &aid, Name: an, Title: &at}
			it.AuthorName = an
			it.Mine = v.EmployeeID != nil && *v.EmployeeID == aid
			it.Comments = []commentOut{}
			if toID != nil && tn != nil {
				it.To = &authorOut{ID: toID, Name: *tn, Title: tt}
			}
			items[it.ID] = &it
		}
		rows.Close()
	}
	soc, err := loadSocial(ctx, db, p.TenantID, v.EmployeeID, all, 3)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var pollIDs []uuid.UUID
	closes := map[uuid.UUID]*time.Time{}
	for id, it := range items {
		if it.Kind == "poll" {
			pollIDs = append(pollIDs, id)
			closes[id] = it.closes
		}
	}
	polls, err := loadPolls(ctx, db, p.TenantID, v.EmployeeID, pollIDs, closes)
	if err != nil {
		return core.Fail(ctx, err)
	}
	out := make([]*FeedItem, 0, len(keys))
	for _, k := range keys {
		it := items[k.id]
		if it == nil {
			continue
		}
		if s := soc[k.id]; s != nil {
			it.ReactionCount, it.Reacted, it.CommentCount = s.Reactions, s.Reacted, s.CommentCount
			if s.Comments != nil {
				it.Comments = s.Comments
			}
		}
		it.Poll = polls[k.id]
		out = append(out, it)
	}
	body := map[string]any{"data": out, "page": info, "meta": map[string]any{"can_post": v.EmployeeID != nil}}
	return core.JSON(ctx, 200, body)
}

type postReq struct {
	Kind         string   `json:"kind" validate:"required,oneof=post update kudos question poll"`
	Body         string   `json:"body" validate:"required,notblank,max=2000"`
	ToEmployeeID string   `json:"to_employee_id" validate:"omitempty,uuid"`
	Options      []string `json:"options" validate:"max=6,dive,notblank,max=100"`
	ClosesAt     string   `json:"closes_at" validate:"max=40"`
}

// CreatePost handles POST /feed/posts (an update, kudos, question or poll by the signed-in employee).
func CreatePost(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	var req postReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	f := map[string]string{"body": req.Body}
	for i, o := range req.Options {
		f["options."+strconv.Itoa(i)] = o
	}
	if err := clean.Fields(f); err != nil {
		return core.Fail(ctx, err)
	}
	if req.Kind == "update" {
		req.Kind = "post"
	}
	fe := map[string]string{}
	if req.Kind == "poll" {
		if len(req.Options) < 2 {
			fe["options"] = "a poll needs at least two options"
		}
		seen := map[string]bool{}
		for _, o := range req.Options {
			if seen[o] {
				fe["options"] = "options must be different"
			}
			seen[o] = true
		}
	} else if len(req.Options) > 0 {
		fe["options"] = "only polls take options"
	}
	var closes *time.Time
	if req.ClosesAt != "" {
		t, err := time.Parse(time.RFC3339, req.ClosesAt)
		if err != nil || req.Kind != "poll" || !t.After(time.Now()) || t.After(time.Now().AddDate(0, 3, 0)) {
			fe["closes_at"] = "must be an RFC3339 time in the future (within 3 months) and only for polls"
		}
		closes = &t
	}
	var to *uuid.UUID
	if req.ToEmployeeID != "" {
		id, _ := uuid.Parse(req.ToEmployeeID)
		if req.Kind != "kudos" {
			fe["to_employee_id"] = "only kudos can be addressed to a colleague"
		}
		to = &id
	}
	if len(fe) > 0 {
		return core.Fail(ctx, core.ErrValidation(fe))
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
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO feed_posts (tenant_id, author_employee_id, kind, body, to_employee_id, poll_closes_at) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		p.TenantID, emp, req.Kind, req.Body, to, closes).Scan(&id)
	if err != nil {
		if core.IsFKViolation(err) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"to_employee_id": "colleague not found"}))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for i, o := range req.Options {
		if _, err := db.ExecContext(ctx, `INSERT INTO feed_poll_options (tenant_id, post_id, label, position) VALUES ($1,$2,$3,$4)`, p.TenantID, id, o, i); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	if to != nil && *to != emp {
		_, _ = notify.ToEmployees(ctx, db, p.TenantID, []uuid.UUID{*to}, notify.Message{Kind: "feed.kudos", Title: p.Name + " sent you kudos", Body: truncate(req.Body, 200), Link: "/"})
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "content.feed.post", ObjectType: "feed_post", ObjectID: id.String(), After: map[string]any{"kind": req.Kind}})
	return core.Created(ctx, map[string]any{"id": id, "kind": req.Kind, "body": req.Body, "published_at": time.Now().UTC(), "author": map[string]any{"name": p.Name},
		"reaction_count": 0, "reacted": false, "comment_count": 0, "comments": []any{}})
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
