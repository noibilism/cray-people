package payroll

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/bankacct"
)

// Encryption labels are bound to the ciphertext (a value copied to another column will not decrypt).
const (
	labelPay      = "payroll.profile.pay"
	labelBank     = "payroll.profile.bank"
	labelLineBank = "payroll.line.bank"
)

const maxGrossMinor = int64(1) << 52 // far above any real salary; keeps arithmetic far from int64 overflow

// paySecrets is the encrypted salary blob of a pay profile.
type paySecrets struct {
	GrossMinor        int64    `json:"gross_minor"`
	TaxID             string   `json:"tax_id,omitempty"`
	PensionID         string   `json:"pension_id,omitempty"`
	PFA               string   `json:"pfa,omitempty"`
	NHFNumber         string   `json:"nhf_number,omitempty"`
	RentAnnualMinor   int64    `json:"rent_annual_minor,omitempty"`
	PensionEmployeeBp *int64   `json:"pension_employee_bp,omitempty"`
	PensionEmployerBp *int64   `json:"pension_employer_bp,omitempty"`
	SkipContributions []string `json:"skip_contributions,omitempty"`
	// Lines is the pay as components (basic, allowances, deductions). GrossMinor is what the earning lines work out
	// to. A record without lines is older pay: one gross split by its salary structure.
	Lines []payLine `json:"lines,omitempty"`
}

func encryptSecrets(tenant uuid.UUID, s paySecrets) (string, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	return core.Svc().Crypto.Encrypt(tenant, labelPay, b)
}

func decryptSecrets(tenant uuid.UUID, env string) (paySecrets, error) {
	var s paySecrets
	b, err := core.Svc().Crypto.Decrypt(tenant, labelPay, env)
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(b, &s)
	return s, err
}

func encryptBank(tenant uuid.UUID, label, account string) (string, error) {
	return core.Svc().Crypto.EncryptString(tenant, label, account)
}

type profileOut struct {
	ID             uuid.UUID    `json:"id"`
	EmployeeID     uuid.UUID    `json:"employee_id"`
	EmployeeName   string       `json:"employee_name"`
	EmployeeNumber string       `json:"employee_number"`
	EntityID       uuid.UUID    `json:"entity_id"`
	EntityName     string       `json:"entity_name"`
	PayGroupID     uuid.UUID    `json:"pay_group"`
	PayGroupName   string       `json:"pay_group_name"`
	StructureID    *uuid.UUID   `json:"structure"`
	StructureName  *string      `json:"structure_name"`
	Currency       string       `json:"currency"`
	GrossMinor     int64        `json:"gross_minor"`
	Lines          []payLineOut `json:"lines"`      // pay as components; empty for older pay that is one gross figure
	PaySource      string       `json:"pay_source"` // scale or manual
	ScaleID        *uuid.UUID   `json:"scale_id"`
	BankCode       string       `json:"bank_code"`
	BankName       string       `json:"bank_name"`
	AccountName    string       `json:"account_name"`
	BankAccount    string       `json:"bank_account"` // masked; the account a payout may use today (single source of truth: people)
	// BankOnHold is true when the employee's newest account is not effective yet. BankEffectiveFrom is its first
	// usable day; PendingBank describes it. Until then payroll pays BankAccount (the previous account) or, when
	// that is empty, nothing.
	BankOnHold        bool       `json:"bank_on_hold"`
	BankEffectiveFrom *string    `json:"bank_effective_from"`
	PendingBank       *exAccount `json:"pending_bank"`
	TaxID             string     `json:"tax_id"`     // masked
	PensionID         string     `json:"pension_id"` // masked
	PFA               string     `json:"pfa"`
	NHFNumber         string     `json:"nhf_number"` // masked
	RentAnnualMinor   int64      `json:"rent_annual_minor"`
	Pension           pensionOut `json:"pension"` // per employee override of the pension rates, or opt out
	Status            string     `json:"status"`
	EffectiveFrom     string     `json:"effective_from"`
	UpdatedAt         time.Time  `json:"updated_at"`
	rawLines          []payLine
}

const profileSelect = `SELECT p.id, p.employee_id, e.first_name || ' ' || e.last_name, e.employee_number, e.entity_id, en.name,
	p.pay_group_id, g.name, p.structure_id, s.name, p.currency, p.pay_enc,
	p.status, p.effective_from, p.updated_at, p.pay_source, p.scale_id
	FROM payroll_pay_profiles p
	JOIN employees e ON e.tenant_id=p.tenant_id AND e.id=p.employee_id
	JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id
	JOIN payroll_pay_groups g ON g.tenant_id=p.tenant_id AND g.id=p.pay_group_id
	LEFT JOIN payroll_structures s ON s.tenant_id=p.tenant_id AND s.id=p.structure_id`

