package core

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Audit is the process audit service: core.Audit.Record(ctx, event).
var Audit = &AuditService{}

const genesisHash = "0000000000000000000000000000000000000000000000000000000000000000"

// Audit actor types.
const (
	ActorUser          = "user"
	ActorPlatformAdmin = "platform_admin"
	ActorSystem        = "system"
)

// Audit results.
const (
	ResultSuccess = "success"
	ResultFailure = "failure"
	ResultDenied  = "denied"
)

// AuditEvent is one audit record. Zero fields default from the request context.
type AuditEvent struct {
	TenantID   uuid.UUID
	Action     string // "module.object.verb", for example "people.salary.reveal"
	ObjectType string
	ObjectID   string
	EntityID   *uuid.UUID
	Result     string
	Sensitive  bool
	Before     any // masked automatically
	After      any
	Meta       map[string]any

	ActorType  string
	ActorID    uuid.UUID
	ActorLabel string
	IP         string
	UserAgent  string
	RequestID  string
}

// AuditService writes the append-only hash chain.
type AuditService struct{}

var maskKeys = []string{"password", "secret", "token", "pepper", "salary", "bank", "account_number", "iban", "national_id", "nin", "bvn", "tax_id", "ssn", "pin", "card", "otp", "credential", "api_key", "recovery", "hash"}

// MaskValue redacts values stored under sensitive-looking keys, recursively.
func MaskValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, vv := range t {
			if isMaskedKey(k) {
				out[k] = "[MASKED]"
			} else {
				out[k] = MaskValue(vv)
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i := range t {
			out[i] = MaskValue(t[i])
		}
		return out
	}
	return v
}

func isMaskedKey(k string) bool {
	lk := strings.ToLower(k)
	for _, m := range maskKeys {
		if strings.Contains(lk, m) {
			return true
		}
	}
	return false
}

// normalizeJSON converts any value to its generic JSON form, masked.
func normalizeJSON(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return MaskValue(out), nil
}

// Diff returns only the keys that changed between before and after (both masked at record time).
func Diff(before, after map[string]any) (map[string]any, map[string]any) {
	b, a := map[string]any{}, map[string]any{}
	for k, av := range after {
		bv, ok := before[k]
		if !ok || fmt.Sprint(bv) != fmt.Sprint(av) {
			a[k] = av
			if ok {
				b[k] = bv
			}
		}
	}
	for k, bv := range before {
		if _, ok := after[k]; !ok {
			b[k] = bv
		}
	}
	return b, a
}

func (e *AuditEvent) fill(ctx context.Context) {
	st := stateFrom(ctx)
	if e.TenantID == uuid.Nil && st != nil {
		e.TenantID = st.TenantID
	}
	if e.Result == "" {
		e.Result = ResultSuccess
	}
	if st != nil {
		if e.IP == "" {
			e.IP = st.IP
		}
		if e.UserAgent == "" {
			e.UserAgent = st.UserAgent
		}
		if e.RequestID == "" {
			e.RequestID = st.RequestID
		}
		if e.ActorType == "" {
			switch {
			case st.Principal != nil && st.Principal.Impersonating:
				e.ActorType, e.ActorID, e.ActorLabel = ActorPlatformAdmin, st.Principal.ImpersonatorID, "platform admin (support access as "+st.Principal.Email+")"
			case st.Principal != nil:
				e.ActorType, e.ActorID, e.ActorLabel = ActorUser, st.Principal.UserID, st.Principal.Email
			}
		}
	}
	if e.ActorType == "" {
		e.ActorType = ActorSystem
	}
	e.UserAgent = truncate(e.UserAgent, 256)
	e.ActorLabel = truncate(e.ActorLabel, 200)
}

