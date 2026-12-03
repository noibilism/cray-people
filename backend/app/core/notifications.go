package core

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"
)

// Notify creates an in-app notification for a user of the current tenant.
func Notify(ctx context.Context, userID uuid.UUID, kind, title, body, link string) error {
	return notifyTx(ctx, DBFor(ctx), TenantID(ctx), userID, kind, title, body, link)
}

func notifyTx(ctx context.Context, db DBTX, tenant, user uuid.UUID, kind, title, body, link string) error {
	var l any
	if link != "" {
		l = link
	}
	_, err := db.ExecContext(ctx, `INSERT INTO notifications (tenant_id, user_id, kind, title, body, link) VALUES ($1,$2,$3,$4,$5,$6)`,
		tenant, user, truncate(kind, 60), truncate(title, 200), truncate(body, 2000), l)
	return err
}

type notificationOut struct {
	ID        uuid.UUID       `json:"id"`
	Kind      string          `json:"kind"`
	Title     string          `json:"title"`
	Body      string          `json:"body"`
	Link      *string         `json:"link,omitempty"`
	Data      json.RawMessage `json:"data"`
	ReadAt    *time.Time      `json:"read_at"`
	CreatedAt time.Time       `json:"created_at"`
}

// ListNotifications handles GET /me/notifications?unread=true&limit=&cursor=.
func ListNotifications(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	pq, err := ParsePage(ctx)
	if err != nil {
		return Fail(ctx, err)
	}
	args := []any{p.TenantID, p.UserID}
	q := `SELECT id, kind, title, body, link, data, read_at, created_at FROM notifications WHERE tenant_id=$1 AND user_id=$2`
	if ctx.Request().Query("unread") == "true" {
		q += ` AND read_at IS NULL`
	}
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return Fail(ctx, ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		args = append(args, ts, id)
		q += ` AND (created_at, id) < ($3, $4)`
	} else if len(pq.Cursor) != 0 {
		return Fail(ctx, ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	args = append(args, pq.Limit+1)
	q += ` ORDER BY created_at DESC, id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := DBFor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	defer rows.Close()
	out := []notificationOut{}
	for rows.Next() {
		var n notificationOut
		var data []byte
		if err := rows.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.Link, &data, &n.ReadAt, &n.CreatedAt); err != nil {
			return Fail(ctx, ErrInternal(err))
		}
		n.Data = rawJSON(data)
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	info := PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	var unread int64
	_ = DBFor(ctx).QueryRowContext(ctx, `SELECT count(*) FROM notifications WHERE tenant_id=$1 AND user_id=$2 AND read_at IS NULL`, p.TenantID, p.UserID).Scan(&unread)
	return JSON(ctx, 200, map[string]any{"data": out, "page": info, "unread": unread})
}

// MarkNotificationRead handles POST /me/notifications/{id}/read.
func MarkNotificationRead(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	id, err := uuid.Parse(ctx.Request().Route("id"))
	if err != nil {
		return Fail(ctx, ErrNotFound("Notification"))
	}
	res, err := DBFor(ctx).ExecContext(ctx, `UPDATE notifications SET read_at = coalesce(read_at, now()) WHERE id=$1 AND tenant_id=$2 AND user_id=$3`, id, p.TenantID, p.UserID)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Fail(ctx, ErrNotFound("Notification"))
	}
	return NoContent(ctx)
}

// MarkAllNotificationsRead handles POST /me/notifications/read-all.
func MarkAllNotificationsRead(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	if _, err := DBFor(ctx).ExecContext(ctx, `UPDATE notifications SET read_at=now() WHERE tenant_id=$1 AND user_id=$2 AND read_at IS NULL`, p.TenantID, p.UserID); err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	return NoContent(ctx)
}
