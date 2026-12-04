package assets

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/content/sqlb"
)

type personRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// AssetOut is the admin representation of a device.
type AssetOut struct {
	ID                uuid.UUID  `json:"id"`
	AssetTag          string     `json:"asset_tag"`
	Type              string     `json:"type"`
	Make              string     `json:"make"`
	Model             string     `json:"model"`
	Serial            *string    `json:"serial"`
	Status            string     `json:"status"`
	Condition         string     `json:"condition"`
	Location          string     `json:"location"`
	Supplier          string     `json:"supplier"`
	PurchaseDate      *string    `json:"purchase_date"`
	PurchaseCostMinor *int64     `json:"purchase_cost_minor"`
	PurchaseCurrency  *string    `json:"purchase_currency"`
	WarrantyEnd       *string    `json:"warranty_end"`
	WarrantyStatus    *string    `json:"warranty_status"`
	EntityID          uuid.UUID  `json:"entity_id"`
	EntityName        string     `json:"entity_name"`
	AssignedTo        *personRef `json:"assigned_to"`
	AssigneeName      *string    `json:"assignee_name"`
	Department        *string    `json:"department"`
	DepartmentPath    *string    `json:"department_path"`
	AssignedAt        *time.Time `json:"assigned_at"`
	Acknowledged      bool       `json:"acknowledged"`
	AcknowledgedAt    *time.Time `json:"acknowledged_at"`
	AckStatus         *string    `json:"ack_status"`
	Notes             string     `json:"notes"`
	Version           int        `json:"version"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

const assetSelect = `SELECT a.id, a.asset_tag, a.type, a.make, a.model, a.serial, a.status, a.condition, a.location, a.supplier,
	to_char(a.purchase_date,'YYYY-MM-DD'), a.purchase_cost_minor, a.purchase_currency, to_char(a.warranty_end,'YYYY-MM-DD'),
	CASE WHEN a.warranty_end IS NULL THEN NULL WHEN a.warranty_end < current_date THEN 'expired' WHEN a.warranty_end < current_date + 60 THEN 'expiring' ELSE 'active' END,
	a.entity_id, en.name, a.assigned_employee_id, e.first_name || ' ' || e.last_name, d.name, dp.path, a.assigned_at, a.ack_at, a.notes, a.version, a.created_at, a.updated_at
	FROM assets a
	JOIN entities en ON en.tenant_id=a.tenant_id AND en.id=a.entity_id
	LEFT JOIN employees e ON e.tenant_id=a.tenant_id AND e.id=a.assigned_employee_id
	LEFT JOIN departments d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
	LEFT JOIN department_paths dp ON dp.tenant_id=e.tenant_id AND dp.id=e.department_id`

type rowScanner interface{ Scan(...any) error }

func scanAsset(r rowScanner) (AssetOut, error) {
	var a AssetOut
	var empID *uuid.UUID
	var empName *string
	err := r.Scan(&a.ID, &a.AssetTag, &a.Type, &a.Make, &a.Model, &a.Serial, &a.Status, &a.Condition, &a.Location, &a.Supplier,
		&a.PurchaseDate, &a.PurchaseCostMinor, &a.PurchaseCurrency, &a.WarrantyEnd, &a.WarrantyStatus,
		&a.EntityID, &a.EntityName, &empID, &empName, &a.Department, &a.DepartmentPath, &a.AssignedAt, &a.AcknowledgedAt, &a.Notes, &a.Version, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		return a, err
	}
	if empID != nil && empName != nil {
		a.AssigneeName = empName
		a.AssignedTo = &personRef{ID: *empID, Name: *empName}
		a.Acknowledged = a.AcknowledgedAt != nil
		st := "pending"
		if a.Acknowledged {
			st = "acknowledged"
		}
		a.AckStatus = &st
	}
	return a, nil
}

// ListParams are the filters of the admin list.
type ListParams struct {
	Q, Status, Type string
	Entity          *uuid.UUID
	EmployeeID      *uuid.UUID
	Department      *uuid.UUID // the assignee's department; matches sub departments too unless ExactDept
	ExactDept       bool
	Warranty        string // expiring|expired
	Sort            string
}

func applyFilters(b *sqlb.B, p ListParams) {
	if p.Q != "" {
		b.And(`(a.asset_tag ILIKE ? ESCAPE '\' OR a.serial ILIKE ? ESCAPE '\' OR a.model ILIKE ? ESCAPE '\' OR a.make ILIKE ? ESCAPE '\' OR (e.first_name || ' ' || e.last_name) ILIKE ? ESCAPE '\')`,
			sqlb.Like(p.Q), sqlb.Like(p.Q), sqlb.Like(p.Q), sqlb.Like(p.Q), sqlb.Like(p.Q))
	}
	switch p.Status {
	case "":
	case "in_repair":
		b.And(`a.status = 'repair'`)
	case "ack_pending":
		b.And(`a.status = 'assigned' AND a.ack_at IS NULL`)
	default:
		b.And(`a.status = ?`, p.Status)
	}
	if p.Type != "" {
		b.And(`a.type = ?`, p.Type)
	}
	if p.Entity != nil {
		b.And(`a.entity_id = ?`, *p.Entity)
	}
	if p.EmployeeID != nil {
		b.And(`a.assigned_employee_id = ?`, *p.EmployeeID)
	}
	if p.Department != nil {
		b.And(core.DeptFilterSQL("e.department_id", "?", !p.ExactDept), *p.Department)
	}
	switch p.Warranty {
	case "expired":
		b.And(`a.warranty_end < current_date`)
	case "expiring":
		b.And(`a.warranty_end >= current_date AND a.warranty_end < current_date + 60`)
	}
}

