package people

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// Encryption labels bind a ciphertext to its column, so a value copied elsewhere cannot be decrypted.
const (
	lblDOB        = "people.profile.date_of_birth"
	lblNationalID = "people.profile.national_id"
	lblTaxID      = "people.profile.tax_id"
	lblPensionPIN = "people.profile.pension_pin"
	lblBank       = "people.bank.account"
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
}

func loadProfile(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID) (*profileRec, error) {
	var r profileRec
	err := db.QueryRowContext(ctx, `SELECT coalesce(legal_name,''), coalesce(date_of_birth_enc,''), coalesce(national_id_enc,''), coalesce(national_id_last4,''),
		coalesce(tax_id_enc,''), coalesce(tax_id_last4,''), coalesce(pension_pin_enc,''), coalesce(pension_pin_last4,''), coalesce(address,''),
		coalesce(emergency_contact_name,''), coalesce(emergency_contact_phone,''), coalesce(emergency_contact_relationship,'')
		FROM employee_profiles WHERE tenant_id = $1 AND employee_id = $2`, tenant, emp).
		Scan(&r.LegalName, &r.DOBEnc, &r.NationalIDEnc, &r.NationalIDL4, &r.TaxIDEnc, &r.TaxIDL4, &r.PensionPINEnc, &r.PensionPINL4, &r.Address, &r.ECName, &r.ECPhone, &r.ECRelation)
	if isNoRows(err) {
		return &profileRec{}, nil
	}
	if err != nil {
		return nil, err
	}
	r.Exists = true
	return &r, nil
}

// profileColumns maps API field names to columns. Only these static names are ever put in SQL.
var profileColumns = map[string]string{
	"legal_name": "legal_name", "address": "address", "emergency_contact_name": "emergency_contact_name",
	"emergency_contact_phone": "emergency_contact_phone", "emergency_contact_relationship": "emergency_contact_relationship",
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
	BankName    string
	AccountName string
	Enc         string
	Last4       string
	Currency    string
	UpdatedAt   time.Time
}

func activeBank(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID) (*bankRec, error) {
	var b bankRec
	err := db.QueryRowContext(ctx, `SELECT id, bank_name, account_name, account_number_enc, account_last4, currency, updated_at
		FROM employee_bank_accounts WHERE tenant_id = $1 AND employee_id = $2 AND status = 'active'`, tenant, emp).
		Scan(&b.ID, &b.BankName, &b.AccountName, &b.Enc, &b.Last4, &b.Currency, &b.UpdatedAt)
	if isNoRows(err) {
		return nil, nil
	}
	return &b, err
}

func normaliseAccountNumber(s string) (string, error) {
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

// setBank replaces the active account (the old row is kept as superseded, so there is a trail).
func setBank(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID, bankName, accountName, number, currency, source string, by actorInfo) error {
	number, err := normaliseAccountNumber(number)
	if err != nil {
		return err
	}
	bankName, accountName = cleanText(bankName, 120), cleanText(accountName, 120)
	if bankName == "" {
		return core.ErrValidation(map[string]string{"bank_name": "is required"})
	}
	if accountName == "" {
		return core.ErrValidation(map[string]string{"account_name": "is required"})
	}
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if len(currency) != 3 {
		return core.ErrValidation(map[string]string{"currency": "must be a 3 letter currency code"})
	}
	enc, err := core.Svc().Crypto.EncryptString(tenant, lblBank, number)
	if err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `UPDATE employee_bank_accounts SET status = 'superseded', superseded_at = now(), updated_at = now() WHERE tenant_id = $1 AND employee_id = $2 AND status = 'active'`, tenant, emp); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO employee_bank_accounts (tenant_id, employee_id, bank_name, account_name, account_number_enc, account_last4, currency, source, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, tenant, emp, bankName, accountName, enc, last4(number), currency, source, by.idArg())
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
