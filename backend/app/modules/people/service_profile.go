package people

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/bankacct"
)

// Encryption labels bind a ciphertext to its column, so a value copied elsewhere cannot be decrypted.
const (
	lblDOB        = "people.profile.date_of_birth"
	lblNationalID = "people.profile.national_id"
	lblTaxID      = "people.profile.tax_id"
	lblPensionPIN = "people.profile.pension_pin"
	lblBank       = bankacct.Label
	lblCRValue    = "people.change_request.value"
)

type profileRec struct {
	Exists                      bool
	LegalName                   string
	DOBEnc                      string
	NationalIDEnc, NationalIDL4 string
	TaxIDEnc, TaxIDL4           string
	PensionPINEnc, PensionPINL4 string
	Address                     string
	ECName, ECPhone, ECRelation string
	Bio                         map[string]string // gender, marital_status, nationality, ... (see bioFields)
}

// bioFields are the plain text bio data columns of the profile, in the order the API lists them.
var bioFields = []string{"gender", "marital_status", "nationality", "state_of_origin", "lga", "blood_group", "genotype", "alternate_phone", "city", "state",
	"country_of_residence", "next_of_kin_name", "next_of_kin_relationship", "next_of_kin_phone", "next_of_kin_address"}

// bioEnums are the fields that only accept a fixed set of values.
var bioEnums = map[string][]string{
	"gender":         {"male", "female", "other", "prefer_not_to_say"},
	"marital_status": {"single", "married", "divorced", "widowed", "separated", "other"},
	"blood_group":    {"A+", "A-", "B+", "B-", "AB+", "AB-", "O+", "O-"},
	"genotype":       {"AA", "AS", "SS", "AC", "SC", "CC"},
}

// bioHealth are the health fields: audited as sensitive.
var bioHealth = map[string]bool{"blood_group": true, "genotype": true}

func loadProfile(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID) (*profileRec, error) {
	var r profileRec
	err := db.QueryRowContext(ctx, `SELECT coalesce(legal_name,''), coalesce(date_of_birth_enc,''), coalesce(national_id_enc,''), coalesce(national_id_last4,''),
		coalesce(tax_id_enc,''), coalesce(tax_id_last4,''), coalesce(pension_pin_enc,''), coalesce(pension_pin_last4,''), coalesce(address,''),
		coalesce(emergency_contact_name,''), coalesce(emergency_contact_phone,''), coalesce(emergency_contact_relationship,'')
		FROM employee_profiles WHERE tenant_id = $1 AND employee_id = $2`, tenant, emp).
		Scan(&r.LegalName, &r.DOBEnc, &r.NationalIDEnc, &r.NationalIDL4, &r.TaxIDEnc, &r.TaxIDL4, &r.PensionPINEnc, &r.PensionPINL4, &r.Address, &r.ECName, &r.ECPhone, &r.ECRelation)
	if isNoRows(err) {
		return &profileRec{Bio: map[string]string{}}, nil
	}
	if err != nil {
		return nil, err
	}
	if r.Bio, err = loadBio(ctx, db, tenant, emp); err != nil {
		return nil, err
	}
	r.Exists = true
	return &r, nil
}

// profileColumns maps API field names to columns. Only these static names are ever put in SQL.
var profileColumns = map[string]string{
	"legal_name": "legal_name", "address": "address", "emergency_contact_name": "emergency_contact_name",
	"emergency_contact_phone": "emergency_contact_phone", "emergency_contact_relationship": "emergency_contact_relationship",
	"gender": "gender", "marital_status": "marital_status", "nationality": "nationality", "state_of_origin": "state_of_origin", "lga": "lga",
	"blood_group": "blood_group", "genotype": "genotype", "alternate_phone": "alternate_phone", "city": "city", "state": "state",
	"country_of_residence": "country_of_residence", "next_of_kin_name": "next_of_kin_name", "next_of_kin_relationship": "next_of_kin_relationship",
	"next_of_kin_phone": "next_of_kin_phone", "next_of_kin_address": "next_of_kin_address",
}

