package payroll_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/lib/payengine"
	"crayhr/app/modules/payroll"
	"crayhr/app/modules/payroll/ledger"
)

type fakeLedger struct {
	mu    sync.Mutex
	calls []ledger.Journal
	fail  error
	seen  map[string]string
}

func (f *fakeLedger) Name() string { return "fake" }
func (f *fakeLedger) PostJournal(_ context.Context, _ ledger.Ref, j ledger.Journal) (ledger.PostResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, j)
	if f.fail != nil {
		return ledger.PostResult{}, f.fail
	}
	if f.seen == nil {
		f.seen = map[string]string{}
	}
	id, replay := f.seen[j.IdempotencyKey]
	if !replay {
		id = "tx-" + j.IdempotencyKey
		f.seen[j.IdempotencyKey] = id
	}
	return ledger.PostResult{ID: id, Replayed: replay}, nil
}
func (f *fakeLedger) GetBalance(context.Context, ledger.Ref, string, string) (ledger.Balance, error) {
	return ledger.Balance{}, nil
}
func (f *fakeLedger) Reverse(context.Context, ledger.Ref, string, string) (ledger.PostResult, error) {
	return ledger.PostResult{}, nil
}

func journal(key string, amount int64) *payengine.Journal {
	return &payengine.Journal{IdempotencyKey: key, Description: "test", Date: time.Now(), Postings: []payengine.Posting{
		{Account: payengine.AccountNetPayable, Side: payengine.Debit, Amount: payengine.M(amount, "CAD")},
		{Account: payengine.CashAccount("main"), Side: payengine.Credit, Amount: payengine.M(amount, "CAD")},
	}}
}