func scanProfile(tenant uuid.UUID, r interface{ Scan(...any) error }) (profileOut, error) {
	var o profileOut
	var enc string
	var eff time.Time
	if err := r.Scan(&o.ID, &o.EmployeeID, &o.EmployeeName, &o.EmployeeNumber, &o.EntityID, &o.EntityName, &o.PayGroupID, &o.PayGroupName,
		&o.StructureID, &o.StructureName, &o.Currency, &enc, &o.Status, &eff, &o.UpdatedAt, &o.PaySource, &o.ScaleID); err != nil {
		return o, err
	}
	o.EffectiveFrom = eff.Format("2006-01-02")
	sec, err := decryptSecrets(tenant, enc)
	if err != nil {
		return o, err
	}
	o.GrossMinor = sec.GrossMinor
	o.Lines = []payLineOut{}
	o.rawLines = sec.Lines
	o.TaxID = core.MaskTail(sec.TaxID, 4)
	o.PensionID = core.MaskTail(sec.PensionID, 4)
	o.NHFNumber = core.MaskTail(sec.NHFNumber, 4)
	o.PFA = sec.PFA
	o.RentAnnualMinor = sec.RentAnnualMinor
	o.Pension = pensionOf(sec)
	return o, nil
}

// fillBanks sets the bank fields of profiles from the single source of truth (resolved for today).
func fillBanks(ctx context.Context, db core.DBTX, tenant uuid.UUID, ps []profileOut) error {
	ids := make([]uuid.UUID, len(ps))
	for i := range ps {
		ids[i] = ps[i].EmployeeID
	}
	res, err := bankacct.ResolveMany(ctx, db, tenant, ids, bankacct.Today())
	if err != nil {
		return err
	}
	for i := range ps {
		x := res[ps[i].EmployeeID]
		if a := x.Effective; a != nil {
			ps[i].BankCode, ps[i].BankName, ps[i].AccountName, ps[i].BankAccount = a.BankCode, a.BankName, a.AccountName, bankacct.Mask(a.Last4)
		}
		if a := x.Pending; a != nil {
			ps[i].BankOnHold = true
			ps[i].BankEffectiveFrom = nullDate(sql.NullTime{Time: *a.EffectiveFrom, Valid: true})
			ps[i].PendingBank = &exAccount{BankName: a.BankName, AccountMasked: bankacct.Mask(a.Last4), EffectiveFrom: ps[i].BankEffectiveFrom}
		}
	}
	return nil
}

