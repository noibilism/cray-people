package core_test

// Second security pass (SEC2-xxx). Covers the areas changed after the first audit: the hash chained audit log under
// concurrency, login and session revocation when employment ends, owner protection, the invite flow, and sealed
// idempotency replies. Tests that need a table owner (tamper checks) skip when the test role does not own audit_log.

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

func idemHdr() map[string]string {
	return map[string]string{"Idempotency-Key": "s2-" + testkit.Unique()}
}

// activeEmployeeWithLogin hires a person, completes the invite and returns employee id, email, password.
func activeEmployeeWithLogin(t *testing.T, hr testkit.Tokens) (emp, email string) {
	t.Helper()
	email = newEmail()
	emp = hire(t, hr, email)
	_, tok, st := invite(t, hr, emp)
	require.Equal(t, 200, st)
	require.Equal(t, 200, accept(t, tok, goodPW).Status)
	require.Equal(t, 200, loginStatus(t, email, goodPW))
	return emp, email
}

func terminate(t *testing.T, tk testkit.Tokens, emp string, lastDay time.Time) *testkit.Resp {
	t.Helper()
	// hire() creates a person who starts in five days; make them an established employee first
	tid := testkit.TenantID(t, "cray")
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
		_, err := db.ExecContext(c, `UPDATE employees SET start_date = current_date - 60, status = 'active' WHERE tenant_id=$1 AND id=$2`, tid, emp)
		return err
	}))
	return testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/people/" + emp + "/terminate", Token: tk.Access, Headers: idemHdr(),
		Body: map[string]any{"last_day": lastDay.Format("2006-01-02"), "reason": "resignation"}})
}

// ---------- SEC2-001: ending employment ends the login ----------

func TestTerminationToday_EndsLoginSessionsAndRefresh(t *testing.T) {
	hr := hrAdmin(t)
	emp, email := activeEmployeeWithLogin(t, hr)
	sess := testkit.Login(t, "cray", email, goodPW)
	require.Equal(t, 200, testkit.Do(t, testkit.Req{Path: "/auth/me", Token: sess.Access}).Status)

	r := terminate(t, hr, emp, time.Now().UTC())
	require.Equal(t, 200, r.Status, string(r.Body))

	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/auth/me", Token: sess.Access}).Status, "live session must end with the employment")
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/refresh", Tenant: "cray", Body: map[string]any{"refresh_token": sess.Refresh, "token_delivery": "body"}}).Status)
	require.Equal(t, 401, loginStatus(t, email, goodPW))
	require.Equal(t, "disabled", access(t, hr, emp)["status"])
}

func TestTerminationWithFutureLastDay_KeepsLoginUntilThatDay(t *testing.T) {
	hr := hrAdmin(t)
	emp, email := activeEmployeeWithLogin(t, hr)
	r := terminate(t, hr, emp, time.Now().UTC().AddDate(0, 0, 3))
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, 200, loginStatus(t, email, goodPW), "still employed during the notice period")
	require.Equal(t, "active", access(t, hr, emp)["status"])
}

func TestNoticePeriodRunOut_BlocksSignInRefreshAndSessionWithoutAnyJob(t *testing.T) {
	hr := hrAdmin(t)
	emp, email := activeEmployeeWithLogin(t, hr)
	sess := testkit.Login(t, "cray", email, goodPW)
	tid := testkit.TenantID(t, "cray")
	// the people status transition is lazy (a job or an admin read); simulate "last day passed, nobody has run it"
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
		_, err := db.ExecContext(c, `UPDATE employees SET status='notice', end_date=current_date - 1 WHERE tenant_id=$1 AND id=$2`, tid, emp)
		return err
	}))
	core.InvalidateTenant(tid) // drop the 5 s principal cache like a fresh process would have
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Path: "/auth/me", Token: sess.Access}).Status)
	require.Equal(t, 401, testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/refresh", Tenant: "cray", Body: map[string]any{"refresh_token": sess.Refresh, "token_delivery": "body"}}).Status)
	require.Equal(t, 401, loginStatus(t, email, goodPW))
}

