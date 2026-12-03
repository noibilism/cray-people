package payroll

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/payengine"
	"crayhr/app/modules/payroll/ledger"
)

// ErrJournalConflict is returned when an idempotency key is reused with a different journal.
var ErrJournalConflict = errors.New("payroll: ledger idempotency key reused with a different journal")

// JournalSource links an outbox row to the business object behind it.
type JournalSource struct {
	Type string
	ID   uuid.UUID
}

type outboxPayload struct {
	Ledger  string         `json:"ledger"` // t-{tenant_slug}-e-{entity_code}
	Tenant  string         `json:"tenant_slug"`
	Entity  string         `json:"entity_code"`
	Hash    string         `json:"hash"`
	Journal ledger.Journal `json:"journal"`
}

func toLedgerJournal(j *payengine.Journal) (ledger.Journal, error) {
	if j == nil {
		return ledger.Journal{}, fmt.Errorf("%w: journal required", ledger.ErrInvalidJournal)
	}
	if err := j.Validate(); err != nil {
		return ledger.Journal{}, fmt.Errorf("%w: %v", ledger.ErrInvalidJournal, err)
	}
	out := ledger.Journal{IdempotencyKey: j.IdempotencyKey, Reference: j.RunID, Description: j.Description, Date: j.Date.UTC()}
	if out.Date.IsZero() {
		out.Date = time.Now().UTC()
	}
	for _, p := range j.Postings {
		side := ledger.Credit
		if p.Side == payengine.Debit {
			side = ledger.Debit
		}
		out.Postings = append(out.Postings, ledger.Posting{Account: p.Account, Side: side, Amount: p.Amount.Minor, Currency: p.Amount.Currency})
	}
	return out, nil
}