func TestPostJournalIsIdempotent(t *testing.T) {
	f := entityFx(t, "UVA")
	key := "test-journal-" + uniq()
	id1, err := postViaTx(t, f.entity, journal(key, 5000))
	require.NoError(t, err)
	id2, err := postViaTx(t, f.entity, journal(key, 5000))
	require.NoError(t, err)
	require.Equal(t, id1, id2, "same key and same journal returns the existing outbox row")
	_, err = postViaTx(t, f.entity, journal(key, 7000))
	require.ErrorIs(t, err, payroll.ErrJournalConflict, "same key with a different journal is refused")
	_, err = postViaTx(t, f.entity, &payengine.Journal{IdempotencyKey: "unbalanced-" + key, Postings: []payengine.Posting{{Account: "a", Side: payengine.Debit, Amount: payengine.M(1, "CAD")}}})
	require.Error(t, err)
	require.EqualValues(t, 1, scalar[int64](t, `SELECT count(*) FROM ledger_outbox WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID(t), key))
}

func TestOutboxWorkerPostsRetriesAndGoesDead(t *testing.T) {
	a := who(t)
	f := entityFx(t, "UVA")
	exec(t, `UPDATE ledger_outbox SET status='posted' WHERE tenant_id=$1 AND status IN ('pending','failed','processing')`, tenantID(t))
	fl := &fakeLedger{}
	payroll.SetLedgerProvider(fl)
	t.Cleanup(func() { payroll.SetLedgerProvider(nil) })

	// success path
	okKey := "worker-ok-" + uniq()
	_, err := postViaTx(t, f.entity, journal(okKey, 1000))
	require.NoError(t, err)
	n, err := payroll.ProcessOutbox(context.Background(), tenantID(t), 50)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Equal(t, "posted", scalar[string](t, `SELECT status FROM ledger_outbox WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID(t), okKey))
	require.Equal(t, "tx-"+okKey, scalar[string](t, `SELECT external_id FROM ledger_outbox WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID(t), okKey))
	n, _ = payroll.ProcessOutbox(context.Background(), tenantID(t), 50)
	require.Zero(t, n, "posted rows are not processed again")

	// transient failure: backs off, then succeeds on retry
	failKey := "worker-fail-" + uniq()
	_, err = postViaTx(t, f.entity, journal(failKey, 1000))
	require.NoError(t, err)
	fl.fail = errors.New("ledger unavailable")
	_, err = payroll.ProcessOutbox(context.Background(), tenantID(t), 50)
	require.NoError(t, err)
	require.Equal(t, "failed", scalar[string](t, `SELECT status FROM ledger_outbox WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID(t), failKey))
	require.Equal(t, "ledger unavailable", scalar[string](t, `SELECT last_error FROM ledger_outbox WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID(t), failKey))
	require.True(t, scalar[bool](t, `SELECT next_attempt_at > now() + interval '20 seconds' FROM ledger_outbox WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID(t), failKey))
	n, _ = payroll.ProcessOutbox(context.Background(), tenantID(t), 50)
	require.Zero(t, n, "a backed off row is not due yet")
	fl.fail = nil
	exec(t, `UPDATE ledger_outbox SET next_attempt_at=now() WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID(t), failKey)
	n, _ = payroll.ProcessOutbox(context.Background(), tenantID(t), 50)
	require.Equal(t, 1, n)
	require.Equal(t, "posted", scalar[string](t, `SELECT status FROM ledger_outbox WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID(t), failKey))

	// permanent rejection: dead at once, visible and retryable by finance
	deadKey := "worker-dead-" + uniq()
	_, err = postViaTx(t, f.entity, journal(deadKey, 1000))
	require.NoError(t, err)
	fl.fail = ledger.ErrRejected
	_, _ = payroll.ProcessOutbox(context.Background(), tenantID(t), 50)
	require.Equal(t, "dead", scalar[string](t, `SELECT status FROM ledger_outbox WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID(t), deadKey))
	dead := scalar[string](t, `SELECT id::text FROM ledger_outbox WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID(t), deadKey)
	l := ok(t, get(t, "/admin/payroll/ledger-outbox?status=dead&limit=100", a.fin.Access), 200)
	require.Contains(t, string(l.Body), dead)
	ok(t, get(t, "/admin/payroll/ledger-outbox?status=bogus", a.fin.Access), 422)
	ok(t, get(t, "/admin/payroll/ledger-outbox?entity=nope", a.fin.Access), 422)
	ok(t, get(t, "/admin/payroll/ledger-outbox", a.emp.Access), 403)
	require.NotContains(t, string(ok(t, get(t, "/admin/payroll/ledger-outbox?limit=100", a.acme.Access), 200).Body), dead)
	ok(t, post(t, "/admin/payroll/ledger-outbox/"+dead+"/retry", a.hr.Access, nil), 403)
	ok(t, post(t, "/admin/payroll/ledger-outbox/"+dead+"/retry", a.acme.Access, nil), 404)
	ok(t, post(t, "/admin/payroll/ledger-outbox/"+dead+"/retry", a.fin.Access, nil), 200)
	ok(t, post(t, "/admin/payroll/ledger-outbox/"+dead+"/retry", a.fin.Access, nil), 404)
	fl.fail = nil
	n, _ = payroll.ProcessOutbox(context.Background(), tenantID(t), 50)
	require.Equal(t, 1, n)
	require.Equal(t, "posted", scalar[string](t, `SELECT status FROM ledger_outbox WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID(t), deadKey))
}

func TestOutboxClaimsAreExclusive(t *testing.T) {
	f := entityFx(t, "UVA")
	exec(t, `UPDATE ledger_outbox SET status='posted' WHERE tenant_id=$1 AND status IN ('pending','failed','processing')`, tenantID(t))
	fl := &fakeLedger{}
	payroll.SetLedgerProvider(fl)
	t.Cleanup(func() { payroll.SetLedgerProvider(nil) })
	for i := 0; i < 12; i++ {
		_, err := postViaTx(t, f.entity, journal("claim-"+uniq(), 100))
		require.NoError(t, err)
	}
	var wg sync.WaitGroup
	total := make([]int, 4)
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			n, err := payroll.ProcessOutbox(context.Background(), tenantID(t), 5)
			if err != nil {
				t.Error(err)
			}
			total[w] = n
		}(w)
	}
	wg.Wait()
	sum := 0
	for _, n := range total {
		sum += n
	}
	require.Equal(t, 12, sum)
	require.Len(t, fl.calls, 12, "every journal is posted exactly once even with parallel workers")
}

func TestApproveAndPayQueueJournalsThatTheWorkerPosts(t *testing.T) {
	a := who(t)
	f := entityFx(t, "UVA")
	fl := &fakeLedger{}
	payroll.SetLedgerProvider(fl)
	t.Cleanup(func() { payroll.SetLedgerProvider(nil) })
	id := newRun(t, a.owner.Access, f, "2031-10")
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)
	ap := ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 200)
	js := ap.Data()["journals"].([]any)
	require.Len(t, js, 1)
	require.Equal(t, "accrual", str(js[0].(map[string]any), "kind"))
	require.Equal(t, "pending", str(js[0].(map[string]any), "status"))
	ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 200)
	_, err := payroll.ProcessOutbox(context.Background(), tenantID(t), 100)
	require.NoError(t, err)
	d := ok(t, get(t, runPath(id, ""), a.fin.Access), 200)
	js = d.Data()["journals"].([]any)
	require.Len(t, js, 2)
	for _, j := range js {
		require.Equal(t, "posted", str(j.(map[string]any), "status"))
	}
	ok(t, post(t, runPath(id, "/reverse"), a.owner.Access, map[string]any{"reason": "Reversal with journals"}), 200)
	d = ok(t, get(t, runPath(id, ""), a.fin.Access), 200)
	kinds := map[string]bool{}
	for _, j := range d.Data()["journals"].([]any) {
		kinds[str(j.(map[string]any), "kind")] = true
	}
	require.True(t, kinds["accrual_reversal"] && kinds["payout_reversal"], "a reversal mirrors both journals")
}