// validStatuses are the accepted status filter values.
var validStatuses = []string{"in_stock", "assigned", "repair", "in_repair", "retired", "lost", "ack_pending"}

// ListAssets returns a page of devices. With page>0 it paginates by offset and reports the total;
// otherwise by keyset cursor (created_at, id).
func ListAssets(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope core.Scope, p ListParams, pq core.PageQuery) ([]AssetOut, core.PageInfo, error) {
	b := sqlb.New(tenant)
	sw, sa := scope.SQL("", "a.entity_id", 2)
	b.Args = append(b.Args, sa...)
	b.Raw(sw)
	applyFilters(b, p)
	info := core.PageInfo{Limit: pq.Limit}
	q := assetSelect + ` WHERE a.tenant_id=$1` + b.Where()
	if pq.Page > 0 {
		var total int64
		cq := `SELECT count(*) FROM assets a LEFT JOIN employees e ON e.tenant_id=a.tenant_id AND e.id=a.assigned_employee_id WHERE a.tenant_id=$1` + b.Where()
		if err := db.QueryRowContext(ctx, cq, b.Args...).Scan(&total); err != nil {
			return nil, info, core.ErrInternal(err)
		}
		info.Total, info.Page = core.Total(total), pq.Page
		q += ` ORDER BY a.created_at DESC, a.id DESC LIMIT ` + b.Ph(pq.Limit) + ` OFFSET ` + b.Ph(pq.Offset)
	} else {
		if len(pq.Cursor) == 2 {
			ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
			id, e2 := uuid.Parse(pq.Cursor[1])
			if e1 != nil || e2 != nil {
				return nil, info, core.ErrValidation(map[string]string{"cursor": "is invalid"})
			}
			q += ` AND (a.created_at, a.id) < (` + b.Ph(ts) + `,` + b.Ph(id) + `)`
		} else if len(pq.Cursor) != 0 {
			return nil, info, core.ErrValidation(map[string]string{"cursor": "is invalid"})
		}
		q += ` ORDER BY a.created_at DESC, a.id DESC LIMIT ` + b.Ph(pq.Limit+1)
	}
	rows, err := db.QueryContext(ctx, q, b.Args...)
	if err != nil {
		return nil, info, core.ErrInternal(err)
	}
	defer rows.Close()
	out := []AssetOut{}
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, info, core.ErrInternal(err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, info, core.ErrInternal(err)
	}
	if pq.Page == 0 && len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return out, info, nil
}

// Summary are the KPI counters of the register.
type Summary struct {
	Total            int64 `json:"total"`
	InStock          int64 `json:"in_stock"`
	Assigned         int64 `json:"assigned"`
	InRepair         int64 `json:"in_repair"`
	Retired          int64 `json:"retired"`
	Lost             int64 `json:"lost"`
	AckPending       int64 `json:"ack_pending"`
	Unreturned       int64 `json:"unreturned"`
	WarrantyExpiring int64 `json:"warranty_expiring"`
}

