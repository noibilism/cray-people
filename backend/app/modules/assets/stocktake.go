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

// StocktakeOut is a stocktake session with live counters.
type StocktakeOut struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	EntityID    *uuid.UUID `json:"entity_id"`
	Location    string     `json:"location"`
	DueDate     *string    `json:"due_date"`
	StartedAt   time.Time  `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at"`
	Expected    int        `json:"expected"`
	Counted     int        `json:"counted"`
	Missing     int        `json:"missing"`
	Unexpected  int        `json:"unexpected"`
	Variance    int        `json:"variance"`
}

// live counters are computed from the items for running sessions and frozen on completion.
const stocktakeSelect = `SELECT s.id, s.name, s.status, s.entity_id, s.location, to_char(s.due_date,'YYYY-MM-DD'), s.started_at, s.completed_at,
	CASE WHEN s.status='in_progress' THEN coalesce(c.expected,0) ELSE s.expected_count END,
	CASE WHEN s.status='in_progress' THEN coalesce(c.counted,0) ELSE s.counted_count END,
	CASE WHEN s.status='in_progress' THEN coalesce(c.missing,0) ELSE s.missing_count END,
	CASE WHEN s.status='in_progress' THEN coalesce(c.unexpected,0) ELSE s.unexpected_count END
	FROM stocktakes s
	LEFT JOIN LATERAL (SELECT count(*) FILTER (WHERE i.expected) AS expected, count(*) FILTER (WHERE i.expected AND i.scanned) AS counted,
		count(*) FILTER (WHERE i.expected AND NOT i.scanned) AS missing, count(*) FILTER (WHERE NOT i.expected) AS unexpected
		FROM stocktake_items i WHERE i.tenant_id=s.tenant_id AND i.stocktake_id=s.id) c ON s.status='in_progress'`

func scanStocktake(r rowScanner) (StocktakeOut, error) {
	var s StocktakeOut
	err := r.Scan(&s.ID, &s.Name, &s.Status, &s.EntityID, &s.Location, &s.DueDate, &s.StartedAt, &s.CompletedAt, &s.Expected, &s.Counted, &s.Missing, &s.Unexpected)
	s.Variance = s.Missing + s.Unexpected
	return s, err
}

// stocktakeScope limits sessions to the caller's entities: a whole-tenant session needs a group grant.
func stocktakeScopeSQL(sc core.Scope, arg int) (string, []any) {
	if sc.Kind == core.ScopeGroup {
		return "TRUE", nil
	}
	w, a := sc.SQL("", "s.entity_id", arg)
	return w, a
}

