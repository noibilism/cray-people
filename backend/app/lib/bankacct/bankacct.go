// Package bankacct is the single source of truth for an employee's bank account and the hold that applies to a
// changed account. People (HR, self-service change requests) and payroll (pay profiles, run calculation, payment
// files, payouts) all go through this package, so the account a payout uses can never drift from the one the
// people record shows, and no path can use an account before its effective date.
//
// Rules:
//   - Every new or changed account gets effective_from = today + HoldWorkingDays working days (Monday to Friday,
//     skipping the tenant's public holidays for the employee's country). Rows with a NULL effective_from have no
//     hold (accounts that existed before the hold was introduced and seed data).
//   - The account a payout may use on date D is the row with the latest effective date that is on or before D
//     (ties: newest created). A newer change only wins once it is effective; until then the previous effective
//     account is used. When there is no effective account at all, nothing may be paid.
//   - The account name must contain at least two of the employee's name parts, on every path that sets an account.
package bankacct

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// HoldWorkingDays is how many working days a new or changed account waits before a payout may use it.
const HoldWorkingDays = 3

// Label is the encryption label bound to employee_bank_accounts.account_number_enc.
const Label = "people.bank.account"

// Account is one row of employee_bank_accounts.
type Account struct {
	ID          uuid.UUID
	EmployeeID  uuid.UUID
	BankCode    string
	BankName    string
	AccountName string
	Enc         string // encrypted account number; never log or return it
	Last4       string
	Currency    string
	Status      string
	Source      string
	// EffectiveFrom is the first day a payout may use the account. Nil means no hold.
	EffectiveFrom *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Day truncates t to a UTC calendar date.
func Day(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// Today is the current UTC date.
func Today() time.Time { return Day(time.Now()) }

// EffectiveOn reports whether a payout may use the account on day d.
func (a *Account) EffectiveOn(d time.Time) bool { return !OnHold(a.EffectiveFrom, d) }

// OnHold reports whether an account with this effective date is still held on day asOf.
func OnHold(eff *time.Time, asOf time.Time) bool {
	return eff != nil && Day(*eff).After(Day(asOf))
}

// ---------- working days ----------

// IsWorkingDay is true for Monday to Friday that are not in holidays.
func IsWorkingDay(d time.Time, holidays map[time.Time]bool) bool {
	d = Day(d)
	if wd := d.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return false
	}
	return !holidays[d]
}

// AddWorkingDays returns the date n working days after from. holidays may be nil (Monday to Friday only).
func AddWorkingDays(from time.Time, n int, holidays map[time.Time]bool) time.Time {
	d := Day(from)
	for n > 0 {
		d = d.AddDate(0, 0, 1)
		if IsWorkingDay(d, holidays) {
			n--
		}
	}
	return d
}

// holidaysBetween loads the tenant's public holidays for a country (the per tenant public_holidays table that
// time off maintains). An unknown country has none.
func holidaysBetween(ctx context.Context, db core.DBTX, tenant uuid.UUID, country string, from, to time.Time) (map[time.Time]bool, error) {
	out := map[time.Time]bool{}
	if strings.TrimSpace(country) == "" {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT holiday_date FROM public_holidays WHERE tenant_id=$1 AND country=$2 AND holiday_date BETWEEN $3::date AND $4::date`,
		tenant, strings.ToUpper(strings.TrimSpace(country)), Day(from).Format("2006-01-02"), Day(to).Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d time.Time
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		out[Day(d)] = true
	}
	return out, rows.Err()
}

// EffectiveDateFor returns the date a change made on day from becomes usable for an employee of country.
func EffectiveDateFor(ctx context.Context, db core.DBTX, tenant uuid.UUID, country string, from time.Time) (time.Time, error) {
	hol, err := holidaysBetween(ctx, db, tenant, country, from, from.AddDate(0, 0, 8*HoldWorkingDays+14))
	if err != nil {
		return time.Time{}, err
	}
	return AddWorkingDays(from, HoldWorkingDays, hol), nil
}

// ---------- reading: the one effective-account function ----------

const cols = `id, employee_id, bank_code, bank_name, account_name, account_number_enc, account_last4, currency, status, source, effective_from, created_at, updated_at`

func scan(r interface{ Scan(...any) error }) (Account, error) {
	var a Account
	var eff sql.NullTime
	if err := r.Scan(&a.ID, &a.EmployeeID, &a.BankCode, &a.BankName, &a.AccountName, &a.Enc, &a.Last4, &a.Currency, &a.Status, &a.Source, &eff, &a.CreatedAt, &a.UpdatedAt); err != nil {
		return a, err
	}
	if eff.Valid {
		d := Day(eff.Time)
		a.EffectiveFrom = &d
	}
	return a, nil
}

// Resolution is what an employee's bank record says on one day.
type Resolution struct {
	// Effective is the account a payout may use on the day (nil when there is none).
	Effective *Account
	// Pending is the newest account that is not effective yet on the day (nil when none): a change in its hold window.
	Pending *Account
	// HasAny is true when the employee has at least one account row.
	HasAny bool
}

// Resolve picks the effective and the pending account out of rows for day asOf. It is the single rule: the
// effective account is the one with the latest effective date on or before asOf (ties, newest created).
func Resolve(rows []Account, asOf time.Time) Resolution {
	res := Resolution{HasAny: len(rows) > 0}
	asOf = Day(asOf)
	less := func(a, b *Account) bool { // true when a ranks above b
		ae, be := rank(a), rank(b)
		if !ae.Equal(be) {
			return ae.After(be)
		}
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.After(b.CreatedAt)
		}
		return a.ID.String() > b.ID.String()
	}
	for i := range rows {
		a := &rows[i]
		if a.EffectiveOn(asOf) {
			if res.Effective == nil || less(a, res.Effective) {
				res.Effective = a
			}
		} else if res.Pending == nil || less(a, res.Pending) {
			res.Pending = a
		}
	}
	return res
}

// rank orders accounts: no hold date sorts before every dated account.
func rank(a *Account) time.Time {
	if a.EffectiveFrom == nil {
		return time.Time{}
	}
	return *a.EffectiveFrom
}

// Resolve loads one employee's accounts and resolves them for day asOf.
func ResolveEmployee(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID, asOf time.Time) (Resolution, error) {
	m, err := ResolveMany(ctx, db, tenant, []uuid.UUID{emp}, asOf)
	if err != nil {
		return Resolution{}, err
	}
	return m[emp], nil
}

// ResolveMany resolves many employees with one query (payroll runs).
func ResolveMany(ctx context.Context, db core.DBTX, tenant uuid.UUID, emps []uuid.UUID, asOf time.Time) (map[uuid.UUID]Resolution, error) {
	out := make(map[uuid.UUID]Resolution, len(emps))
	if len(emps) == 0 {
		return out, nil
	}
	ids := make([]string, len(emps))
	for i, e := range emps {
		ids[i] = e.String()
	}
	rows, err := db.QueryContext(ctx, `SELECT `+cols+` FROM employee_bank_accounts WHERE tenant_id=$1 AND employee_id = ANY($2::uuid[])`, tenant, "{"+strings.Join(ids, ",")+"}")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	by := map[uuid.UUID][]Account{}
	for rows.Next() {
		a, err := scan(rows)
		if err != nil {
			return nil, err
		}
		by[a.EmployeeID] = append(by[a.EmployeeID], a)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, e := range emps {
		out[e] = Resolve(by[e], asOf)
	}
	return out, nil
}

// Latest returns the newest account of an employee, whether effective or not (the one the employee record shows).
func Latest(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID) (*Account, error) {
	a, err := scan(db.QueryRowContext(ctx, `SELECT `+cols+` FROM employee_bank_accounts WHERE tenant_id=$1 AND employee_id=$2 ORDER BY created_at DESC, id DESC LIMIT 1`, tenant, emp))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// Decrypt returns the account number of an account (callers must never log or return it).
func Decrypt(tenant uuid.UUID, a *Account) (string, error) {
	return core.Svc().Crypto.DecryptString(tenant, Label, a.Enc)
}

// Mask renders the masked number shown in screens.
func Mask(last4 string) string {
	if last4 == "" {
		return ""
	}
	return "****" + last4
}

// ---------- name check ----------

func nameTokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, f := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127) }) {
		if len([]rune(f)) >= 2 {
			out[f] = true
		}
	}
	return out
}

// NameMatches is the account name check: the account holder must be the employee. At least two of the employee's
// name parts must appear in the account name (one when the employee has only one part; no names known: pass).
func NameMatches(accountName string, employeeNames ...string) bool {
	have := nameTokens(accountName)
	want := map[string]bool{}
	for _, n := range employeeNames {
		for t := range nameTokens(n) {
			want[t] = true
		}
	}
	if len(want) == 0 {
		return true
	}
	need := 2
	if len(want) < 2 {
		need = len(want)
	}
	hits := 0
	for t := range want {
		if have[t] {
			hits++
		}
	}
	return hits >= need
}

// Holder is the employee data the checks need.
type Holder struct {
	First, Last, Preferred, Legal, Country, Currency string
}

// LoadHolder reads the names of an employee (legal name from the profile when recorded).
func LoadHolder(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID) (*Holder, error) {
	var h Holder
	var pref, legal sql.NullString
	err := db.QueryRowContext(ctx, `SELECT e.first_name, e.last_name, e.preferred_name, e.country, e.pay_currency, p.legal_name
		FROM employees e LEFT JOIN employee_profiles p ON p.tenant_id=e.tenant_id AND p.employee_id=e.id
		WHERE e.tenant_id=$1 AND e.id=$2`, tenant, emp).Scan(&h.First, &h.Last, &pref, &h.Country, &h.Currency, &legal)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, core.ErrNotFound("Employee")
	}
	if err != nil {
		return nil, err
	}
	h.Preferred, h.Legal = pref.String, legal.String
	return &h, nil
}

// Name is the display name of the holder.
func (h *Holder) Name() string { return strings.TrimSpace(h.First + " " + h.Last) }

// CheckName rejects an account name that does not belong to the employee.
func (h *Holder) CheckName(accountName string) error {
	if !NameMatches(accountName, h.First, h.Last, h.Preferred, h.Legal) {
		return core.ErrValidation(map[string]string{"account_name": "does not match the employee's name (" + h.Name() + ")"})
	}
	return nil
}

// ---------- writing ----------

// Input is a requested account.
type Input struct {
	BankCode      string
	BankName      string
	AccountName   string
	AccountNumber string
	Currency      string
	Source        string // hr, self_request, import, seed
}

// Normalise validates and cleans an account number.
func Normalise(s string) (string, error) {
	s = strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(s))
	if len(s) < 6 || len(s) > 34 {
		return "", core.ErrValidation(map[string]string{"account_number": "must be 6 to 34 letters or digits"})
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'A' && r <= 'Z') {
			return "", core.ErrValidation(map[string]string{"account_number": "must contain only letters and digits"})
		}
	}
	return s, nil
}

func clean(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return s
}

func last4(s string) string {
	r := []rune(s)
	if len(r) <= 4 {
		return string(r)
	}
	return string(r[len(r)-4:])
}

// Change is the outcome of Set.
type Change struct {
	Account *Account
	// HeldUntil is the effective date of the new account (always set: every change is held).
	HeldUntil time.Time
	// PriorEffective is true when an account that stays in use until HeldUntil exists.
	PriorEffective bool
}

// Set records a new account for an employee. It is the only way an account is written. It enforces the account
// name check, supersedes the previous active row (kept for history, and still used by payroll until the new
// account takes effect), applies the hold and writes the audit entry. The caller handles any people-side audit.
func Set(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID, in Input, by *uuid.UUID) (*Change, error) {
	number, err := Normalise(in.AccountNumber)
	if err != nil {
		return nil, err
	}
	bankName, accountName := clean(in.BankName, 120), clean(in.AccountName, 120)
	if bankName == "" {
		return nil, core.ErrValidation(map[string]string{"bank_name": "is required"})
	}
	if accountName == "" {
		return nil, core.ErrValidation(map[string]string{"account_name": "is required"})
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if len(currency) != 3 {
		return nil, core.ErrValidation(map[string]string{"currency": "must be a 3 letter currency code"})
	}
	holder, err := LoadHolder(ctx, db, tenant, emp)
	if err != nil {
		return nil, err
	}
	if err := holder.CheckName(accountName); err != nil {
		return nil, err
	}
	code := clean(in.BankCode, 12)
	if code == "" {
		code = CodeFor(bankName)
	}
	source := in.Source
	if source == "" {
		source = "hr"
	}
	enc, err := core.Svc().Crypto.EncryptString(tenant, Label, number)
	if err != nil {
		return nil, err
	}
	today := Today()
	eff, err := EffectiveDateFor(ctx, db, tenant, holder.Country, today)
	if err != nil {
		return nil, err
	}
	before, err := ResolveEmployee(ctx, db, tenant, emp, today)
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `UPDATE employee_bank_accounts SET status='superseded', superseded_at=now(), updated_at=now() WHERE tenant_id=$1 AND employee_id=$2 AND status='active'`, tenant, emp); err != nil {
		return nil, err
	}
	var creator any
	if by != nil && *by != uuid.Nil {
		creator = *by
	}
	a, err := scan(db.QueryRowContext(ctx, `INSERT INTO employee_bank_accounts (tenant_id, employee_id, bank_code, bank_name, account_name, account_number_enc, account_last4, currency, source, created_by, effective_from)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING `+cols, tenant, emp, code, bankName, accountName, enc, last4(number), currency, source, creator, eff))
	if err != nil {
		return nil, err
	}
	// a change inside the hold window is always audited, whichever path made it (people, change request, payroll profile)
	_ = core.Audit.Record(ctx, core.AuditEvent{TenantID: tenant, Action: "bank.account.hold", ObjectType: "employee_bank_account", ObjectID: a.ID.String(), Sensitive: true,
		Meta: map[string]any{"employee_id": emp.String(), "effective_from": eff.Format("2006-01-02"), "hold_working_days": HoldWorkingDays, "source": source,
			"new_last4": a.Last4, "prior_account_in_use": before.Effective != nil, "replaces_pending_change": before.Pending != nil}})
	return &Change{Account: &a, HeldUntil: eff, PriorEffective: before.Effective != nil}, nil
}

// AdoptLegacy records an account that already existed before payroll moved onto this source of truth (the old
// pay profile copy). It has no hold: it is the account the employee was already being paid to. Not reachable from
// any API; payroll calls it once per employee that has no account row yet and audits the batch.
func AdoptLegacy(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID, in Input, number string) error {
	enc, err := core.Svc().Crypto.EncryptString(tenant, Label, number)
	if err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO employee_bank_accounts (tenant_id, employee_id, bank_code, bank_name, account_name, account_number_enc, account_last4, currency, source, effective_from)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'import',NULL)`, tenant, emp, clean(in.BankCode, 12), clean(in.BankName, 120), clean(in.AccountName, 120), enc, last4(number), strings.ToUpper(in.Currency)); err != nil {
		return err
	}
	return nil
}

// ---------- bank codes ----------

var bankCodes = map[string]string{
	"access bank": "044", "guaranty trust bank": "058", "gtbank": "058", "zenith bank": "057", "united bank for africa": "033", "uba": "033",
	"first bank of nigeria": "011", "first bank": "011", "kuda microfinance bank": "090267", "kuda bank": "090267", "fidelity bank": "070",
	"union bank of nigeria": "032", "stanbic ibtc bank": "039", "sterling bank": "232", "wema bank": "035", "polaris bank": "076",
	"ecobank nigeria": "050", "fcmb": "214", "first city monument bank": "214", "keystone bank": "082", "unity bank": "215",
	"opay": "999992", "palmpay": "999991", "moniepoint microfinance bank": "090405",
	"equity bank": "68", "kcb bank": "01", "co-operative bank of kenya": "11", "gcb bank": "GCB", "ecobank ghana": "ECO", "stanbic bank ghana": "STB",
	"royal trust bank": "004", "royal bank of canada": "003", "td canada trust": "004", "scotiabank": "002", "barclays": "BARC", "hsbc uk": "HSBC", "lloyds bank": "LLOY",
}

// CodeFor returns the bank code for a well known bank name, or "" when unknown (payment files then flag the missing code).
func CodeFor(bankName string) string {
	return bankCodes[strings.ToLower(strings.TrimSpace(bankName))]
}