// AssetSummary counts the devices in scope in one query.
func AssetSummary(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope core.Scope) (Summary, error) {
	w, a := scope.SQL("", "a.entity_id", 2)
	var s Summary
	err := db.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE a.status='in_stock'), count(*) FILTER (WHERE a.status='assigned'),
		count(*) FILTER (WHERE a.status='repair'), count(*) FILTER (WHERE a.status='retired'), count(*) FILTER (WHERE a.status='lost'),
		count(*) FILTER (WHERE a.status='assigned' AND a.ack_at IS NULL),
		count(*) FILTER (WHERE a.status='assigned' AND (e.status='terminated' OR (e.end_date IS NOT NULL AND e.end_date < current_date) OR c.status='open')),
		count(*) FILTER (WHERE a.status NOT IN ('retired','lost') AND a.warranty_end >= current_date AND a.warranty_end < current_date + 60)
		FROM assets a LEFT JOIN employees e ON e.tenant_id=a.tenant_id AND e.id=a.assigned_employee_id
		LEFT JOIN asset_recovery_cases c ON c.tenant_id=e.tenant_id AND c.employee_id=e.id
		WHERE a.tenant_id=$1 AND `+w, append([]any{tenant}, a...)...).
		Scan(&s.Total, &s.InStock, &s.Assigned, &s.InRepair, &s.Retired, &s.Lost, &s.AckPending, &s.Unreturned, &s.WarrantyExpiring)
	if err != nil {
		return s, core.ErrInternal(err)
	}
	return s, nil
}

// GetAsset loads one device in scope (404 when absent or outside the scope).
func GetAsset(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope core.Scope, id uuid.UUID) (AssetOut, error) {
	w, a := scope.SQL("", "a.entity_id", 3)
	row := db.QueryRowContext(ctx, assetSelect+` WHERE a.tenant_id=$1 AND a.id=$2 AND `+w, append([]any{tenant, id}, a...)...)
	out, err := scanAsset(row)
	if errors.Is(err, sql.ErrNoRows) {
		return out, core.ErrNotFound("Asset")
	}
	if err != nil {
		return out, core.ErrInternal(err)
	}
	return out, nil
}

// HistoryItem is one entry of the history ledger.
type HistoryItem struct {
	ID           uuid.UUID      `json:"id"`
	Kind         string         `json:"kind"`
	EmployeeID   *uuid.UUID     `json:"employee_id"`
	EmployeeName *string        `json:"employee_name"`
	ActorName    *string        `json:"actor_name"`
	Detail       map[string]any `json:"detail"`
	CreatedAt    time.Time      `json:"created_at"`
}

// History returns the ledger of an asset, newest first, keyset paginated.
func History(ctx context.Context, db core.DBTX, tenant, assetID uuid.UUID, pq core.PageQuery) ([]HistoryItem, core.PageInfo, error) {
	info := core.PageInfo{Limit: pq.Limit}
	b := sqlb.New(tenant, assetID)
	q := `SELECT ev.id, ev.kind, ev.employee_id, e.first_name || ' ' || e.last_name, u.name, ev.detail, ev.created_at
		FROM asset_events ev
		LEFT JOIN employees e ON e.tenant_id=ev.tenant_id AND e.id=ev.employee_id
		LEFT JOIN users u ON u.tenant_id=ev.tenant_id AND u.id=ev.actor_user_id
		WHERE ev.tenant_id=$1 AND ev.asset_id=$2`
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return nil, info, core.ErrValidation(map[string]string{"cursor": "is invalid"})
		}
		q += ` AND (ev.created_at, ev.id) < (` + b.Ph(ts) + `,` + b.Ph(id) + `)`
	} else if len(pq.Cursor) != 0 {
		return nil, info, core.ErrValidation(map[string]string{"cursor": "is invalid"})
	}
	q += ` ORDER BY ev.created_at DESC, ev.id DESC LIMIT ` + b.Ph(pq.Limit+1)
	rows, err := db.QueryContext(ctx, q, b.Args...)
	if err != nil {
		return nil, info, core.ErrInternal(err)
	}
	defer rows.Close()
	out := []HistoryItem{}
	for rows.Next() {
		var h HistoryItem
		var raw []byte
		if err := rows.Scan(&h.ID, &h.Kind, &h.EmployeeID, &h.EmployeeName, &h.ActorName, &raw, &h.CreatedAt); err != nil {
			return nil, info, core.ErrInternal(err)
		}
		h.Detail = core.ParseJSONMap(raw)
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, info, core.ErrInternal(err)
	}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return out, info, nil
}

// UnreturnedRow is a leaver who still holds devices.
type UnreturnedRow struct {
	ID          uuid.UUID `json:"id"`
	Person      string    `json:"person"`
	Name        string    `json:"name"`
	Department  *string   `json:"department"`
	Entity      string    `json:"entity"`
	Devices     []string  `json:"devices"`
	DeviceCount int       `json:"device_count"`
	Assets      []any     `json:"assets"`
	LeftOn      *string   `json:"left_on"`
	DaysOverdue int       `json:"days_overdue"`
	Status      string    `json:"status"`
	Reason      string    `json:"reason"`
}

// Unreturned lists employees who have left (terminated, or past their end date) and still hold devices.
func Unreturned(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope core.Scope, pq core.PageQuery) ([]UnreturnedRow, core.PageInfo, error) {
	w, a := scope.SQL("", "a.entity_id", 2)
	info := core.PageInfo{Limit: pq.Limit}
	page := pq.Page
	if page == 0 {
		page = 1
	}
	off := (page - 1) * pq.Limit
	args := append([]any{tenant}, a...)
	base := ` FROM assets a
		JOIN employees e ON e.tenant_id=a.tenant_id AND e.id=a.assigned_employee_id
		JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id
		LEFT JOIN departments d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
		LEFT JOIN asset_recovery_cases c ON c.tenant_id=e.tenant_id AND c.employee_id=e.id
		WHERE a.tenant_id=$1 AND a.status='assigned' AND ` + w + `
		  AND (e.status='terminated' OR (e.end_date IS NOT NULL AND e.end_date < current_date) OR c.status='open')`
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT count(DISTINCT e.id)`+base, args...).Scan(&total); err != nil {
		return nil, info, core.ErrInternal(err)
	}
	info.Total, info.Page = core.Total(total), page
	lim, offp := strconv.Itoa(len(args)+1), strconv.Itoa(len(args)+2)
	rows, err := db.QueryContext(ctx, `SELECT e.id, e.first_name || ' ' || e.last_name, d.name, en.name,
		coalesce(c.last_day, e.end_date), coalesce(c.reason, ''),
		array_agg(a.asset_tag ORDER BY a.asset_tag), json_agg(json_build_object('id', a.id, 'asset_tag', a.asset_tag, 'type', a.type, 'model', a.model) ORDER BY a.asset_tag)`+base+`
		GROUP BY e.id, d.name, en.name, c.last_day, c.reason, e.end_date
		ORDER BY coalesce(c.last_day, e.end_date) ASC NULLS LAST, e.id LIMIT $`+lim+` OFFSET $`+offp,
		append(args, pq.Limit, off)...)
	if err != nil {
		return nil, info, core.ErrInternal(err)
	}
	defer rows.Close()
	out := []UnreturnedRow{}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for rows.Next() {
		var r UnreturnedRow
		var last *time.Time
		var tags []string
		var raw []byte
		if err := rows.Scan(&r.ID, &r.Person, &r.Department, &r.Entity, &last, &r.Reason, pqStringArray(&tags), &raw); err != nil {
			return nil, info, core.ErrInternal(err)
		}
		r.Name = r.Person
		r.Devices = tags
		r.DeviceCount = len(tags)
		r.Assets, _ = core.RawJSON(raw).([]any)
		r.Status = "unreturned"
		if last != nil {
			s := last.Format("2006-01-02")
			r.LeftOn = &s
			if d := int(today.Sub(last.UTC().Truncate(24*time.Hour)).Hours() / 24); d > 0 {
				r.DaysOverdue = d
			}
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, info, core.ErrInternal(err)
	}
	return out, info, nil
}