func chainHash(prev string, fields ...string) string {
	h := sha256.New()
	h.Write([]byte(prev))
	for _, f := range fields {
		h.Write([]byte{0x1f})
		h.Write([]byte(f))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func boolStr(b bool) string {
	if b {
		return "t"
	}
	return "f"
}

func uuidStr(u *uuid.UUID) string {
	if u == nil || *u == uuid.Nil {
		return ""
	}
	return u.String()
}

func tsStr(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000Z") }

type auditRow struct {
	ID         uuid.UUID
	TenantID   uuid.UUID
	Seq        int64
	OccurredAt time.Time
	ActorType  string
	ActorID    uuid.NullUUID
	ActorLabel string
	Action     string
	ObjectType string
	ObjectID   string
	EntityID   uuid.NullUUID
	IP         string
	UserAgent  string
	Result     string
	Sensitive  bool
	RequestID  string
	Payload    string
	PrevHash   string
	Hash       string
}

func (r *auditRow) compute(prev string) string {
	return chainHash(prev,
		r.TenantID.String(), fmt.Sprint(r.Seq), tsStr(r.OccurredAt), r.ActorType, nullUUIDStr(r.ActorID), r.ActorLabel,
		r.Action, r.ObjectType, r.ObjectID, nullUUIDStr(r.EntityID), r.IP, r.UserAgent, r.Result, boolStr(r.Sensitive), r.RequestID, r.Payload)
}

func nullUUIDStr(n uuid.NullUUID) string {
	if !n.Valid {
		return ""
	}
	return n.UUID.String()
}

// Record appends an event to the tenant's chain. Successful events recorded in a
// read-write request transaction commit atomically with the change they describe;
// failures, denials and read-only (impersonation) requests use their own transaction
// so they persist even when the request rolls back.
func (a *AuditService) Record(ctx context.Context, ev AuditEvent) error {
	ev.fill(ctx)
	if ev.TenantID == uuid.Nil {
		return errors.New("audit: tenant required")
	}
	if ev.Action == "" {
		return errors.New("audit: action required")
	}
	before, err := normalizeJSON(ev.Before)
	if err != nil {
		return err
	}
	after, err := normalizeJSON(ev.After)
	if err != nil {
		return err
	}
	meta, err := normalizeJSON(ev.Meta)
	if err != nil {
		return err
	}
	// Marshalling a map[string]any sorts keys, so the payload is canonical.
	payload, err := json.Marshal(map[string]any{"before": before, "after": after, "meta": meta})
	if err != nil {
		return err
	}
	st := stateFrom(ctx)
	inTx := false
	if st != nil && st.tx != nil && ev.Result == ResultSuccess && st.TenantID == ev.TenantID {
		st.tx.mu.Lock()
		inTx = !st.tx.opts.ReadOnly && !st.tx.finished
		st.tx.mu.Unlock()
	}
	if inTx {
		// Begin the transaction now (an audited write always has one) and write the row just before COMMIT: the chain
		// lock then covers only the insert and the commit instead of every statement the handler runs afterwards,
		// which serialised all audited requests of a tenant (login, report runs, exports, payroll views).
		if _, err := st.tx.ensure(); err != nil {
			return err
		}
		pl := string(payload)
		st.tx.deferToCommit(func(c context.Context, db DBTX) error { return a.insert(c, db, ev, pl) })
		return nil
	}
	return WithTx(context.WithoutCancel(ctx), TxOptions{TenantID: ev.TenantID, Realm: RealmTenant}, func(c context.Context, db DBTX) error {
		return a.insert(c, db, ev, string(payload))
	})
}

// insert appends one event to the tenant's chain. The chain head is read without a lock and the row is inserted with
// ON CONFLICT (tenant_id, seq) DO NOTHING: the unique constraint is the serialisation point, so two writers that read the same
// head cannot both win (the loser's insert waits for the winner to commit, affects no row, and re-reads the head).
// This keeps the contended window to the INSERT and the COMMIT. The old scheme took a per-tenant advisory lock first and held it
// across three client round trips plus the commit; whenever the API process was descheduled between those statements (GC, a
// burst of argon2 hashes) every audited request of the tenant queued behind it and pinned a pooled connection while waiting.
// After eight lost races the writer falls back to the advisory lock so it cannot starve.
func (a *AuditService) insert(ctx context.Context, db DBTX, ev AuditEvent, payload string) error {
	const maxAttempts = 24
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt >= 8 {
			if _, err := db.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('audit:' || $1::text, 0))`, ev.TenantID); err != nil {
				return err
			}
		}
		var seq int64
		prev := genesisHash
		err := db.QueryRowContext(ctx, `SELECT seq, hash FROM audit_log WHERE tenant_id = $1 ORDER BY seq DESC LIMIT 1`, ev.TenantID).Scan(&seq, &prev)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		row := auditRow{
			ID: newUUID(), TenantID: ev.TenantID, Seq: seq + 1, OccurredAt: time.Now().UTC().Truncate(time.Microsecond),
			ActorType: ev.ActorType, ActorLabel: ev.ActorLabel, Action: ev.Action, ObjectType: ev.ObjectType, ObjectID: ev.ObjectID,
			IP: ev.IP, UserAgent: ev.UserAgent, Result: ev.Result, Sensitive: ev.Sensitive, RequestID: ev.RequestID, Payload: payload, PrevHash: prev,
		}
		if ev.ActorID != uuid.Nil {
			row.ActorID = uuid.NullUUID{UUID: ev.ActorID, Valid: true}
		}
		if ev.EntityID != nil && *ev.EntityID != uuid.Nil {
			row.EntityID = uuid.NullUUID{UUID: *ev.EntityID, Valid: true}
		}
		row.Hash = row.compute(prev)
		res, err := db.ExecContext(ctx, `INSERT INTO audit_log (id, tenant_id, seq, occurred_at, actor_type, actor_id, actor_label, action, object_type, object_id,
			entity_id, ip, user_agent, result, sensitive, request_id, payload, prev_hash, hash)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)
			ON CONFLICT (tenant_id, seq) DO NOTHING`,
			row.ID, row.TenantID, row.Seq, row.OccurredAt, row.ActorType, row.ActorID, row.ActorLabel, row.Action, row.ObjectType, row.ObjectID,
			row.EntityID, row.IP, row.UserAgent, row.Result, row.Sensitive, row.RequestID, row.Payload, row.PrevHash, row.Hash)
		if err != nil {
			return err
		}
		if n, rerr := res.RowsAffected(); rerr != nil || n == 1 {
			return rerr
		}
		// lost the race for this sequence number: re-read the head and try again
	}
	return errors.New("audit: could not append to the chain after repeated conflicts")
}

// VerifyResult is the outcome of a chain verification.
type VerifyResult struct {
	OK        bool   `json:"ok"`
	Checked   int64  `json:"checked"`
	HeadSeq   int64  `json:"head_seq"`
	HeadHash  string `json:"head_hash"`
	BrokenSeq int64  `json:"broken_seq,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// Verify walks the tenant's chain from the start and recomputes every hash.
// db must be a tenant transaction for tenantID (use DBFor in a handler).
func (a *AuditService) Verify(ctx context.Context, db DBTX, tenantID uuid.UUID) (VerifyResult, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, tenant_id, seq, occurred_at, actor_type, actor_id, actor_label, action, object_type, object_id,
		entity_id, ip, user_agent, result, sensitive, request_id, payload, prev_hash, hash FROM audit_log WHERE tenant_id = $1 ORDER BY seq`, tenantID)
	if err != nil {
		return VerifyResult{}, err
	}
	defer rows.Close()
	res := VerifyResult{OK: true, HeadHash: genesisHash}
	prev := genesisHash
	var expect int64 = 1
	for rows.Next() {
		var r auditRow
		if err := rows.Scan(&r.ID, &r.TenantID, &r.Seq, &r.OccurredAt, &r.ActorType, &r.ActorID, &r.ActorLabel, &r.Action, &r.ObjectType, &r.ObjectID,
			&r.EntityID, &r.IP, &r.UserAgent, &r.Result, &r.Sensitive, &r.RequestID, &r.Payload, &r.PrevHash, &r.Hash); err != nil {
			return res, err
		}
		fail := func(reason string) (VerifyResult, error) {
			res.OK, res.BrokenSeq, res.Reason = false, r.Seq, reason
			return res, nil
		}
		if r.Seq != expect {
			return fail("sequence gap (rows missing)")
		}
		if r.PrevHash != prev {
			return fail("previous hash mismatch")
		}
		if r.compute(prev) != r.Hash {
			return fail("row content does not match its hash")
		}
		prev = r.Hash
		expect++
		res.Checked++
		res.HeadSeq, res.HeadHash = r.Seq, r.Hash
	}
	return res, rows.Err()
}

// AuditRecord is a row as returned by Query.
type AuditRecord struct {
	ID         uuid.UUID       `json:"id"`
	Seq        int64           `json:"seq"`
	OccurredAt time.Time       `json:"occurred_at"`
	ActorType  string          `json:"actor_type"`
	ActorID    *uuid.UUID      `json:"actor_id,omitempty"`
	ActorLabel string          `json:"actor_label"`
	Action     string          `json:"action"`
	ObjectType string          `json:"object_type"`
	ObjectID   string          `json:"object_id"`
	EntityID   *uuid.UUID      `json:"entity_id,omitempty"`
	IP         string          `json:"ip"`
	UserAgent  string          `json:"user_agent"`
	Result     string          `json:"result"`
	Sensitive  bool            `json:"sensitive"`
	RequestID  string          `json:"request_id"`
	Detail     json.RawMessage `json:"detail"`
}

// AuditFilter narrows Query.
type AuditFilter struct {
	Actor     *uuid.UUID
	Action    string // exact, or prefix when it ends with "."
	Object    string // object_type or object_id
	Entity    *uuid.UUID
	From, To  *time.Time
	Sensitive *bool
	Result    string
}

// Query returns audit rows newest first. cursor is the last seq of the previous page (0 = start).
func (a *AuditService) Query(ctx context.Context, db DBTX, tenantID uuid.UUID, f AuditFilter, cursor int64, limit int) ([]AuditRecord, int64, error) {
	var where []string
	args := []any{tenantID}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(args))))
	}
	where = append(where, "tenant_id = $1")
	if cursor > 0 {
		add("seq < ?", cursor)
	}
	if f.Actor != nil {
		add("actor_id = ?", *f.Actor)
	}
	if f.Action != "" {
		if strings.HasSuffix(f.Action, ".") {
			add("action LIKE ? ESCAPE '\\'", escapeLike(f.Action)+"%")
		} else {
			add("action = ?", f.Action)
		}
	}
	if f.Object != "" {
		add("(object_type = ? OR object_id = ?)", f.Object)
	}
	if f.Entity != nil {
		add("entity_id = ?", *f.Entity)
	}
	if f.From != nil {
		add("occurred_at >= ?", *f.From)
	}
	if f.To != nil {
		add("occurred_at < ?", *f.To)
	}
	if f.Sensitive != nil {
		add("sensitive = ?", *f.Sensitive)
	}
	if f.Result != "" {
		add("result = ?", f.Result)
	}
	args = append(args, limit+1)
	q := fmt.Sprintf(`SELECT id, seq, occurred_at, actor_type, actor_id, actor_label, action, object_type, object_id, entity_id, ip, user_agent, result, sensitive, request_id, payload
		FROM audit_log WHERE %s ORDER BY seq DESC LIMIT $%d`, strings.Join(where, " AND "), len(args))
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []AuditRecord
	for rows.Next() {
		var r AuditRecord
		var actor, ent uuid.NullUUID
		var payload string
		if err := rows.Scan(&r.ID, &r.Seq, &r.OccurredAt, &r.ActorType, &actor, &r.ActorLabel, &r.Action, &r.ObjectType, &r.ObjectID, &ent, &r.IP, &r.UserAgent, &r.Result, &r.Sensitive, &r.RequestID, &payload); err != nil {
			return nil, 0, err
		}
		if actor.Valid {
			r.ActorID = &actor.UUID
		}
		if ent.Valid {
			r.EntityID = &ent.UUID
		}
		r.Detail = json.RawMessage(payload)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var next int64
	if len(out) > limit {
		out = out[:limit]
		next = out[len(out)-1].Seq
	}
	return out, next, nil
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func newUUID() uuid.UUID {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.New()
	}
	return id
}

// NewID returns a time-ordered UUID v7 for new rows.
func NewID() uuid.UUID { return newUUID() }