func setProfileText(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID, field, value string) error {
	col, ok := profileColumns[field]
	if !ok {
		return core.ErrInternal(nil)
	}
	_, err := db.ExecContext(ctx, `INSERT INTO employee_profiles (tenant_id, employee_id, `+col+`) VALUES ($1,$2,$3)
		ON CONFLICT (tenant_id, employee_id) DO UPDATE SET `+col+` = EXCLUDED.`+col+`, updated_at = now()`, tenant, emp, nilIfEmpty(value))
	return err
}

// encPairs holds the encrypted column and its last-4 mask column for each sensitive profile field.
var encPairs = map[string]struct{ enc, l4, label string }{
	"national_id":   {"national_id_enc", "national_id_last4", lblNationalID},
	"tax_id":        {"tax_id_enc", "tax_id_last4", lblTaxID},
	"pension_pin":   {"pension_pin_enc", "pension_pin_last4", lblPensionPIN},
	"date_of_birth": {"date_of_birth_enc", "", lblDOB},
}

func setProfileSecret(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID, field, value string) error {
	pair, ok := encPairs[field]
	if !ok {
		return core.ErrInternal(nil)
	}
	value = strings.TrimSpace(value)
	var enc any
	var l4 any
	if value != "" {
		s, err := core.Svc().Crypto.EncryptString(tenant, pair.label, value)
		if err != nil {
			return err
		}
		enc = s
		if pair.l4 != "" {
			l4 = last4(value)
		}
	}
	if pair.l4 == "" {
		_, err := db.ExecContext(ctx, `INSERT INTO employee_profiles (tenant_id, employee_id, `+pair.enc+`) VALUES ($1,$2,$3)
			ON CONFLICT (tenant_id, employee_id) DO UPDATE SET `+pair.enc+` = EXCLUDED.`+pair.enc+`, updated_at = now()`, tenant, emp, enc)
		return err
	}
	_, err := db.ExecContext(ctx, `INSERT INTO employee_profiles (tenant_id, employee_id, `+pair.enc+`, `+pair.l4+`) VALUES ($1,$2,$3,$4)
		ON CONFLICT (tenant_id, employee_id) DO UPDATE SET `+pair.enc+` = EXCLUDED.`+pair.enc+`, `+pair.l4+` = EXCLUDED.`+pair.l4+`, updated_at = now()`, tenant, emp, enc, l4)
	return err
}

// profileSecret decrypts one sensitive profile field ("" when not on record).
func profileSecret(tenant uuid.UUID, pr *profileRec, field string) (string, error) {
	var enc, label string
	switch field {
	case "national_id":
		enc, label = pr.NationalIDEnc, lblNationalID
	case "tax_id":
		enc, label = pr.TaxIDEnc, lblTaxID
	case "pension_pin":
		enc, label = pr.PensionPINEnc, lblPensionPIN
	case "date_of_birth":
		enc, label = pr.DOBEnc, lblDOB
	default:
		return "", core.ErrValidation(map[string]string{"field": "is not a sensitive field"})
	}
	if enc == "" {
		return "", nil
	}
	return core.Svc().Crypto.DecryptString(tenant, label, enc)
}

func emergencyContact(pr *profileRec) string {
	parts := []string{}
	if pr.ECName != "" {
		parts = append(parts, pr.ECName)
	}
	if pr.ECRelation != "" {
		parts = append(parts, "("+pr.ECRelation+")")
	}
	if pr.ECPhone != "" {
		parts = append(parts, pr.ECPhone)
	}
	return strings.Join(parts, " ")
}

// ---------- bank ----------

type bankRec struct {
	ID          uuid.UUID
	BankCode    string
	BankName    string
	AccountName string
	Enc         string
	Last4       string
	Currency    string
	UpdatedAt   time.Time
	// EffectiveFrom is the first day payroll may use the account; nil means no hold (seeded or imported accounts).
	EffectiveFrom *time.Time
}