func TestAutoRevokedOffboardingCaseCutsTheLoginToo(t *testing.T) {
	// lifecycle marks access "revoked" when the connected apps are suspended; the login must go with it. The unit under
	// test is the event the lifecycle module now emits, so drive it the way syncEmployeeCases does (no idempotency key).
	hr := hrAdmin(t)
	emp, email := activeEmployeeWithLogin(t, hr)
	tid := testkit.TenantID(t, "cray")
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
		return core.Emit(c, db, tid, core.DomainEvent{Name: "offboarding.access_revoked", ObjectType: "lifecycle_case", ObjectID: uuid.New(), Payload: map[string]any{"employee_id": emp}})
	}))
	require.Equal(t, 401, loginStatus(t, email, goodPW))
}

// ---------- SEC2-004: owner protection and privileged links ----------

func linkUserToNewEmployee(t *testing.T, hr testkit.Tokens, email string) (emp string, uid uuid.UUID) {
	t.Helper()
	emp = hire(t, hr, newEmail())
	tid := testkit.TenantID(t, "cray")
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
		if err := db.QueryRowContext(c, `SELECT id FROM users WHERE tenant_id=$1 AND lower(email)=$2`, tid, strings.ToLower(email)).Scan(&uid); err != nil {
			return err
		}
		// the hire created an invited login for the new person's own email; move the link to the user under test
		if _, err := db.ExecContext(c, `UPDATE users SET employee_id=NULL WHERE tenant_id=$1 AND employee_id=$2`, tid, emp); err != nil {
			return err
		}
		_, err := db.ExecContext(c, `UPDATE users SET employee_id=$3 WHERE tenant_id=$1 AND id=$2`, tid, uid, emp)
		return err
	}))
	return emp, uid
}

func TestOnlyAnOwnerCanEndAnOwnersAccess(t *testing.T) {
	hr := hrAdmin(t)
	owner := testkit.Demo(t, "cray", "owner@cray.test")
	email, _ := testkit.NewUser(t, "cray", "tenant_owner") // a second owner, so the last-owner rule does not decide this test
	emp, uid := linkUserToNewEmployee(t, hr, email)
	tid := testkit.TenantID(t, "cray")
	hrUser := userRows(t, owner, "amina.okafor@cray.test")[0]["id"].(string)
	ownerUser := userRows(t, owner, "owner@cray.test")[0]["id"].(string)
	hrID, ownerID := uuid.MustParse(hrUser), uuid.MustParse(ownerUser)

	ev := func(actor uuid.UUID) error {
		return core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
			return core.Emit(c, db, tid, core.DomainEvent{Name: "offboarding.access_revoked", ObjectType: "employee", ObjectID: uuid.MustParse(emp), ActorID: &actor, Payload: map[string]any{"employee_id": emp}})
		})
	}
	err := ev(hrID)
	require.Error(t, err, "HR must not be able to disable a tenant owner")
	require.Contains(t, err.Error(), "Only a tenant owner")
	require.Equal(t, "active", userRows(t, owner, email)[0]["status"])
	require.NoError(t, ev(ownerID))
	require.Equal(t, "disabled", userRows(t, owner, email)[0]["status"])
	_ = uid
}

func TestPrivilegedLoginIsNotLinkedByAnActorWhoLacksItsPermissions(t *testing.T) {
	hr := hrAdmin(t)                                    // hr_admin does not hold payroll:approve / payroll:pay (finance only)
	owner := testkit.Demo(t, "cray", "owner@cray.test") // owner holds everything
	fin, _ := testkit.NewUser(t, "cray", "finance")

	empByHR := hire(t, hr, fin)
	require.Equal(t, "none", access(t, hr, empByHR)["status"], "SEC2-004: HR cannot attach a finance login to an employee record")
	_, _, st := invite(t, hr, empByHR)
	require.Equal(t, 409, st, "and cannot invite it either")
	require.Len(t, userRows(t, owner, fin), 1)

	fin2, _ := testkit.NewUser(t, "cray", "finance")
	empByOwner := hire(t, owner, fin2)
	require.Equal(t, "active", access(t, owner, empByOwner)["status"], "an actor who holds every permission of the login may link it")
}

