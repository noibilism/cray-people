package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// pevent is one platform audit event.
type pevent struct {
	Action     string
	ObjectType string
	ObjectID   string
	TenantID   uuid.UUID // target tenant, if any
	Result     string
	Meta       map[string]any
	ActorID    uuid.UUID
	ActorLabel string
}

type prow struct {
	ID         uuid.UUID
	Seq        int64
	At         time.Time
	ActorID    uuid.NullUUID
	ActorLabel string
	Action     string
	ObjType    string
	ObjID      string
	TenantID   uuid.NullUUID
	IP         string
	UA         string
	Result     string
	RequestID  string
	Payload    string
	Prev, Hash string
}

func (r *prow) compute(prev string) string {
	return core.ChainHash(prev, fmt.Sprint(r.Seq), core.TimestampString(r.At), nstr(r.ActorID), r.ActorLabel, r.Action, r.ObjType, r.ObjID,
		nstr(r.TenantID), r.IP, r.UA, r.Result, r.RequestID, r.Payload)
}

func nstr(n uuid.NullUUID) string {
	if !n.Valid {
		return ""
	}
	return n.UUID.String()
}

// record appends to the platform chain inside tx db (platform realm).
func record(ctx context.Context, db core.DBTX, ev pevent) error {
	st := core.State(ctx)
	if ev.Result == "" {
		ev.Result = core.ResultSuccess
	}
	var ip, ua, rid string
	if st != nil {
		ip, ua, rid = st.IP, st.UserAgent, st.RequestID
		if ev.ActorID == uuid.Nil && st.Platform != nil {
			ev.ActorID, ev.ActorLabel = st.Platform.AdminID, st.Platform.Email
		}
	}
	meta, err := json.Marshal(core.MaskValue(ev.Meta))
	if err != nil {
		return err
	}
	if ev.Meta == nil {
		meta = []byte("null")
	}
	payload, _ := json.Marshal(map[string]json.RawMessage{"meta": meta})
	if _, err := db.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('platform-audit', 0))`); err != nil {
		return err
	}
	var seq int64
	prev := core.GenesisHash
	if err := db.QueryRowContext(ctx, `SELECT seq, hash FROM platform_audit_log ORDER BY seq DESC LIMIT 1`).Scan(&seq, &prev); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	r := prow{ID: core.NewID(), Seq: seq + 1, At: time.Now().UTC().Truncate(time.Microsecond), ActorLabel: core.Truncate(ev.ActorLabel, 200), Action: ev.Action,
		ObjType: ev.ObjectType, ObjID: ev.ObjectID, IP: ip, UA: core.Truncate(ua, 256), Result: ev.Result, RequestID: rid, Payload: string(payload), Prev: prev}
	if ev.ActorID != uuid.Nil {
		r.ActorID = uuid.NullUUID{UUID: ev.ActorID, Valid: true}
	}
	if ev.TenantID != uuid.Nil {
		r.TenantID = uuid.NullUUID{UUID: ev.TenantID, Valid: true}
	}
	r.Hash = r.compute(prev)
	_, err = db.ExecContext(ctx, `INSERT INTO platform_audit_log (id, seq, occurred_at, actor_id, actor_label, action, object_type, object_id, tenant_id, ip, user_agent, result, request_id, payload, prev_hash, hash)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		r.ID, r.Seq, r.At, r.ActorID, r.ActorLabel, r.Action, r.ObjType, r.ObjID, r.TenantID, r.IP, r.UA, r.Result, r.RequestID, r.Payload, r.Prev, r.Hash)
	return err
}

// recordStandalone writes an event in its own transaction (failures, denials).
func recordStandalone(ctx context.Context, ev pevent) {
	err := core.WithTx(context.WithoutCancel(ctx), core.TxOptions{Realm: core.RealmPlatform}, func(c context.Context, db core.DBTX) error {
		return record(c, db, ev)
	})
	if err != nil {
		core.Log().Error("platform audit write failed", "err", err.Error())
	}
}