// BankHoldWorkingDays is how many working days a new or changed bank account waits before a pay run may use it.
// The rule lives in app/lib/bankacct, shared with payroll.
const BankHoldWorkingDays = bankacct.HoldWorkingDays

// addWorkingDays returns the date n working days (Monday to Friday) after from (no holidays; setBank uses the
// tenant's public holidays through bankacct.EffectiveDateFor).
func addWorkingDays(from time.Time, n int) time.Time { return bankacct.AddWorkingDays(from, n, nil) }

// accountNameMatches is the account name check (shared with payroll): at least two of the employee's name parts
// must appear in the account name, or the only part they have.
func accountNameMatches(accountName string, employeeNames ...string) bool {
	return bankacct.NameMatches(accountName, employeeNames...)
}

// bankHold reports the hold date and whether the account is still held.
func bankHold(eff *time.Time) (*string, bool) {
	if eff == nil {
		return nil, false
	}
	s := dateStr(*eff)
	return &s, bankacct.OnHold(eff, today())
}

func activeBank(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID) (*bankRec, error) {
	var b bankRec
	err := db.QueryRowContext(ctx, `SELECT id, bank_code, bank_name, account_name, account_number_enc, account_last4, currency, updated_at, effective_from
		FROM employee_bank_accounts WHERE tenant_id = $1 AND employee_id = $2 AND status = 'active'`, tenant, emp).
		Scan(&b.ID, &b.BankCode, &b.BankName, &b.AccountName, &b.Enc, &b.Last4, &b.Currency, &b.UpdatedAt, &b.EffectiveFrom)
	if isNoRows(err) {
		return nil, nil
	}
	return &b, err
}

func normaliseAccountNumber(s string) (string, error) { return bankacct.Normalise(s) }

// setBank records a new account through the shared bankacct.Set: the account name must match the employee, the old
// row is kept as superseded (still used by payroll until the new account takes effect), and the new account is held
// for BankHoldWorkingDays working days. Every path that changes an account (HR, approved change request) comes here.
func setBank(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID, bankCode, bankName, accountName, number, currency, source string, by actorInfo) error {
	var who *uuid.UUID
	if by.ID != uuid.Nil {
		id := by.ID
		who = &id
	}
	_, err := bankacct.Set(ctx, db, tenant, emp, bankacct.Input{BankCode: bankCode, BankName: bankName, AccountName: accountName, AccountNumber: number, Currency: currency, Source: source}, who)
	return err
}

