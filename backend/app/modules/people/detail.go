package people

import (
	"context"
	"strings"
	"sync"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// TabProvider lets another module fill one tab of the admin person page (time_off, devices, learning,
// performance, access). The people module reads none of those tables itself. A provider returns the JSON value
// for its tab; an error leaves the tab empty and is logged. Providers must apply their own permission checks
// using core.PrincipalFrom(ctx).
type TabProvider func(ctx context.Context, db core.DBTX, p *core.Principal, tenant, employee uuid.UUID) (any, error)

// PaySummaryProvider lets the payroll module add non-salary pay facts (pay group, frequency) to the pay block.
// The pay block is only built for principals holding payroll:read. Any key that looks like a salary figure is
// dropped, so the person page can never become a salary read path.
type PaySummaryProvider func(ctx context.Context, db core.DBTX, tenant, employee uuid.UUID) (map[string]any, error)

var (
	provMu       sync.RWMutex
	tabProviders = map[string]TabProvider{}
	payProvider  PaySummaryProvider
	detailTabs   = map[string]bool{"time_off": true, "devices": true, "learning": true, "performance": true, "access": true}
)

// RegisterDetailTab registers a provider for a tab name. It panics on an unknown tab name (programmer error).
func RegisterDetailTab(name string, fn TabProvider) {
	if !detailTabs[name] {
		panic("people: unknown detail tab " + name)
	}
	provMu.Lock()
	tabProviders[name] = fn
	provMu.Unlock()
}

// SetPaySummaryProvider registers the payroll module's pay summary function.
func SetPaySummaryProvider(fn PaySummaryProvider) {
	provMu.Lock()
	payProvider = fn
	provMu.Unlock()
}

func salaryKey(k string) bool {
	k = strings.ToLower(k)
	for _, bad := range []string{"salary", "base_pay", "gross", "net_pay", "ctc", "wage", "bonus"} {
		if strings.Contains(k, bad) {
			return true
		}
	}
	return false
}

type adminDetail struct {
	PersonRow
	DepartmentName        string           `json:"department_name"`
	ProbationEnd          *string          `json:"probation_end"`
	Grade                 string           `json:"grade"`
	GradeID               *string          `json:"grade_id"`
	CostCentre            string           `json:"cost_centre"`
	CostCentreID          *string          `json:"cost_centre_id"`
	LocationID            *string          `json:"location_id"`
	Overview              map[string]any   `json:"overview"`
	Job                   map[string]any   `json:"job"`
	Pay                   map[string]any   `json:"pay,omitempty"`
	Documents             []documentOut    `json:"documents"`
	Dependants            []dependantOut   `json:"dependants"`
	TimeOff               any              `json:"time_off"`
	Devices               any              `json:"devices"`
	Learning              any              `json:"learning"`
	Performance           any              `json:"performance"`
	Access                any              `json:"access"`
	Login                 core.LoginAccess `json:"login"`
	History               []historyOut     `json:"history"`
	ChangeRequestsPending int              `json:"change_requests_pending"`
	DirectReports         int              `json:"direct_reports"`
	IncompleteSteps       []string         `json:"incomplete_steps"`
}

// buildDetail assembles every tab block in a fixed number of queries.
func buildDetail(ctx context.Context, db core.DBTX, p *core.Principal, e *empRec) (*adminDetail, error) {
	tenant := p.TenantID
	pr, err := loadProfile(ctx, db, tenant, e.ID)
	if err != nil {
		return nil, err
	}
	d := &adminDetail{PersonRow: e.personRow(), DepartmentName: e.Dept, ProbationEnd: dateStrPtr(e.Probation), Grade: e.Grade, GradeID: uuidStrPtr(e.GradeID),
		CostCentre: e.CC, CostCentreID: uuidStrPtr(e.CCID), LocationID: uuidStrPtr(e.LocID)}
	legal := pr.LegalName
	if legal == "" {
		legal = e.name()
	}
	dobMask := ""
	if pr.DOBEnc != "" {
		dobMask = maskedAll
	}
	d.Overview = map[string]any{
		"legal_name": legal, "date_of_birth": nil, "date_of_birth_masked": dobMask, "work_email": e.Email, "personal_email": e.PersonalEmail, "phone": e.Phone,
		"home_address": pr.Address, "emergency_contact": emergencyContact(pr), "emergency_contact_name": pr.ECName, "emergency_contact_phone": pr.ECPhone,
		"emergency_contact_relationship": pr.ECRelation, "national_id_masked": maskLast4(pr.NationalIDL4), "tax_id_masked": maskLast4(pr.TaxIDL4),
	}
	for _, f := range bioFields {
		d.Overview[f] = pr.Bio[f]
	}
	d.Job = map[string]any{
		"job_title": e.Title, "department": e.Dept, "department_path": e.DeptPath, "grade": e.Grade, "cost_centre": e.CC, "location": e.Loc, "entity": e.EntityName, "manager_name": e.ManagerName,
		"manager_id": uuidStrPtr(e.ManagerID), "employment_type": e.EmpType, "start_date": dateStr(e.Start), "probation_end": dateStrPtr(e.Probation), "country": e.Country,
	}
	if d.Documents, err = listDocuments(ctx, db, tenant, e.ID, "/api/v1/admin/people/"+e.ID.String()+"/documents/"); err != nil {
		return nil, err
	}
	if d.Dependants, err = listDependants(ctx, db, tenant, e.ID); err != nil {
		return nil, err
	}
	if d.History, err = listHistory(ctx, db, tenant, e.ID, 100); err != nil {
		return nil, err
	}
	if d.IncompleteSteps, err = core.FailedHandlers(ctx, db, tenant, "employee.hired", e.ID); err != nil {
		return nil, err
	}
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM change_requests WHERE tenant_id = $1 AND employee_id = $2 AND status = 'pending'),
		(SELECT count(*) FROM employees WHERE tenant_id = $1 AND manager_id = $2 AND status <> 'terminated')`, tenant, e.ID).Scan(&d.ChangeRequestsPending, &d.DirectReports); err != nil {
		return nil, err
	}
	if p.Has("payroll:read") {
		pay := map[string]any{"currency": e.Currency, "payroll_link": "/admin/payroll?employee=" + e.ID.String(), "tax_id_masked": maskLast4(pr.TaxIDL4), "pension_pin_masked": maskLast4(pr.PensionPINL4)}
		b, err := activeBank(ctx, db, tenant, e.ID)
		if err != nil {
			return nil, err
		}
		if b != nil {
			pay["bank_name"], pay["account_name"], pay["bank_account_masked"] = b.BankName, b.AccountName, maskLast4(b.Last4)
			eff, hold := bankHold(b.EffectiveFrom)
			pay["bank_effective_from"], pay["bank_on_hold"] = eff, hold
		}
		if pay["bank_history"], err = bankHistory(ctx, db, tenant, e.ID); err != nil {
			return nil, err
		}
		provMu.RLock()
		pp := payProvider
		provMu.RUnlock()
		if pp != nil {
			extra, err := pp(ctx, db, tenant, e.ID)
			if err != nil {
				core.LogFor(ctx).Error("pay summary provider failed", "err", err.Error())
			}
			for k, v := range extra {
				if !salaryKey(k) {
					pay[k] = v
				}
			}
		}
		d.Pay = pay
		if err := recordAudit(ctx, "people.pay.view", e, nil, nil, true, nil); err != nil {
			return nil, err
		}
	}
	d.Devices, d.Access = []any{}, []any{}
	if d.Login, err = core.EmployeeLoginAccess(ctx, db, tenant, e.ID); err != nil {
		return nil, err
	}
	provMu.RLock()
	provs := make(map[string]TabProvider, len(tabProviders))
	for k, v := range tabProviders {
		provs[k] = v
	}
	provMu.RUnlock()
	for name, fn := range provs {
		// a savepoint keeps one failing provider from poisoning the request transaction
		sp, err := core.BeginSavepoint(ctx, db, "people_tab")
		if err != nil {
			return nil, err
		}
		v, err := fn(ctx, db, p, tenant, e.ID)
		if err != nil {
			core.LogFor(ctx).Error("detail tab provider failed", "tab", name, "err", err.Error())
			if rerr := sp.Rollback(ctx, db); rerr != nil {
				return nil, rerr
			}
			continue
		}
		if err := sp.Release(ctx, db); err != nil {
			return nil, err
		}
		switch name {
		case "time_off":
			d.TimeOff = v
		case "devices":
			d.Devices = v
		case "learning":
			d.Learning = v
		case "performance":
			d.Performance = v
		case "access":
			d.Access = v
		}
	}
	return d, nil
}