// ---------- SEC2-002 / SEC2-003: idempotency replies are sealed, invite delivery ----------

func TestInviteRequiresAKeyAndTheStoredReplyIsSealed(t *testing.T) {
	hr := hrAdmin(t)
	email := newEmail()
	emp := hire(t, hr, email)

	noKey := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/people/" + emp + "/invite", Token: hr.Access, Body: map[string]any{}})
	require.Equal(t, 400, noKey.Status, "rotating a login credential needs an Idempotency-Key")

	h := idemHdr()
	first := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/people/" + emp + "/invite", Token: hr.Access, Headers: h, Body: map[string]any{}})
	require.Equal(t, 200, first.Status, string(first.Body))
	link, _ := first.Data()["invite_link"].(string)
	require.NotEmpty(t, link)
	secret := strings.TrimPrefix(link[strings.Index(link, "token=")+6:], "")
	require.NotEmpty(t, secret)

	replay := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/people/" + emp + "/invite", Token: hr.Access, Headers: h, Body: map[string]any{}})
	require.Equal(t, 200, replay.Status)
	require.Equal(t, "true", replay.Header.Get("Idempotent-Replayed"))
	require.JSONEq(t, string(first.Body), string(replay.Body), "a replay returns the same reply")

	tid := testkit.TenantID(t, "cray")
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(c, `SELECT response_body FROM idempotency_keys WHERE tenant_id=$1 AND scope LIKE $2`, tid, "%/invite%")
		if err != nil {
			return err
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			var b []byte
			if err := rows.Scan(&b); err != nil {
				return err
			}
			n++
			require.NotContains(t, string(b), "accept-invite", "stored reply must not hold the plaintext link")
			require.NotContains(t, string(b), "invite_link")
			require.True(t, strings.HasPrefix(string(b), "enc:v1:"), "sealed with the tenant key")
		}
		require.Positive(t, n)
		return rows.Err()
	}))
}

type captureMailer struct {
	mu   sync.Mutex
	sent []core.Message
}

func (c *captureMailer) Send(_ context.Context, m core.Message) error {
	c.mu.Lock()
	c.sent = append(c.sent, m)
	c.mu.Unlock()
	return nil
}

func TestInviteIsEmailedNotShownToTheAdminWhenARealMailerIsConfigured(t *testing.T) {
	hr := hrAdmin(t)
	email := newEmail()
	emp := hire(t, hr, email)

	prev := core.Mail()
	cm := &captureMailer{}
	core.SetMailer(cm)
	defer core.SetMailer(prev)

	r := testkit.Do(t, testkit.Req{Method: "POST", Path: "/admin/people/" + emp + "/invite", Token: hr.Access, Headers: idemHdr(), Body: map[string]any{}})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.NotContains(t, string(r.Body), "accept-invite", "SEC2-003: the inviting admin never sees the link")
	require.NotContains(t, string(r.Body), "token=")
	require.Equal(t, email, r.Data()["sent_to"])
	require.Len(t, cm.sent, 1)
	require.Equal(t, email, cm.sent[0].To)

	u, err := url.Parse(strings.TrimSpace(cm.sent[0].Body[strings.Index(cm.sent[0].Body, "http"):]))
	if err != nil || u.Query().Get("token") == "" { // the link is on its own line
		line := cm.sent[0].Body[strings.Index(cm.sent[0].Body, "http"):]
		line = strings.SplitN(line, "\n", 2)[0]
		u, err = url.Parse(line)
	}
	require.NoError(t, err)
	core.SetMailer(prev)
	require.Equal(t, 200, accept(t, u.Query().Get("token"), goodPW).Status, "the emailed link works exactly once")
	require.Equal(t, 400, accept(t, u.Query().Get("token"), goodPW).Status)
}