// ListProfiles handles GET /admin/payroll/profiles.
func ListProfiles(ctx contractshttp.Context) contractshttp.Response {
	pg, err := pageOf(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	scope, sargs, ok := scopeSQL(ctx, "payroll:read", "e.entity_id", 2)
	if !ok {
		return core.Fail(ctx, core.ErrForbidden(""))
	}
	where := ` WHERE p.tenant_id=$1 AND ` + scope
	args := append([]any{tenant}, sargs...)
	for _, f := range []struct{ q, col string }{{"entity", "e.entity_id"}, {"pay_group", "p.pay_group_id"}, {"structure", "p.structure_id"}} {
		if v := ctx.Request().Query(f.q); v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				return core.Fail(ctx, validation(f.q, "must be an id"))
			}
			args = append(args, id)
			where += fmt.Sprintf(" AND %s=$%d", f.col, len(args))
		}
	}
	if v := ctx.Request().Query("q"); strings.TrimSpace(v) != "" {
		args = append(args, like(v))
		where += fmt.Sprintf(" AND (e.first_name || ' ' || e.last_name ILIKE $%d OR e.employee_number ILIKE $%d)", len(args), len(args))
	}
	db := dbFor(ctx)
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payroll_pay_profiles p JOIN employees e ON e.tenant_id=p.tenant_id AND e.id=p.employee_id`+where, args...).Scan(&total); err != nil {
		return core.Fail(ctx, internal(err))
	}
	args = append(args, pg.limit, pg.offset)
	rows, err := db.QueryContext(ctx, profileSelect+where+fmt.Sprintf(" ORDER BY e.last_name, e.first_name, e.id LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	out := []profileOut{}
	for rows.Next() {
		o, err := scanProfile(tenant, rows)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	rows.Close()
	if err := fillBanks(ctx, db, tenant, out); err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.profile.list", ObjectType: "payroll_pay_profile", Sensitive: true, Meta: map[string]any{"count": len(out)}})
	return core.PageReply(ctx, out, pg.info(total))
}

func loadProfile(ctx contractshttp.Context, employeeID uuid.UUID) (profileOut, error) {
	tenant := core.TenantID(ctx)
	scope, sargs, ok := scopeSQL(ctx, "payroll:read", "e.entity_id", 3)
	if !ok {
		return profileOut{}, core.ErrForbidden("")
	}
	o, err := scanProfile(tenant, dbFor(ctx).QueryRowContext(ctx, profileSelect+` WHERE p.tenant_id=$1 AND p.employee_id=$2 AND `+scope,
		append([]any{tenant, employeeID}, sargs...)...))
	if err != nil {
		if isNoRows(err) {
			return o, notFound("Pay profile")
		}
		return o, internal(err)
	}
	ps := []profileOut{o}
	if err := fillBanks(ctx, dbFor(ctx), tenant, ps); err != nil {
		return o, internal(err)
	}
	if len(ps[0].rawLines) > 0 {
		comps, err := loadComponentMap(ctx, dbFor(ctx), tenant)
		if err != nil {
			return o, internal(err)
		}
		ps[0].Lines = linesOut(ps[0].rawLines, comps, ps[0].EntityID, strings.TrimSpace(ps[0].Currency))
	}
	return ps[0], nil
}

// GetProfile handles GET /admin/payroll/profiles/{employee_id}.
func GetProfile(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "employee_id", "Pay profile")
	if err != nil {
		return core.Fail(ctx, err)
	}
	o, err := loadProfile(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.profile.read", ObjectType: "payroll_pay_profile", ObjectID: o.ID.String(), EntityID: &o.EntityID, Sensitive: true})
	return core.OK(ctx, o)
}

type bankReq struct {
	BankCode      string `json:"bank_code" validate:"max=12"`
	BankName      string `json:"bank_name" validate:"max=120"`
	AccountName   string `json:"account_name" validate:"max=160"`
	AccountNumber string `json:"account_number" validate:"max=34"`
}

// putBank applies a bank block of a pay profile request. The account is not stored in the pay profile: it goes
// through the same bankacct.Set as an HR change (account name check, 3 working day hold, audit), merged with the
// employee's newest account so that omitted fields keep their value. Nothing is written when nothing changed.
func putBank(ctx context.Context, db core.DBTX, tenant, empID uuid.UUID, cur string, b *bankReq, by uuid.UUID) error {
	latest, err := bankacct.Latest(ctx, db, tenant, empID)
	if err != nil {
		return err
	}
	in := bankacct.Input{Currency: cur, Source: "hr"}
	number := ""
	if latest != nil {
		in.BankCode, in.BankName, in.AccountName = latest.BankCode, latest.BankName, latest.AccountName
		if number, err = bankacct.Decrypt(tenant, latest); err != nil {
			return err
		}
	}
	changed := false
	if v := strings.TrimSpace(b.BankName); v != "" && v != in.BankName {
		in.BankName, in.BankCode, changed = v, "", true // a different bank: the old code no longer applies
	}
	if v := strings.TrimSpace(b.BankCode); v != "" && v != in.BankCode {
		in.BankCode, changed = v, true
	}
	if v := strings.TrimSpace(b.AccountName); v != "" && v != in.AccountName {
		in.AccountName, changed = v, true
	}
	if v := strings.TrimSpace(b.AccountNumber); v != "" {
		n, err := bankacct.Normalise(v)
		if err != nil {
			return validation("bank.account_number", "must be 6-34 letters or digits")
		}
		if n != number {
			number, changed = n, true
		}
	}
	if !changed {
		return nil
	}
	if number == "" {
		return validation("bank.account_number", "is required for a new bank account")
	}
	in.AccountNumber = number
	_, err = bankacct.Set(ctx, db, tenant, empID, in, &by)
	return err
}

type profileReq struct {
	PayGroup        string    `json:"pay_group" validate:"omitempty,max=40"` // optional: derived from the employee's entity
	Structure       *string   `json:"structure" validate:"omitempty,max=40"`
	GrossMinor      int64     `json:"gross_minor" validate:"omitempty,min=1"` // older style: one amount, only for pay without components
	Lines           []lineReq `json:"lines" validate:"omitempty,max=60,dive"`
	ApplyScale      bool      `json:"apply_scale"` // fill pay from the pay structure for the employee's level and department
	Currency        string    `json:"currency" validate:"omitempty,len=3"`
	Bank            *bankReq  `json:"bank"`
	TaxID           *string   `json:"tax_id" validate:"omitempty,max=40"`
	PensionID       *string   `json:"pension_id" validate:"omitempty,max=40"`
	PFA             *string   `json:"pfa" validate:"omitempty,max=80"`
	NHFNumber       *string   `json:"nhf_number" validate:"omitempty,max=40"`
	RentAnnualMinor *int64    `json:"rent_annual_minor" validate:"omitempty,min=0,max=4503599627370496"`
	Status          string    `json:"status" validate:"omitempty,oneof=active suspended"`
	EffectiveFrom   string    `json:"effective_from" validate:"omitempty,max=10"`
}

// PutProfile handles PUT /admin/payroll/profiles/{employee_id} (create or replace).
func PutProfile(ctx contractshttp.Context) contractshttp.Response {
	empID, err := pathID(ctx, "employee_id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req profileReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if req.GrossMinor > maxGrossMinor {
		return core.Fail(ctx, validation("gross_minor", "is too large"))
	}
	var groupID uuid.UUID
	if req.PayGroup != "" {
		if groupID, err = uuid.Parse(req.PayGroup); err != nil {
			return core.Fail(ctx, validation("pay_group", "must be a pay group id"))
		}
	}
	if !req.ApplyScale && req.GrossMinor == 0 && len(req.Lines) == 0 {
		return core.Fail(ctx, validation("lines", "add the pay components, starting with basic pay"))
	}
	if req.ApplyScale && len(req.Lines) > 0 {
		return core.Fail(ctx, validation("apply_scale", "send either apply_scale or lines, not both"))
	}
	if req.GrossMinor != 0 && len(req.Lines) > 0 {
		return core.Fail(ctx, validation("gross_minor", "send either components or one amount, not both"))
	}
	var structureID *uuid.UUID
	if req.Structure != nil && *req.Structure != "" {
		sid, err := uuid.Parse(*req.Structure)
		if err != nil {
			return core.Fail(ctx, validation("structure", "must be a salary structure id"))
		}
		structureID = &sid
	}
	eff := time.Now().UTC()
	if req.EffectiveFrom != "" {
		eff, err = time.Parse("2006-01-02", req.EffectiveFrom)
		if err != nil {
			return core.Fail(ctx, validation("effective_from", "must be YYYY-MM-DD"))
		}
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	var entityID uuid.UUID
	if err := db.QueryRowContext(ctx, `SELECT entity_id FROM employees WHERE tenant_id=$1 AND id=$2`, tenant, empID).Scan(&entityID); err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, notFound("Employee"))
		}
		return core.Fail(ctx, internal(err))
	}
	if !scopeAllowsEntity(ctx, "payroll:run", entityID) {
		return core.Fail(ctx, notFound("Employee"))
	}
	if groupID == uuid.Nil {
		var entCur string
		if err := db.QueryRowContext(ctx, `SELECT currency FROM entities WHERE tenant_id=$1 AND id=$2`, tenant, entityID).Scan(&entCur); err != nil {
			return core.Fail(ctx, internal(err))
		}
		if groupID, err = ensurePayGroup(ctx, db, tenant, entityID, strings.TrimSpace(entCur)); err != nil {
			return core.Fail(ctx, internal(err))
		}
	}
	var gEntity uuid.UUID
	var gCur, gStatus string
	if err := db.QueryRowContext(ctx, `SELECT entity_id, currency, status FROM payroll_pay_groups WHERE tenant_id=$1 AND id=$2`, tenant, groupID).Scan(&gEntity, &gCur, &gStatus); err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, validation("pay_group", "pay group not found"))
		}
		return core.Fail(ctx, internal(err))
	}
	if gEntity != entityID {
		return core.Fail(ctx, validation("pay_group", "the pay group belongs to a different entity than the employee"))
	}
	if gStatus != "active" {
		return core.Fail(ctx, validation("pay_group", "the pay group is archived"))
	}
	cur := strings.ToUpper(req.Currency)
	if cur == "" {
		cur = gCur
	}
	if cur != gCur {
		return core.Fail(ctx, validation("currency", "must equal the pay group currency "+gCur))
	}
	paySource := "manual"
	var scaleID *uuid.UUID
	var appliedLines []payLine
	if req.ApplyScale {
		ref, err := loadEmployeeRef(ctx, db, tenant, empID)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		if ref.GradeID == nil {
			return core.Fail(ctx, validation("apply_scale", "the employee has no level; set a level on the job tab first"))
		}
		sc, err := resolveScale(ctx, db, tenant, *ref.GradeID, ref.Department, cur)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		if sc == nil {
			return core.Fail(ctx, validation("apply_scale", "no pay structure matches this level and department in "+cur+"; add one under Pay structures or enter the pay by hand"))
		}
		applied, gross, err := payFromScale(ctx, db, tenant, sc, entityID, cur)
		if err != nil {
			return core.Fail(ctx, validation("apply_scale", "the pay structure cannot be applied; check its components"))
		}
		req.GrossMinor, paySource, scaleID = gross, "scale", &sc.ID
		appliedLines = applied
		if sc.StructureID != nil {
			structureID = sc.StructureID
		}
	}
	if structureID != nil {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payroll_structures WHERE tenant_id=$1 AND id=$2 AND status='active'`, tenant, *structureID).Scan(&n); err != nil {
			return core.Fail(ctx, internal(err))
		}
		if n == 0 {
			return core.Fail(ctx, validation("structure", "salary structure not found"))
		}
	}
	// merge with existing secrets so omitted optional fields keep their value
	existing := paySecrets{}
	{
		var id uuid.UUID
		var enc string
		err := db.QueryRowContext(ctx, `SELECT id, pay_enc FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2 FOR UPDATE`, tenant, empID).
			Scan(&id, &enc)
		switch {
		case err == nil:
			if existing, err = decryptSecrets(tenant, enc); err != nil {
				return core.Fail(ctx, internal(err))
			}
		case !isNoRows(err):
			return core.Fail(ctx, internal(err))
		}
	}
	sec := existing
	switch {
	case len(req.Lines) > 0:
		comps, err := loadComponentMap(ctx, db, tenant)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		lines, err := parseLines(req.Lines, comps, &entityID)
		if err != nil {
			return core.Fail(ctx, err)
		}
		rp, err := resolveLines(lines, comps, entityID, cur)
		if err != nil {
			return core.Fail(ctx, err)
		}
		if rp.Gross > maxGrossMinor {
			return core.Fail(ctx, validation("lines", "the total is too large"))
		}
		req.GrossMinor, sec.Lines = rp.Gross, lines
	case req.ApplyScale:
		sec.Lines = appliedLines
	default:
		if len(existing.Lines) > 0 {
			return core.Fail(ctx, validation("gross_minor", "this pay is made of components; change the component amounts instead"))
		}
	}
	sec.GrossMinor = req.GrossMinor
	if req.TaxID != nil {
		sec.TaxID = strings.TrimSpace(*req.TaxID)
	}
	if req.PensionID != nil {
		sec.PensionID = strings.TrimSpace(*req.PensionID)
	}
	if req.PFA != nil {
		sec.PFA = strings.TrimSpace(*req.PFA)
	}
	if req.NHFNumber != nil {
		sec.NHFNumber = strings.TrimSpace(*req.NHFNumber)
	}
	if req.RentAnnualMinor != nil {
		sec.RentAnnualMinor = *req.RentAnnualMinor
	}
	// the bank account is validated and recorded first: a name that is not the employee's rejects the whole request
	actorID := actor(ctx).UserID
	if req.Bank != nil {
		if err := putBank(ctx, db, tenant, empID, cur, req.Bank, actorID); err != nil {
			if core.AsAppError(err) != nil {
				return core.Fail(ctx, err)
			}
			return core.Fail(ctx, internal(err))
		}
	}
	payEnc, err := encryptSecrets(tenant, sec)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	status := req.Status
	if status == "" {
		status = "active"
	}
	// One statement creates or replaces the row, so two first-time requests racing on the same employee cannot
	// fail on the (tenant, employee) unique key: the loser updates the winner's row instead of returning a 500.
	var id uuid.UUID
	var inserted bool
	err = db.QueryRowContext(ctx, `INSERT INTO payroll_pay_profiles (tenant_id, employee_id, pay_group_id, structure_id, currency, pay_enc, status, effective_from, updated_by, pay_source, scale_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (tenant_id, employee_id) DO UPDATE SET pay_group_id=EXCLUDED.pay_group_id, structure_id=EXCLUDED.structure_id, currency=EXCLUDED.currency,
			pay_enc=EXCLUDED.pay_enc, status=EXCLUDED.status, effective_from=EXCLUDED.effective_from, updated_by=EXCLUDED.updated_by,
			pay_source=EXCLUDED.pay_source, scale_id=EXCLUDED.scale_id, updated_at=now()
		RETURNING id, (xmax = 0)`,
		tenant, empID, groupID, structureID, cur, payEnc, status, eff, actorID, paySource, scaleID).Scan(&id, &inserted)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	// the audit diff masks salary and account keys automatically
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.profile.upsert", ObjectType: "payroll_pay_profile", ObjectID: id.String(), EntityID: &entityID, Sensitive: true,
		Before: map[string]any{"salary": existing.GrossMinor, "lines": auditLines(existing.Lines)}, After: map[string]any{"salary": sec.GrossMinor, "lines": auditLines(sec.Lines), "pay_group": groupID.String(), "status": status, "source": paySource}})
	o, err := loadProfile(ctx, empID)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if inserted {
		return core.Created(ctx, o)
	}
	return core.OK(ctx, o)
}