func hasPendingChange(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID, field string) (bool, error) {
	var ok bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM change_requests WHERE tenant_id = $1 AND employee_id = $2 AND field = $3 AND status = 'pending')`, tenant, emp, field).Scan(&ok)
	return ok, err
}

// ---------- history ----------

func listHistory(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID, limit int) ([]historyOut, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, kind, state, effective_date, created_at, description, reason, coalesce(actor_name,''), changes
		FROM employment_history WHERE tenant_id = $1 AND employee_id = $2 AND state <> 'cancelled'
		ORDER BY effective_date DESC, created_at DESC LIMIT $3`, tenant, emp, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []historyOut{}
	for rows.Next() {
		var h historyOut
		var eff time.Time
		var reason sql.NullString
		var raw []byte
		if err := rows.Scan(&h.ID, &h.Kind, &h.State, &eff, &h.At, &h.Change, &reason, &h.By, &raw); err != nil {
			return nil, err
		}
		h.EffectiveAt = dateStr(eff)
		if reason.Valid {
			h.Reason = &reason.String
		}
		h.Changes = core.ParseJSONMap(raw)
		if h.State == "scheduled" {
			h.Change += " (scheduled for " + h.EffectiveAt + ")"
		}
		if h.By == "" {
			h.By = "System"
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

type bankHistoryOut struct {
	BankName            string     `json:"bank_name"`
	AccountNumberMasked string     `json:"account_number_masked"`
	Status              string     `json:"status"`
	Source              string     `json:"source"`
	From                time.Time  `json:"from"`
	To                  *time.Time `json:"to"`
}

// bankHistory lists the employee's accounts, newest first (masked: the number is never returned).
func bankHistory(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID) ([]bankHistoryOut, error) {
	rows, err := db.QueryContext(ctx, `SELECT bank_name, account_last4, status, source, created_at, superseded_at
		FROM employee_bank_accounts WHERE tenant_id = $1 AND employee_id = $2 ORDER BY created_at DESC, id LIMIT 20`, tenant, emp)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []bankHistoryOut{}
	for rows.Next() {
		var h bankHistoryOut
		var l4 string
		if err := rows.Scan(&h.BankName, &l4, &h.Status, &h.Source, &h.From, &h.To); err != nil {
			return nil, err
		}
		h.AccountNumberMasked = maskLast4(l4)
		out = append(out, h)
	}
	return out, rows.Err()
}

// loadBio reads the bio data columns as strings ("" when not on record).
func loadBio(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID) (map[string]string, error) {
	cols := make([]string, len(bioFields))
	vals := make([]sql.NullString, len(bioFields))
	ptrs := make([]any, len(bioFields))
	for i, f := range bioFields {
		cols[i] = f + "::text"
		ptrs[i] = &vals[i]
	}
	err := db.QueryRowContext(ctx, `SELECT `+strings.Join(cols, ", ")+` FROM employee_profiles WHERE tenant_id = $1 AND employee_id = $2`, tenant, emp).Scan(ptrs...)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(bioFields))
	for i, f := range bioFields {
		out[f] = strings.TrimSpace(vals[i].String)
	}
	return out, nil
}

// bioMax is the longest value each bio field accepts.
var bioMax = map[string]int{"gender": 20, "marital_status": 20, "nationality": 12, "state_of_origin": 80, "lga": 80, "blood_group": 12, "genotype": 12,
	"alternate_phone": 32, "city": 80, "state": 80, "country_of_residence": 12, "next_of_kin_name": 120, "next_of_kin_relationship": 60,
	"next_of_kin_phone": 32, "next_of_kin_address": 300}

// bioSelfService are the bio fields an employee may see and ask to change. Blood group and genotype stay HR only.
var bioSelfService = []string{"gender", "marital_status", "nationality", "state_of_origin", "lga", "alternate_phone", "city", "state",
	"country_of_residence", "next_of_kin_name", "next_of_kin_relationship", "next_of_kin_phone", "next_of_kin_address"}

var bioLabels = map[string]string{"gender": "Gender", "marital_status": "Marital status", "nationality": "Nationality", "state_of_origin": "State of origin",
	"lga": "Local government area", "blood_group": "Blood group", "genotype": "Genotype", "alternate_phone": "Alternate phone", "city": "City", "state": "State",
	"country_of_residence": "Country of residence", "next_of_kin_name": "Next of kin name", "next_of_kin_relationship": "Next of kin relationship",
	"next_of_kin_phone": "Next of kin phone", "next_of_kin_address": "Next of kin address"}

func isBioField(f string) bool { _, ok := bioMax[f]; return ok }

// normaliseBio cleans and validates one bio value. An empty value is allowed (it clears the field).
// The error names the field, so callers can use it as a per-field or per-row reason.
func normaliseBio(field, raw string) (string, error) {
	v := cleanText(raw, bioMax[field])
	if allowed, ok := bioEnums[field]; ok && v != "" && !containsStr(allowed, v) {
		return "", core.ErrValidation(map[string]string{field: "is not one of: " + strings.Join(allowed, ", ")})
	}
	if field == "nationality" || field == "country_of_residence" {
		v = strings.ToUpper(v)
		if v != "" && (len(v) != 2 || v[0] < 'A' || v[0] > 'Z' || v[1] < 'A' || v[1] > 'Z') {
			return "", core.ErrValidation(map[string]string{field: "must be a two letter country code"})
		}
	}
	if (field == "alternate_phone" || field == "next_of_kin_phone") && v != "" && !validPhone(v) {
		return "", core.ErrValidation(map[string]string{field: "must be a valid phone number"})
	}
	return v, nil
}