// AdminStocktakes handles GET /admin/assets/stocktakes.
func AdminStocktakes(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	w, a := stocktakeScopeSQL(sc, 2)
	b := sqlb.New(append([]any{p.TenantID}, a...)...)
	b.Raw(w)
	if st := ctx.Request().Query("status"); st != "" {
		if st != "in_progress" && st != "completed" && st != "cancelled" {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "is not a valid status"}))
		}
		b.And(`s.status = ?`, st)
	}
	info := core.PageInfo{Limit: pq.Limit}
	q := stocktakeSelect + ` WHERE s.tenant_id=$1` + b.Where()
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		q += ` AND (s.started_at, s.id) < (` + b.Ph(ts) + `,` + b.Ph(id) + `)`
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	q += ` ORDER BY s.started_at DESC, s.id DESC LIMIT ` + b.Ph(pq.Limit+1)
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, b.Args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []StocktakeOut{}
	for rows.Next() {
		s, err := scanStocktake(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.StartedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

func getStocktake(ctx context.Context, db core.DBTX, tenant uuid.UUID, sc core.Scope, id uuid.UUID, lock bool) (StocktakeOut, error) {
	w, a := stocktakeScopeSQL(sc, 3)
	q := stocktakeSelect + ` WHERE s.tenant_id=$1 AND s.id=$2 AND ` + w
	if lock {
		q += ` FOR UPDATE OF s`
	}
	s, err := scanStocktake(db.QueryRowContext(ctx, q, append([]any{tenant, id}, a...)...))
	if errors.Is(err, sql.ErrNoRows) {
		return s, core.ErrNotFound("Stocktake")
	}
	if err != nil {
		return s, core.ErrInternal(err)
	}
	return s, nil
}

type startStocktakeReq struct {
	Name     string `json:"name" validate:"max=120"`
	Location string `json:"location" validate:"max=100"`
	EntityID string `json:"entity_id" validate:"omitempty,uuid"`
	DueDate  string `json:"due_date" validate:"max=10"`
}

// AdminStocktakeStart handles POST /admin/assets/stocktakes. It snapshots the expected devices.
func AdminStocktakeStart(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req startStocktakeReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Stocktake " + time.Now().UTC().Format("2006-01-02")
	}
	due, err := parseDate("due_date", req.DueDate)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var entity *uuid.UUID
	if req.EntityID != "" {
		id, _ := uuid.Parse(req.EntityID)
		if !sc.Allows(uuid.Nil, &id, false) {
			return core.Fail(ctx, core.ErrForbidden("You cannot run a stocktake for this entity"))
		}
		entity = &id
	} else if sc.Kind != core.ScopeGroup {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"entity_id": "is required for an entity scoped administrator"}))
	}
	db := core.DBFor(ctx)
	// starting is idempotent per scope: a running session is returned instead of creating a second one
	var running uuid.UUID
	rerr := db.QueryRowContext(ctx, `SELECT id FROM stocktakes WHERE tenant_id=$1 AND status='in_progress'
		AND coalesce(entity_id,'00000000-0000-0000-0000-000000000000'::uuid)=coalesce($2::uuid,'00000000-0000-0000-0000-000000000000'::uuid)`, p.TenantID, entity).Scan(&running)
	if rerr == nil {
		s, err := getStocktake(ctx, db, p.TenantID, sc, running, false)
		if err != nil {
			return core.Fail(ctx, err)
		}
		return core.JSON(ctx, 200, map[string]any{"data": s, "already_running": true})
	} else if !errors.Is(rerr, sql.ErrNoRows) {
		return core.Fail(ctx, core.ErrInternal(rerr))
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO stocktakes (tenant_id, entity_id, name, location, due_date, started_by) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		p.TenantID, entity, name, strings.TrimSpace(req.Location), due, p.UserID).Scan(&id)
	if err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("A stocktake is already in progress for this scope"))
		}
		if core.IsFKViolation(err) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"entity_id": "entity not found"}))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	res, err := db.ExecContext(ctx, `INSERT INTO stocktake_items (tenant_id, stocktake_id, asset_id, asset_tag, expected)
		SELECT a.tenant_id, $2, a.id, a.asset_tag, true FROM assets a
		WHERE a.tenant_id=$1 AND a.status IN ('in_stock','assigned','repair')
		  AND ($3::uuid IS NULL OR a.entity_id=$3::uuid) AND ($4::text = '' OR lower(a.location)=lower($4::text))`,
		p.TenantID, id, entity, strings.TrimSpace(req.Location))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"entity_id": "no devices are in scope for this stocktake"}))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "assets.stocktake.start", ObjectType: "stocktake", ObjectID: id.String(), EntityID: entity, After: map[string]any{"name": name}})
	s, err := getStocktake(ctx, db, p.TenantID, sc, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, s)
}

// ItemOut is one expected or unexpected device of a stocktake.
type ItemOut struct {
	AssetID   *uuid.UUID `json:"asset_id"`
	AssetTag  string     `json:"asset_tag"`
	Type      *string    `json:"type"`
	Model     *string    `json:"model"`
	Status    *string    `json:"status"`
	Assignee  *string    `json:"assignee_name"`
	Expected  bool       `json:"expected"`
	Scanned   bool       `json:"scanned"`
	ScannedAt *time.Time `json:"scanned_at"`
}