// ---------- audit chain: concurrency and tamper detection ----------

func chainTenant(t *testing.T) uuid.UUID {
	t.Helper()
	// a tenant of its own would be ideal; the cray fixture tenant is shared, so the tests only look at the rows they add
	return testkit.TenantID(t, "cray")
}

func verifyChain(t *testing.T, tid uuid.UUID) core.VerifyResult {
	t.Helper()
	var res core.VerifyResult
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
		var err error
		res, err = core.Audit.Verify(c, db, tid)
		return err
	}))
	return res
}

func TestAuditChainStaysIntactUnderConcurrentWriters(t *testing.T) {
	tid := chainTenant(t)
	base := verifyChain(t, tid)
	require.True(t, base.OK, base.Reason)

	const writers, perWriter = 16, 6
	var wg sync.WaitGroup
	errs := make(chan error, writers*perWriter)
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWriter; i++ {
				// half the writers use the in-transaction path (written just before COMMIT), half the standalone path
				var err error
				if w%2 == 0 {
					err = core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
						return core.Audit.Record(c, core.AuditEvent{TenantID: tid, Action: "test.chain.concurrent", ObjectType: "t", ObjectID: fmt.Sprintf("%d-%d", w, i),
							After: map[string]any{"w": w, "i": i}})
					})
				} else {
					err = core.Audit.Record(context.Background(), core.AuditEvent{TenantID: tid, Action: "test.chain.concurrent", ObjectType: "t", ObjectID: fmt.Sprintf("%d-%d", w, i),
						Result: core.ResultFailure})
				}
				errs <- err
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	after := verifyChain(t, tid)
	require.True(t, after.OK, "chain must verify after concurrent appends: %s at seq %d", after.Reason, after.BrokenSeq)
	require.Equal(t, base.Checked+writers*perWriter, after.Checked, "every event landed exactly once, no gaps and no forks")
	require.Equal(t, base.HeadSeq+int64(writers*perWriter), after.HeadSeq)
}

func TestAuditEventsOfARolledBackRequestLeaveNoRowAndNoGap(t *testing.T) {
	tid := chainTenant(t)
	base := verifyChain(t, tid)
	err := core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
		require.NoError(t, core.Audit.Record(c, core.AuditEvent{TenantID: tid, Action: "test.chain.rolledback"}))
		return fmt.Errorf("handler failed")
	})
	require.Error(t, err)
	after := verifyChain(t, tid)
	require.True(t, after.OK, after.Reason)
	require.Equal(t, base.HeadSeq, after.HeadSeq)
}

func tamper(t *testing.T, tid uuid.UUID, stmts ...string) {
	t.Helper()
	err := core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
		if _, err := db.ExecContext(c, `ALTER TABLE audit_log DISABLE TRIGGER audit_log_no_update_delete`); err != nil {
			return err
		}
		for _, s := range stmts {
			if _, err := db.ExecContext(c, s, tid); err != nil {
				return err
			}
		}
		_, err := db.ExecContext(c, `ALTER TABLE audit_log ENABLE TRIGGER audit_log_no_update_delete`)
		return err
	})
	if err != nil {
		t.Skipf("the test role does not own audit_log, tamper check skipped: %v", err)
	}
}

