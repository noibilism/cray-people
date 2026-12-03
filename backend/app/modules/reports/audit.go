package reports

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// The audit viewer: filterable, paginated reading of the tenant's hash-chained log in the shape the
// frontend expects, a chain verification endpoint and an audited CSV export. Payroll related
// entries keep their action and actor but lose their before/after payload for callers without
// payroll:read, so a viewer of the log cannot read salary figures through it.

type auditRowView struct {
	ID         string          `json:"id"`
	Seq        int64           `json:"seq"`
	At         time.Time       `json:"at"`
	CreatedAt  time.Time       `json:"created_at"`
	ActorType  string          `json:"actor_type"`
	ActorID    *string         `json:"actor_id"`
	Actor      string          `json:"actor"`
	ActorName  string          `json:"actor_name"`
	Action     string          `json:"action"`
	Object     string          `json:"object"`
	ObjectType string          `json:"object_type"`
	ObjectID   string          `json:"object_id"`
	Entity     *string         `json:"entity"`
	IP         string          `json:"ip"`
	Source     string          `json:"source"`
	Result     string          `json:"result"`
	Sensitive  bool            `json:"sensitive"`
	Before     json.RawMessage `json:"before"`
	After      json.RawMessage `json:"after"`
	Redacted   bool            `json:"redacted"`
	Reason     string          `json:"reason"`
	RequestID  string          `json:"request_id"`
	Hash       string          `json:"hash"`
}

// payrollEntry says whether an audit entry describes payroll or salary data.
func payrollEntry(action, objType string) bool {
	a := strings.ToLower(action)
	o := strings.ToLower(objType)
	return strings.HasPrefix(a, "payroll.") || strings.HasPrefix(o, "payroll") || strings.Contains(a, "salary") || strings.Contains(a, "compensation") ||
		strings.HasPrefix(o, "pay_") || strings.HasPrefix(a, "reports.") && strings.Contains(a, "payroll")
}

type auditQuery struct {
	where []string
	args  []any
}

func (a *auditQuery) add(cond string, v any) {
	a.args = append(a.args, v)
	a.where = append(a.where, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(a.args))))
}

func parseAuditFilter(ctx contractshttp.Context, tenant uuid.UUID) (*auditQuery, error) {
	aq := &auditQuery{args: []any{tenant}, where: []string{"tenant_id = $1"}}
	q := ctx.Request()
	if v := q.Query("result"); v != "" {
		if v != "success" && v != "failure" && v != "denied" {
			return nil, core.ErrValidation(map[string]string{"result": "is invalid"})
		}
		aq.add("result = ?", v)
	}
	for name, col := range map[string]string{"actor": "actor_id", "entity": "entity_id"} {
		if s := q.Query(name); s != "" {
			id, err := uuid.Parse(s)
			if err != nil {
				return nil, core.ErrValidation(map[string]string{name: "must be a UUID"})
			}
			aq.add(col+" = ?", id)
		}
	}
	if v := q.Query("action"); v != "" {
		if len(v) > 120 {
			return nil, core.ErrValidation(map[string]string{"action": "is too long"})
		}
		if strings.HasSuffix(v, ".") {
			aq.add(`action LIKE ? ESCAPE '\'`, escapeLike(v)+"%")
		} else {
			aq.add("action = ?", v)
		}
	}
	if v := q.Query("object"); v != "" {
		if len(v) > 120 {
			return nil, core.ErrValidation(map[string]string{"object": "is too long"})
		}
		aq.add("(object_type = ? OR object_id = ?)", v)
	}
	if v := q.Query("q"); v != "" {
		if len(v) > 80 {
			return nil, core.ErrValidation(map[string]string{"q": "is too long"})
		}
		aq.add(`(actor_label ILIKE ? ESCAPE '\' OR action ILIKE ? ESCAPE '\' OR object_id ILIKE ? ESCAPE '\')`, "%"+escapeLike(v)+"%")
	}
	for name, cond := range map[string]string{"from": "occurred_at >= ?", "to": "occurred_at < ?"} {
		if s := q.Query(name); s != "" {
			t, err := time.Parse(time.RFC3339, s)
			if err != nil {
				return nil, core.ErrValidation(map[string]string{name: "must be RFC3339"})
			}
			aq.add(cond, t)
		}
	}
	if s := q.Query("sensitive"); s != "" {
		aq.add("sensitive = ?", s == "true")
	}
	return aq, nil
}

const auditCols = `id, seq, occurred_at, actor_type, actor_id, actor_label, action, object_type, object_id, entity_id, ip, user_agent, result, sensitive, request_id, payload, hash`

type scanner interface{ Scan(...any) error }