type revealReq struct {
	Field string `json:"field" validate:"required,oneof=bank_account tax_id pension_id nhf_number"`
}

// RevealProfileField handles POST /admin/payroll/profiles/{employee_id}/reveal (audited).
func RevealProfileField(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "employee_id", "Pay profile")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req revealReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	o, err := loadProfile(ctx, id) // applies the entity scope
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	var payEnc string
	if err := db.QueryRowContext(ctx, `SELECT pay_enc FROM payroll_pay_profiles WHERE tenant_id=$1 AND id=$2`, tenant, o.ID).Scan(&payEnc); err != nil {
		return core.Fail(ctx, internal(err))
	}
	value := ""
	switch req.Field {
	case "bank_account":
		// the account payroll would pay today (the effective one, not a held change)
		x, err := bankacct.ResolveEmployee(ctx, db, tenant, o.EmployeeID, bankacct.Today())
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		if x.Effective != nil {
			v, err := bankacct.Decrypt(tenant, x.Effective)
			if err != nil {
				return core.Fail(ctx, internal(err))
			}
			value = v
		}
	default:
		sec, err := decryptSecrets(tenant, payEnc)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		switch req.Field {
		case "tax_id":
			value = sec.TaxID
		case "pension_id":
			value = sec.PensionID
		case "nhf_number":
			value = sec.NHFNumber
		}
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.profile.reveal", ObjectType: "payroll_pay_profile", ObjectID: o.ID.String(), EntityID: &o.EntityID, Sensitive: true,
		Meta: map[string]any{"field": req.Field}})
	return core.OK(ctx, map[string]any{"field": req.Field, "value": value})
}