func TestAuditTamperingIsDetected(t *testing.T) {
	tid := chainTenant(t)
	for i := 0; i < 4; i++ {
		require.NoError(t, core.Audit.Record(context.Background(), core.AuditEvent{TenantID: tid, Action: "test.chain.tamper", Result: core.ResultFailure, After: map[string]any{"i": i}}))
	}
	require.True(t, verifyChain(t, tid).OK)
	head := verifyChain(t, tid).HeadSeq

	t.Run("edited payload", func(t *testing.T) {
		tamper(t, tid, fmt.Sprintf(`UPDATE audit_log SET payload = replace(payload, '"i"', '"j"') WHERE tenant_id = $1 AND seq = %d`, head-2))
		r := verifyChain(t, tid)
		require.False(t, r.OK)
		require.Equal(t, head-2, r.BrokenSeq)
		require.Contains(t, r.Reason, "does not match its hash")
		tamper(t, tid, fmt.Sprintf(`UPDATE audit_log SET payload = replace(payload, '"j"', '"i"') WHERE tenant_id = $1 AND seq = %d`, head-2))
		require.True(t, verifyChain(t, tid).OK, "restoring the bytes restores the chain")
	})
	t.Run("edited actor", func(t *testing.T) {
		tamper(t, tid, fmt.Sprintf(`UPDATE audit_log SET actor_label = 'someone else' WHERE tenant_id = $1 AND seq = %d`, head-1))
		r := verifyChain(t, tid)
		require.False(t, r.OK)
		require.Equal(t, head-1, r.BrokenSeq)
		tamper(t, tid, fmt.Sprintf(`UPDATE audit_log SET actor_label = '' WHERE tenant_id = $1 AND seq = %d`, head-1))
	})
	t.Run("deleted middle row leaves a gap", func(t *testing.T) {
		// move the row aside instead of destroying it so the shared fixture can be repaired
		var saved auditRowCopy
		require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
			return db.QueryRowContext(c, `SELECT id, occurred_at, actor_type, actor_label, action, object_type, object_id, ip, user_agent, result, sensitive, request_id, payload, prev_hash, hash
				FROM audit_log WHERE tenant_id=$1 AND seq=$2`, tid, head-1).Scan(&saved.id, &saved.at, &saved.actorType, &saved.actorLabel, &saved.action, &saved.objType, &saved.objID, &saved.ip, &saved.ua, &saved.result, &saved.sens, &saved.req, &saved.payload, &saved.prev, &saved.hash)
		}))
		tamper(t, tid, fmt.Sprintf(`DELETE FROM audit_log WHERE tenant_id = $1 AND seq = %d`, head-1))
		r := verifyChain(t, tid)
		require.False(t, r.OK)
		require.Contains(t, r.Reason, "sequence gap")
		require.NoError(t, core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
			if _, err := db.ExecContext(c, `ALTER TABLE audit_log DISABLE TRIGGER audit_log_no_update_delete`); err != nil {
				return err
			}
			_, err := db.ExecContext(c, `INSERT INTO audit_log (id, tenant_id, seq, occurred_at, actor_type, actor_label, action, object_type, object_id, ip, user_agent, result, sensitive, request_id, payload, prev_hash, hash)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`, saved.id, tid, head-1, saved.at, saved.actorType, saved.actorLabel, saved.action, saved.objType, saved.objID, saved.ip, saved.ua, saved.result, saved.sens, saved.req, saved.payload, saved.prev, saved.hash)
			if err != nil {
				return err
			}
			_, err = db.ExecContext(c, `ALTER TABLE audit_log ENABLE TRIGGER audit_log_no_update_delete`)
			return err
		}))
		require.True(t, verifyChain(t, tid).OK, "row restored byte for byte")
	})
	t.Run("the application role cannot rewrite history", func(t *testing.T) {
		err := core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
			_, err := db.ExecContext(c, `UPDATE audit_log SET action = 'x' WHERE tenant_id = $1`, tid)
			return err
		})
		require.Error(t, err, "the append-only trigger blocks UPDATE")
		err = core.WithTenantTx(context.Background(), tid, func(c context.Context, db core.DBTX) error {
			_, err := db.ExecContext(c, `DELETE FROM audit_log WHERE tenant_id = $1`, tid)
			return err
		})
		require.Error(t, err, "the append-only trigger blocks DELETE")
	})
}

type auditRowCopy struct {
	id                                                    uuid.UUID
	at                                                    time.Time
	actorType, actorLabel, action, objType, objID, ip, ua string
	result, req, payload, prev, hash                      string
	sens                                                  bool
}

var _ = sql.ErrNoRows