func scanAudit(r scanner, canPay bool) (*auditRowView, error) {
	var v auditRowView
	var actor, ent uuid.NullUUID
	var payload string
	var id uuid.UUID
	if err := r.Scan(&id, &v.Seq, &v.At, &v.ActorType, &actor, &v.ActorName, &v.Action, &v.ObjectType, &v.ObjectID, &ent, &v.IP, &v.Source, &v.Result, &v.Sensitive, &v.RequestID, &payload, &v.Hash); err != nil {
		return nil, err
	}
	v.ID, v.CreatedAt, v.Actor = id.String(), v.At, v.ActorName
	if actor.Valid {
		s := actor.UUID.String()
		v.ActorID = &s
	}
	if ent.Valid {
		s := ent.UUID.String()
		v.Entity = &s
	}
	v.Object = strings.TrimSpace(v.ObjectType + " " + v.ObjectID)
	var env struct {
		Before json.RawMessage `json:"before"`
		After  json.RawMessage `json:"after"`
		Meta   map[string]any  `json:"meta"`
	}
	if json.Unmarshal([]byte(payload), &env) == nil {
		if payrollEntry(v.Action, v.ObjectType) && !canPay {
			v.Redacted = true
		} else {
			v.Before, v.After = env.Before, env.After
		}
		if r, ok := env.Meta["reason"].(string); ok {
			v.Reason = r
		}
	}
	return &v, nil
}

// AuditSearch handles GET /admin/reports/audit.
func AuditSearch(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	aq, err := parseAuditFilter(ctx, p.TenantID)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if len(pq.Cursor) > 1 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	if len(pq.Cursor) == 1 {
		seq, e := strconv.ParseInt(pq.Cursor[0], 10, 64)
		if e != nil || seq < 1 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		aq.add("seq < ?", seq)
	}
	aq.args = append(aq.args, pq.Limit+1)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT `+auditCols+` FROM audit_log WHERE `+strings.Join(aq.where, " AND ")+
		fmt.Sprintf(` ORDER BY seq DESC LIMIT $%d`, len(aq.args)), aq.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	canPay := p.Has(payPerm)
	out := []*auditRowView{}
	for rows.Next() {
		v, err := scanAudit(rows, canPay)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		info.NextCursor = core.EncodeCursor(strconv.FormatInt(out[len(out)-1].Seq, 10))
	}
	return core.PageReply(ctx, out, info)
}

// AuditVerify handles GET /admin/reports/audit/verify.
func AuditVerify(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	if err := core.CheckRate(ctx, "reports-audit-verify:"+p.TenantID.String(), 6, time.Minute); err != nil {
		return core.Fail(ctx, err)
	}
	res, err := core.Audit.Verify(ctx, core.DBFor(ctx), p.TenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	status := "valid"
	body := map[string]any{"ok": res.OK, "valid": res.OK, "checked": res.Checked, "head_seq": res.HeadSeq, "head_hash": res.HeadHash, "verified_at": nowFn().UTC()}
	if !res.OK {
		status = "broken"
		body["broken_seq"], body["broken_at"], body["first_broken_id"], body["reason"] = res.BrokenSeq, res.BrokenSeq, res.BrokenSeq, res.Reason
	}
	body["status"] = status
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "audit.verify", ObjectType: "audit_log", Sensitive: true, After: map[string]any{"ok": res.OK, "checked": res.Checked}})
	return core.OK(ctx, body)
}

// AuditExport handles GET /admin/reports/audit/export: the filtered log as CSV, at most
// MaxExportRows rows, newest first. The export itself is an audit event.
func AuditExport(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	if err := core.CheckRate(ctx, "reports-audit-export:"+p.UserID.String(), 6, time.Minute); err != nil {
		return core.Fail(ctx, err)
	}
	aq, err := parseAuditFilter(ctx, p.TenantID)
	if err != nil {
		return core.Fail(ctx, err)
	}
	aq.args = append(aq.args, MaxExportRows+1)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT `+auditCols+` FROM audit_log WHERE `+strings.Join(aq.where, " AND ")+
		fmt.Sprintf(` ORDER BY seq DESC LIMIT $%d`, len(aq.args)), aq.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"seq", "time_utc", "actor", "actor_type", "action", "object_type", "object_id", "entity_id", "ip", "result", "sensitive", "request_id", "hash", "before", "after"})
	canPay := p.Has(payPerm)
	n, truncated, redacted := 0, false, 0
	for rows.Next() {
		v, err := scanAudit(rows, canPay)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if n == MaxExportRows {
			truncated = true
			break
		}
		n++
		ent := ""
		if v.Entity != nil {
			ent = *v.Entity
		}
		before, after := string(v.Before), string(v.After)
		if v.Redacted {
			redacted++
			before, after = "[redacted]", "[redacted]"
		}
		_ = w.Write([]string{strconv.FormatInt(v.Seq, 10), v.At.UTC().Format(time.RFC3339), csvSafe(v.ActorName), v.ActorType, csvSafe(v.Action), csvSafe(v.ObjectType), csvSafe(v.ObjectID),
			ent, v.IP, v.Result, strconv.FormatBool(v.Sensitive), v.RequestID, v.Hash, csvSafe(before), csvSafe(after)})
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "audit.export", ObjectType: "audit_log", Sensitive: true,
		After: map[string]any{"rows": n, "truncated": truncated, "redacted_rows": redacted, "filters": ctx.Request().Origin().URL.RawQuery}})
	name := "audit-log-" + nowFn().UTC().Format("20060102-150405") + ".csv"
	return core.Bytes(ctx, 200, "text/csv; charset=utf-8", buf.Bytes()).
		Header("Content-Disposition", `attachment; filename="`+name+`"`).Header("Cache-Control", "no-store").Header("X-Content-Type-Options", "nosniff")
}