// parsing helper for text[] columns scanned through pgx stdlib.
func pqStringArray(dst *[]string) any { return &stringArray{dst} }

type stringArray struct{ dst *[]string }

func (s *stringArray) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		*s.dst = nil
	case string:
		*s.dst = parsePgArray(v)
	case []byte:
		*s.dst = parsePgArray(string(v))
	case []string:
		*s.dst = v
	case []any:
		out := make([]string, 0, len(v))
		for _, x := range v {
			if str, ok := x.(string); ok {
				out = append(out, str)
			}
		}
		*s.dst = out
	default:
		return errors.New("unsupported array type")
	}
	return nil
}

// parsePgArray parses a one dimensional Postgres text[] literal such as {a,"b c"}.
func parsePgArray(s string) []string {
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '{' || s[len(s)-1] != '}' {
		return nil
	}
	s = s[1 : len(s)-1]
	out := []string{}
	var cur strings.Builder
	inQ, esc, has := false, false, false
	for _, r := range s {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\' && inQ:
			esc = true
		case r == '"':
			inQ, has = !inQ, true
		case r == ',' && !inQ:
			out = append(out, cur.String())
			cur.Reset()
			has = false
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if has || cur.Len() > 0 || len(out) > 0 {
		out = append(out, cur.String())
	}
	return out
}