// ---------- exported read API for other modules (people pay tab) ----------

// PayProfileSummary is the non-secret view of a pay profile other modules may show.
type PayProfileSummary struct {
	EmployeeID   uuid.UUID
	PayGroupName string
	Currency     string
	Status       string
	BankName     string
	BankLast4    string
}

// ProfileSummary returns the masked profile of an employee, or (nil, nil) when none exists. It never
// returns salary or full account numbers: callers needing those must hold payroll:read and use the admin API.
func ProfileSummary(ctx context.Context, db core.DBTX, employeeID uuid.UUID) (*PayProfileSummary, error) {
	var s PayProfileSummary
	err := db.QueryRowContext(ctx, `SELECT p.employee_id, g.name, p.currency, p.status
		FROM payroll_pay_profiles p JOIN payroll_pay_groups g ON g.tenant_id=p.tenant_id AND g.id=p.pay_group_id
		WHERE p.tenant_id=$1 AND p.employee_id=$2`, core.TenantID(ctx), employeeID).Scan(&s.EmployeeID, &s.PayGroupName, &s.Currency, &s.Status)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// the bank shown is the account payroll would pay today, from the same source of truth as people
	x, err := bankacct.ResolveEmployee(ctx, db, core.TenantID(ctx), employeeID, bankacct.Today())
	if err != nil {
		return nil, err
	}
	if x.Effective != nil {
		s.BankName, s.BankLast4 = x.Effective.BankName, x.Effective.Last4
	}
	return &s, nil
}