func listItems(ctx context.Context, db core.DBTX, tenant, stocktake uuid.UUID, view string, limit int) ([]ItemOut, error) {
	cond := ""
	switch view {
	case "missing":
		cond = ` AND i.expected AND NOT i.scanned`
	case "unexpected":
		cond = ` AND NOT i.expected`
	case "scanned":
		cond = ` AND i.scanned`
	case "all", "":
	default:
		return nil, core.ErrValidation(map[string]string{"view": "must be all, missing, unexpected or scanned"})
	}
	rows, err := db.QueryContext(ctx, `SELECT i.asset_id, i.asset_tag, a.type, a.model, a.status, e.first_name || ' ' || e.last_name, i.expected, i.scanned, i.scanned_at
		FROM stocktake_items i LEFT JOIN assets a ON a.tenant_id=i.tenant_id AND a.id=i.asset_id
		LEFT JOIN employees e ON e.tenant_id=a.tenant_id AND e.id=a.assigned_employee_id
		WHERE i.tenant_id=$1 AND i.stocktake_id=$2`+cond+` ORDER BY i.asset_tag LIMIT $3`, tenant, stocktake, limit)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	out := []ItemOut{}
	for rows.Next() {
		var it ItemOut
		if err := rows.Scan(&it.AssetID, &it.AssetTag, &it.Type, &it.Model, &it.Status, &it.Assignee, &it.Expected, &it.Scanned, &it.ScannedAt); err != nil {
			return nil, core.ErrInternal(err)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// AdminStocktakeGet handles GET /admin/assets/stocktakes/{id}: summary plus the variance lists.
func AdminStocktakeGet(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := routeID(ctx, "Stocktake")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	s, err := getStocktake(ctx, db, p.TenantID, sc, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	missing, err := listItems(ctx, db, p.TenantID, id, "missing", 200)
	if err != nil {
		return core.Fail(ctx, err)
	}
	unexpected, err := listItems(ctx, db, p.TenantID, id, "unexpected", 200)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, map[string]any{"stocktake": s, "id": s.ID, "name": s.Name, "status": s.Status, "location": s.Location, "started_at": s.StartedAt,
		"counted": s.Counted, "expected": s.Expected, "missing": s.Missing, "unexpected": s.Unexpected, "variance": s.Variance,
		"missing_items": missing, "unexpected_items": unexpected})
}

// AdminStocktakeItems handles GET /admin/assets/stocktakes/{id}/items?view=.
func AdminStocktakeItems(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := routeID(ctx, "Stocktake")
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	if _, err := getStocktake(ctx, db, p.TenantID, sc, id, false); err != nil {
		return core.Fail(ctx, err)
	}
	items, err := listItems(ctx, db, p.TenantID, id, ctx.Request().Query("view"), pq.Limit)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.PageReply(ctx, items, core.PageInfo{Limit: pq.Limit})
}

type scanReq struct {
	AssetTag string `json:"asset_tag" validate:"required,notblank,max=40"`
}

// ScanResult is the outcome of one scan.
type ScanResult struct {
	Tag        string     `json:"asset_tag"`
	Result     string     `json:"result"` // matched | duplicate | unexpected | unknown
	AssetID    *uuid.UUID `json:"asset_id"`
	Counted    int        `json:"counted"`
	Expected   int        `json:"expected"`
	Missing    int        `json:"missing"`
	Unexpected int        `json:"unexpected"`
}

// AdminStocktakeScan handles POST /admin/assets/stocktakes/{id}/scan.
func AdminStocktakeScan(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := routeID(ctx, "Stocktake")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req scanReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	tag := strings.TrimSpace(req.AssetTag)
	db := core.DBFor(ctx)
	s, err := getStocktake(ctx, db, p.TenantID, sc, id, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if s.Status != "in_progress" {
		return core.Fail(ctx, core.ErrConflict("This stocktake is "+strings.ReplaceAll(s.Status, "_", " ")))
	}
	res := ScanResult{Tag: tag}
	var itemID uuid.UUID
	var assetID *uuid.UUID
	var expected, scanned bool
	err = db.QueryRowContext(ctx, `SELECT id, asset_id, expected, scanned FROM stocktake_items WHERE tenant_id=$1 AND stocktake_id=$2 AND lower(asset_tag)=lower($3) FOR UPDATE`,
		p.TenantID, id, tag).Scan(&itemID, &assetID, &expected, &scanned)
	switch {
	case err == nil && scanned:
		res.Result, res.AssetID = "duplicate", assetID
	case err == nil:
		if _, err := db.ExecContext(ctx, `UPDATE stocktake_items SET scanned=true, scanned_at=now(), scanned_by=$3 WHERE tenant_id=$1 AND id=$2`, p.TenantID, itemID, p.UserID); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		res.Result, res.AssetID = "matched", assetID
	case errors.Is(err, sql.ErrNoRows):
		// not in the expected list: a known device elsewhere in the register, or a tag we never saw
		var aid uuid.UUID
		var canon string
		aw, aa := sc.SQL("", "entity_id", 3)
		e2 := db.QueryRowContext(ctx, `SELECT id, asset_tag FROM assets WHERE tenant_id=$1 AND lower(asset_tag)=lower($2) AND `+aw, append([]any{p.TenantID, tag}, aa...)...).Scan(&aid, &canon)
		var aptr *uuid.UUID
		itemTag := tag
		res.Result = "unknown"
		if e2 == nil {
			aptr, itemTag, res.Result = &aid, canon, "unexpected"
		} else if !errors.Is(e2, sql.ErrNoRows) {
			return core.Fail(ctx, core.ErrInternal(e2))
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO stocktake_items (tenant_id, stocktake_id, asset_id, asset_tag, expected, scanned, scanned_at, scanned_by)
			VALUES ($1,$2,$3,$4,false,true,now(),$5) ON CONFLICT DO NOTHING`, p.TenantID, id, aptr, itemTag, p.UserID); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		res.AssetID = aptr
		if aptr != nil {
			_ = recordEvent(ctx, db, p.TenantID, aid, "stocktake_scanned", nil, p.UserID, map[string]any{"stocktake_id": id.String(), "expected": false})
		}
	default:
		return core.Fail(ctx, core.ErrInternal(err))
	}
	cur, err := getStocktake(ctx, db, p.TenantID, sc, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	res.Counted, res.Expected, res.Missing, res.Unexpected = cur.Counted, cur.Expected, cur.Missing, cur.Unexpected
	return core.OK(ctx, res)
}

type completeReq struct {
	MarkMissingLost bool `json:"mark_missing_as_lost"`
}

// AdminStocktakeComplete handles POST /admin/assets/stocktakes/{id}/complete: freezes the counters and
// returns the variance. With mark_missing_as_lost the missing devices are moved to the lost state.
func AdminStocktakeComplete(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := routeID(ctx, "Stocktake")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req completeReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	s, err := getStocktake(ctx, db, p.TenantID, sc, id, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if s.Status != "in_progress" {
		return core.Fail(ctx, core.ErrConflict("This stocktake is already "+strings.ReplaceAll(s.Status, "_", " ")))
	}
	missing, err := listItems(ctx, db, p.TenantID, id, "missing", 5000)
	if err != nil {
		return core.Fail(ctx, err)
	}
	lost := 0
	if req.MarkMissingLost {
		for _, m := range missing {
			if m.AssetID == nil {
				continue
			}
			// an asset may have changed state since the snapshot: skip those that can no longer be lost
			if err := MarkLost(ctx, db, p.TenantID, &sc, p.UserID, *m.AssetID, "Missing in stocktake "+s.Name); err == nil {
				lost++
			}
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE stocktakes SET status='completed', completed_at=now(), expected_count=$3, counted_count=$4, missing_count=$5, unexpected_count=$6
		WHERE tenant_id=$1 AND id=$2`, p.TenantID, id, s.Expected, s.Counted, s.Missing, s.Unexpected); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "assets.stocktake.complete", ObjectType: "stocktake", ObjectID: id.String(), EntityID: s.EntityID,
		After: map[string]any{"expected": s.Expected, "counted": s.Counted, "missing": s.Missing, "unexpected": s.Unexpected, "marked_lost": lost}})
	done, err := getStocktake(ctx, db, p.TenantID, sc, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	unexpected, err := listItems(ctx, db, p.TenantID, id, "unexpected", 200)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if len(missing) > 200 {
		missing = missing[:200]
	}
	return core.OK(ctx, map[string]any{"stocktake": done, "id": done.ID, "status": done.Status, "counted": done.Counted, "expected": done.Expected,
		"missing": done.Missing, "unexpected": done.Unexpected, "variance": done.Variance, "marked_lost": lost,
		"missing_items": missing, "unexpected_items": unexpected})
}

// AdminStocktakeCancel handles POST /admin/assets/stocktakes/{id}/cancel.
func AdminStocktakeCancel(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := routeID(ctx, "Stocktake")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	s, err := getStocktake(ctx, db, p.TenantID, sc, id, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if s.Status != "in_progress" {
		return core.Fail(ctx, core.ErrConflict("This stocktake is already "+strings.ReplaceAll(s.Status, "_", " ")))
	}
	if _, err := db.ExecContext(ctx, `UPDATE stocktakes SET status='cancelled', completed_at=now(), expected_count=$3, counted_count=$4, missing_count=$5, unexpected_count=$6 WHERE tenant_id=$1 AND id=$2`,
		p.TenantID, id, s.Expected, s.Counted, s.Missing, s.Unexpected); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "assets.stocktake.cancel", ObjectType: "stocktake", ObjectID: id.String(), EntityID: s.EntityID})
	done, err := getStocktake(ctx, db, p.TenantID, sc, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, done)
}