// VerifyChain recomputes the whole platform audit chain.
func VerifyChain(ctx context.Context, db core.DBTX) (core.VerifyResult, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, seq, occurred_at, actor_id, actor_label, action, object_type, object_id, tenant_id, ip, user_agent, result, request_id, payload, prev_hash, hash FROM platform_audit_log ORDER BY seq`)
	if err != nil {
		return core.VerifyResult{}, err
	}
	defer rows.Close()
	res := core.VerifyResult{OK: true, HeadHash: core.GenesisHash}
	prev := core.GenesisHash
	var expect int64 = 1
	for rows.Next() {
		var r prow
		if err := rows.Scan(&r.ID, &r.Seq, &r.At, &r.ActorID, &r.ActorLabel, &r.Action, &r.ObjType, &r.ObjID, &r.TenantID, &r.IP, &r.UA, &r.Result, &r.RequestID, &r.Payload, &r.Prev, &r.Hash); err != nil {
			return res, err
		}
		bad := ""
		switch {
		case r.Seq != expect:
			bad = "sequence gap (rows missing)"
		case r.Prev != prev:
			bad = "previous hash mismatch"
		case r.compute(prev) != r.Hash:
			bad = "row content does not match its hash"
		}
		if bad != "" {
			res.OK, res.BrokenSeq, res.Reason = false, r.Seq, bad
			return res, nil
		}
		prev = r.Hash
		expect++
		res.Checked++
		res.HeadSeq, res.HeadHash = r.Seq, r.Hash
	}
	return res, rows.Err()
}

// auditRecord is the list output.
type auditRecord struct {
	ID         uuid.UUID       `json:"id"`
	Seq        int64           `json:"seq"`
	OccurredAt time.Time       `json:"occurred_at"`
	ActorID    *uuid.UUID      `json:"actor_id,omitempty"`
	ActorLabel string          `json:"actor_label"`
	Action     string          `json:"action"`
	ObjectType string          `json:"object_type"`
	ObjectID   string          `json:"object_id"`
	TenantID   *uuid.UUID      `json:"tenant_id,omitempty"`
	IP         string          `json:"ip"`
	Result     string          `json:"result"`
	Detail     json.RawMessage `json:"detail"`
}

func listAudit(ctx context.Context, db core.DBTX, tenant *uuid.UUID, action string, cursor int64, limit int) ([]auditRecord, int64, error) {
	where, args := []string{"TRUE"}, []any{}
	add := func(c string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(c, "?", fmt.Sprintf("$%d", len(args))))
	}
	if cursor > 0 {
		add("seq < ?", cursor)
	}
	if tenant != nil {
		add("tenant_id = ?", *tenant)
	}
	if action != "" {
		// Exact name, or a dotted prefix/segment ("platform.tenant" or "impersonate" match platform.tenant.impersonate).
		esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(action)
		args = append(args, action, esc+".%", "%."+esc, "%."+esc+".%")
		n := len(args)
		where = append(where, fmt.Sprintf(`(action = $%d OR action LIKE $%d OR action LIKE $%d OR action LIKE $%d)`, n-3, n-2, n-1, n))
	}
	args = append(args, limit+1)
	rows, err := db.QueryContext(ctx, fmt.Sprintf(`SELECT id, seq, occurred_at, actor_id, actor_label, action, object_type, object_id, tenant_id, ip, result, payload
		FROM platform_audit_log WHERE %s ORDER BY seq DESC LIMIT $%d`, strings.Join(where, " AND "), len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []auditRecord
	for rows.Next() {
		var r auditRecord
		var a, t uuid.NullUUID
		var payload string
		if err := rows.Scan(&r.ID, &r.Seq, &r.OccurredAt, &a, &r.ActorLabel, &r.Action, &r.ObjectType, &r.ObjectID, &t, &r.IP, &r.Result, &payload); err != nil {
			return nil, 0, err
		}
		if a.Valid {
			r.ActorID = &a.UUID
		}
		if t.Valid {
			r.TenantID = &t.UUID
		}
		r.Detail = json.RawMessage(payload)
		out = append(out, r)
	}
	var next int64
	if len(out) > limit {
		out = out[:limit]
		next = out[len(out)-1].Seq
	}
	return out, next, rows.Err()
}