func journalHash(entityID uuid.UUID, j ledger.Journal) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s\n", entityID, j.IdempotencyKey)
	for _, p := range j.Postings {
		fmt.Fprintf(h, "%s|%s|%d|%s\n", p.Account, p.Side, p.Amount, p.Currency)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// PostJournal queues a balanced journal for the entity's ledger. It is the single entry point other modules
// (expenses reimbursement, payouts) use: it only writes a ledger_outbox row inside the caller's transaction,
// so the business change and the posting commit or roll back together; a worker posts it to the configured
// LedgerProvider later. Calling it again with the same idempotency key and journal returns the same outbox id.
func PostJournal(ctx context.Context, db core.DBTX, entityID uuid.UUID, j *payengine.Journal) (uuid.UUID, error) {
	return PostJournalFor(ctx, db, entityID, j, JournalSource{})
}

// PostJournalFor is PostJournal with the business source recorded on the outbox row.
func PostJournalFor(ctx context.Context, db core.DBTX, entityID uuid.UUID, j *payengine.Journal, src JournalSource) (uuid.UUID, error) {
	tenant := core.TenantID(ctx)
	if tenant == uuid.Nil {
		return uuid.Nil, core.ErrNoTenantContext
	}
	return postJournalFor(ctx, db, tenant, entityID, j, src)
}

// postJournalFor queues a journal for an explicit tenant (also used by seeds and jobs that have no request state).
func postJournalFor(ctx context.Context, db core.DBTX, tenant, entityID uuid.UUID, j *payengine.Journal, src JournalSource) (uuid.UUID, error) {
	lj, err := toLedgerJournal(j)
	if err != nil {
		return uuid.Nil, err
	}
	if len(lj.IdempotencyKey) > 200 {
		return uuid.Nil, fmt.Errorf("%w: idempotency key too long", ledger.ErrInvalidJournal)
	}
	var slug, code string
	if err := db.QueryRowContext(ctx, `SELECT t.slug, e.code FROM entities e JOIN tenants t ON t.id=e.tenant_id WHERE e.tenant_id=$1 AND e.id=$2`, tenant, entityID).Scan(&slug, &code); err != nil {
		if isNoRows(err) {
			return uuid.Nil, fmt.Errorf("payroll: entity %s not found", entityID)
		}
		return uuid.Nil, err
	}
	ref := ledger.Ref{TenantSlug: slug, EntityCode: code}
	pl := outboxPayload{Ledger: ref.LedgerName(), Tenant: slug, Entity: code, Hash: journalHash(entityID, lj), Journal: lj}
	body, err := json.Marshal(pl)
	if err != nil {
		return uuid.Nil, err
	}
	var srcID any
	if src.ID != uuid.Nil {
		srcID = src.ID
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO ledger_outbox (tenant_id, entity_id, idempotency_key, source_type, source_id, payload)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb) ON CONFLICT (tenant_id, idempotency_key) DO NOTHING RETURNING id`,
		tenant, entityID, lj.IdempotencyKey, src.Type, srcID, string(body)).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !isNoRows(err) {
		return uuid.Nil, err
	}
	var existing uuid.UUID
	var oldHash string
	if err := db.QueryRowContext(ctx, `SELECT id, payload->>'hash' FROM ledger_outbox WHERE tenant_id=$1 AND idempotency_key=$2`, tenant, lj.IdempotencyKey).Scan(&existing, &oldHash); err != nil {
		return uuid.Nil, err
	}
	if oldHash != pl.Hash {
		return uuid.Nil, ErrJournalConflict
	}
	return existing, nil
}

// ---------- worker ----------

const (
	maxOutboxAttempts = 12
	claimLease        = 90 * time.Second
)

// Backoff returns the delay before retry number attempts (1 = first retry): 30s doubling, capped at 1h.
func Backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	d := 30 * time.Second
	for i := 1; i < attempts && d < time.Hour; i++ {
		d *= 2
	}
	if d > time.Hour {
		d = time.Hour
	}
	return d
}

type claimed struct {
	id       uuid.UUID
	entityID uuid.UUID
	attempts int
	payload  outboxPayload
	srcType  string
}

// ProcessOutbox posts due outbox rows of one tenant and returns how many reached a final state this call.
// Claiming uses FOR UPDATE SKIP LOCKED so several workers (or instances) never take the same row; a crashed
// worker's rows are re-claimed when their lease expires. Posting happens outside any database transaction.
func ProcessOutbox(ctx context.Context, tenant uuid.UUID, limit int) (int, error) {
	if limit < 1 || limit > 500 {
		limit = 50
	}
	var batch []claimed
	var setting string
	err := core.WithTenantTx(ctx, tenant, func(c context.Context, db core.DBTX) error {
		s, err := loadSettings(c, db, tenant)
		if err != nil {
			return err
		}
		setting = s.LedgerProvider
		rows, err := db.QueryContext(c, `SELECT id FROM ledger_outbox WHERE tenant_id=$1
			AND ((status IN ('pending','failed') AND next_attempt_at <= now()) OR (status='processing' AND locked_until < now()))
			ORDER BY next_attempt_at, id LIMIT $2 FOR UPDATE SKIP LOCKED`, tenant, limit)
		if err != nil {
			return err
		}
		var ids []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		for _, id := range ids {
			var cl claimed
			var raw []byte
			if err := db.QueryRowContext(c, `UPDATE ledger_outbox SET status='processing', attempts=attempts+1, locked_until=now()+($3 * interval '1 second'), updated_at=now()
				WHERE tenant_id=$1 AND id=$2 RETURNING id, entity_id, attempts, payload, source_type`, tenant, id, int(claimLease.Seconds())).
				Scan(&cl.id, &cl.entityID, &cl.attempts, &raw, &cl.srcType); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &cl.payload); err != nil {
				return err
			}
			batch = append(batch, cl)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if len(batch) == 0 {
		return 0, nil
	}
	prov := ledgerProviderFor(setting)
	done := 0
	for _, cl := range batch {
		pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		ref := ledger.Ref{TenantID: tenant.String(), TenantSlug: cl.payload.Tenant, EntityID: cl.entityID.String(), EntityCode: cl.payload.Entity}
		res, perr := prov.PostJournal(pctx, ref, cl.payload.Journal)
		cancel()
		final, werr := recordOutcome(ctx, tenant, cl, res, perr)
		if werr != nil {
			core.Log().Error("ledger outbox: cannot record outcome", "id", cl.id.String(), "err", werr.Error())
			continue
		}
		if final {
			done++
		}
	}
	return done, nil
}

func recordOutcome(ctx context.Context, tenant uuid.UUID, cl claimed, res ledger.PostResult, perr error) (bool, error) {
	return true, core.WithTenantTx(ctx, tenant, func(c context.Context, db core.DBTX) error {
		if perr == nil {
			_, err := db.ExecContext(c, `UPDATE ledger_outbox SET status='posted', external_id=$3, posted_at=now(), locked_until=NULL, last_error='', updated_at=now() WHERE tenant_id=$1 AND id=$2`,
				tenant, cl.id, res.ID)
			return err
		}
		msg := core.Truncate(perr.Error(), 500)
		if errors.Is(perr, ledger.ErrRejected) || cl.attempts >= maxOutboxAttempts {
			_, err := db.ExecContext(c, `UPDATE ledger_outbox SET status='dead', locked_until=NULL, last_error=$3, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, cl.id, msg)
			return err
		}
		delay := Backoff(cl.attempts)
		delay += time.Duration(rand.Int63n(int64(delay/10) + 1)) // #nosec G404 -- retry jitter only, no security value
		_, err := db.ExecContext(c, `UPDATE ledger_outbox SET status='failed', next_attempt_at=now()+($3 * interval '1 millisecond'), locked_until=NULL, last_error=$4, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
			tenant, cl.id, delay.Milliseconds(), msg)
		return err
	})
}

// ProcessAllTenants runs ProcessOutbox for every active tenant.
func ProcessAllTenants(ctx context.Context) (int, error) {
	var ids []uuid.UUID
	if err := core.WithSystemTx(ctx, func(c context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(c, `SELECT id FROM tenants WHERE status='active'`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	}); err != nil {
		return 0, err
	}
	total := 0
	for _, id := range ids {
		n, err := ProcessOutbox(ctx, id, 100)
		if err != nil {
			core.Log().Error("ledger outbox: tenant run failed", "tenant", id.String(), "err", err.Error())
			continue
		}
		total += n
	}
	return total, nil
}

var jobsOnce sync.Once

// StartJobs starts the ledger outbox worker (idempotent). Interval: PAYROLL_OUTBOX_INTERVAL (default 10s).
// It is safe to run on several instances at once.
func StartJobs(ctx context.Context) {
	jobsOnce.Do(func() {
		every := core.EnvDuration("PAYROLL_OUTBOX_INTERVAL", 10*time.Second)
		if every < time.Second {
			every = time.Second
		}
		go func() {
			t := time.NewTicker(every)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					if _, err := ProcessAllTenants(ctx); err != nil && ctx.Err() == nil {
						core.Log().Error("ledger outbox: sweep failed", "err", err.Error())
					}
				}
			}
		}()
	})
}

// autoStart lets the module run its worker without edits to main.go. Disabled in tests.
func autoStart() {
	if os.Getenv("APP_ENV") == "test" || os.Getenv("PAYROLL_WORKER") == "off" {
		return
	}
	StartJobs(context.Background())
}

// ---------- admin visibility ----------

type outboxOut struct {
	ID          uuid.UUID  `json:"id"`
	EntityID    uuid.UUID  `json:"entity_id"`
	Key         string     `json:"idempotency_key"`
	SourceType  string     `json:"source_type"`
	SourceID    *uuid.UUID `json:"source_id"`
	Status      string     `json:"status"`
	Attempts    int        `json:"attempts"`
	NextAttempt time.Time  `json:"next_attempt_at"`
	LastError   string     `json:"last_error"`
	ExternalID  *string    `json:"external_id"`
	PostedAt    *time.Time `json:"posted_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

// ListOutbox handles GET /admin/payroll/ledger-outbox?status&entity.
func ListOutbox(ctx contractshttp.Context) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	scope, sargs, ok := scopeSQL(ctx, "payroll:read", "entity_id", 2)
	if !ok {
		return core.Fail(ctx, core.ErrForbidden(""))
	}
	args := append([]any{core.TenantID(ctx)}, sargs...)
	q := `SELECT id, entity_id, idempotency_key, source_type, source_id, status, attempts, next_attempt_at, last_error, external_id, posted_at, created_at
		FROM ledger_outbox WHERE tenant_id=$1 AND ` + scope
	if v := ctx.Request().Query("status"); v != "" {
		if !map[string]bool{"pending": true, "processing": true, "posted": true, "failed": true, "dead": true}[v] {
			return core.Fail(ctx, validation("status", "must be pending, processing, posted, failed or dead"))
		}
		args = append(args, v)
		q += ` AND status=$` + strconv.Itoa(len(args))
	}
	if v := ctx.Request().Query("entity"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return core.Fail(ctx, validation("entity", "must be an entity id"))
		}
		args = append(args, id)
		q += ` AND entity_id=$` + strconv.Itoa(len(args))
	}
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, validation("cursor", "is invalid"))
		}
		args = append(args, ts, id)
		q += ` AND (created_at, id) < ($` + strconv.Itoa(len(args)-1) + `,$` + strconv.Itoa(len(args)) + `)`
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, validation("cursor", "is invalid"))
	}
	args = append(args, pq.Limit+1)
	q += ` ORDER BY created_at DESC, id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := dbFor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	out := []outboxOut{}
	for rows.Next() {
		var o outboxOut
		if err := rows.Scan(&o.ID, &o.EntityID, &o.Key, &o.SourceType, &o.SourceID, &o.Status, &o.Attempts, &o.NextAttempt, &o.LastError, &o.ExternalID, &o.PostedAt, &o.CreatedAt); err != nil {
			return core.Fail(ctx, internal(err))
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

// RetryOutbox handles POST /admin/payroll/ledger-outbox/{id}/retry for failed or dead rows.
func RetryOutbox(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Ledger outbox entry")
	if err != nil {
		return core.Fail(ctx, err)
	}
	scope, sargs, ok := scopeSQL(ctx, "payroll:pay", "entity_id", 3)
	if !ok {
		return core.Fail(ctx, core.ErrForbidden(""))
	}
	res, err := dbFor(ctx).ExecContext(ctx, `UPDATE ledger_outbox SET status='pending', attempts=0, next_attempt_at=now(), locked_until=NULL, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 AND status IN ('failed','dead') AND `+scope, append([]any{core.TenantID(ctx), id}, sargs...)...)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, notFound("Failed ledger outbox entry"))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.ledger.retry", ObjectType: "ledger_outbox", ObjectID: id.String()})
	return core.OK(ctx, map[string]any{"id": id, "status": "pending"})
}

type ledgerJournal = ledger.Journal
