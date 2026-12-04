package payroll

import (
	"context"
	"database/sql"
	"sync/atomic"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/bankacct"
)

type countingDB struct {
	core.DBTX
	n *atomic.Int64
}

func (c countingDB) ExecContext(ctx context.Context, q string, a ...any) (sql.Result, error) {
	c.n.Add(1)
	return c.DBTX.ExecContext(ctx, q, a...)
}

func (c countingDB) QueryContext(ctx context.Context, q string, a ...any) (*sql.Rows, error) {
	c.n.Add(1)
	return c.DBTX.QueryContext(ctx, q, a...)
}

func (c countingDB) QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row {
	c.n.Add(1)
	return c.DBTX.QueryRowContext(ctx, q, a...)
}

// CountQueries runs fn and returns how many statements the payroll handlers issued meanwhile.
// Tests using it must not run in parallel.
func CountQueries(fn func()) int64 {
	var n atomic.Int64
	orig := dbFor
	dbFor = func(ctx context.Context) core.DBTX { return countingDB{orig(ctx), &n} }
	defer func() { dbFor = orig }()
	fn()
	return n.Load()
}

// Exported seams for the external test package.
var (
	SignFileToken   = signFileToken
	VerifyFileToken = verifyFileToken
)

// EncryptProfileForTest returns the encrypted salary blob and the encrypted account number (as stored in
// employee_bank_accounts) of a synthetic profile.
func EncryptProfileForTest(tenant uuid.UUID, gross int64, account string) (pay, bank string, err error) {
	pay, err = encryptSecrets(tenant, paySecrets{GrossMinor: gross})
	if err != nil {
		return "", "", err
	}
	bank, err = core.Svc().Crypto.EncryptString(tenant, bankacct.Label, account)
	return pay, bank, err
}

// SeedRunForTest creates one seeded run of an entity in the given state (a throwaway period).
func SeedRunForTest(ctx context.Context, db core.DBTX, tenant uuid.UUID, entityCode, period, target string) (uuid.UUID, error) {
	var e seedEntity
	if err := db.QueryRowContext(ctx, `SELECT en.id, en.code, en.name, en.country, g.currency, g.id FROM entities en JOIN payroll_pay_groups g ON g.tenant_id=en.tenant_id AND g.entity_id=en.id
		WHERE en.tenant_id=$1 AND en.code=$2 AND g.code='MONTHLY'`, tenant, entityCode).Scan(&e.id, &e.code, &e.name, &e.country, &e.currency, &e.groupID); err != nil {
		return uuid.Nil, err
	}
	var maker uuid.UUID
	if err := db.QueryRowContext(ctx, `SELECT id FROM users WHERE tenant_id=$1 ORDER BY email LIMIT 1`, tenant).Scan(&maker); err != nil {
		return uuid.Nil, err
	}
	return seedOneRun(ctx, db, tenant, &e, period, maker, maker, target, 10000)
}

// EncryptLegacyBankForTest encrypts an account number the way the old pay profile column did (before the single
// source of truth), to test the one-time adoption.
func EncryptLegacyBankForTest(tenant uuid.UUID, account string) (string, error) {
	return encryptBank(tenant, labelBank, account)
}
