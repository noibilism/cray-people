package payroll

import (
	"context"
	"strconv"
	"sync"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/payengine"
	"crayhr/app/modules/payroll/ledger"
)

// Settings is the per-tenant payroll configuration.
type Settings struct {
	PayoutProvider  string `json:"payout_provider"`
	LedgerProvider  string `json:"ledger_provider"`
	CashAccount     string `json:"cash_account"`
	VariancePct     int    `json:"variance_flag_pct"`
	LedgerActive    string `json:"ledger_active,omitempty"` // provider actually used (noop when LedgerTrack is not configured)
	PayoutAvailable bool   `json:"payout_configured"`
}

func loadSettings(ctx context.Context, db core.DBTX, tenant uuid.UUID) (Settings, error) {
	s := Settings{PayoutProvider: "mock", LedgerProvider: "noop", CashAccount: "main", VariancePct: 10}
	err := db.QueryRowContext(ctx, `SELECT payout_provider, ledger_provider, cash_account, variance_flag_pct FROM payroll_settings WHERE tenant_id=$1`, tenant).
		Scan(&s.PayoutProvider, &s.LedgerProvider, &s.CashAccount, &s.VariancePct)
	if err != nil && !isNoRows(err) {
		return s, err
	}
	return s, nil
}

var (
	providerMu sync.RWMutex
	providers  = map[string]payengine.PayoutProvider{"mock": payengine.NewMockProvider(), "cray": payengine.CrayProvider{}}
)

// SetPayoutProvider replaces a named payout provider (tests inject failing providers; production wiring
// may register a configured Cray provider here).
func SetPayoutProvider(name string, p payengine.PayoutProvider) {
	providerMu.Lock()
	providers[name] = p
	providerMu.Unlock()
}

func payoutProvider(name string) payengine.PayoutProvider {
	providerMu.RLock()
	defer providerMu.RUnlock()
	if p, ok := providers[name]; ok {
		return p
	}
	return payengine.CrayProvider{}
}

var (
	ledgerMu       sync.RWMutex
	ledgerOverride ledger.Provider
	ledgerEnv      ledger.Provider
	ledgerEnvWhy   string
	ledgerEnvOnce  sync.Once
)

// SetLedgerProvider forces a ledger provider for every tenant (tests, custom wiring). Pass nil to restore
// selection by tenant setting and environment.
func SetLedgerProvider(p ledger.Provider) {
	ledgerMu.Lock()
	ledgerOverride = p
	ledgerMu.Unlock()
}

// ledgerProviderFor picks the ledger backend: an explicit override, otherwise the tenant setting
// (noop or ledgertrack); ledgertrack needs LEDGERTRACK_URL and LEDGERTRACK_TOKEN, else NoopLedger.
func ledgerProviderFor(setting string) ledger.Provider {
	ledgerMu.RLock()
	o := ledgerOverride
	ledgerMu.RUnlock()
	if o != nil {
		return o
	}
	if setting != "ledgertrack" {
		return ledger.NoopLedger{}
	}
	ledgerEnvOnce.Do(func() { ledgerEnv, ledgerEnvWhy = ledger.FromEnv() })
	return ledgerEnv
}

// GetSettings handles GET /admin/payroll/settings.
func GetSettings(ctx contractshttp.Context) contractshttp.Response {
	s, err := loadSettings(ctx, dbFor(ctx), core.TenantID(ctx))
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	s.LedgerActive = ledgerProviderFor(s.LedgerProvider).Name()
	s.PayoutAvailable = s.PayoutProvider == "mock"
	return core.OK(ctx, s)
}

type settingsPatch struct {
	PayoutProvider *string `json:"payout_provider" validate:"omitempty,oneof=mock cray"`
	LedgerProvider *string `json:"ledger_provider" validate:"omitempty,oneof=noop ledgertrack"`
	CashAccount    *string `json:"cash_account" validate:"omitempty,max=40"`
	VariancePct    *int    `json:"variance_flag_pct" validate:"omitempty,min=1,max=100"`
}

// PatchSettings handles PATCH /admin/payroll/settings (needs payroll:pay: it selects who moves the money).
func PatchSettings(ctx contractshttp.Context) contractshttp.Response {
	var req settingsPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if req.CashAccount != nil && !validCash(*req.CashAccount) {
		return core.Fail(ctx, validation("cash_account", "use lower case letters, digits, _ and -"))
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	before, err := loadSettings(ctx, db, tenant)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	after := before
	if req.PayoutProvider != nil {
		after.PayoutProvider = *req.PayoutProvider
	}
	if req.LedgerProvider != nil {
		after.LedgerProvider = *req.LedgerProvider
	}
	if req.CashAccount != nil {
		after.CashAccount = *req.CashAccount
	}
	if req.VariancePct != nil {
		after.VariancePct = *req.VariancePct
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO payroll_settings (tenant_id, payout_provider, ledger_provider, cash_account, variance_flag_pct, updated_by, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,now()) ON CONFLICT (tenant_id) DO UPDATE SET payout_provider=EXCLUDED.payout_provider, ledger_provider=EXCLUDED.ledger_provider,
		cash_account=EXCLUDED.cash_account, variance_flag_pct=EXCLUDED.variance_flag_pct, updated_by=EXCLUDED.updated_by, updated_at=now()`,
		tenant, after.PayoutProvider, after.LedgerProvider, after.CashAccount, after.VariancePct, actor(ctx).UserID); err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.settings.update", ObjectType: "payroll_settings", ObjectID: tenant.String(), Sensitive: true,
		Before: before, After: after})
	after.LedgerActive = ledgerProviderFor(after.LedgerProvider).Name()
	after.PayoutAvailable = after.PayoutProvider == "mock"
	return core.OK(ctx, after)
}

func validCash(s string) bool {
	if s == "" || len(s) > 40 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// ---------- statutory configuration view ----------

type statutoryOut struct {
	Code          string   `json:"code"`
	Name          string   `json:"name"`
	Country       string   `json:"country"`
	Kind          string   `json:"kind"` // income_tax | contribution
	Party         string   `json:"party,omitempty"`
	Category      string   `json:"category,omitempty"`
	EmployeeRate  *float64 `json:"employee_rate"` // percent
	EmployerRate  *float64 `json:"employer_rate"`
	CapMinor      *int64   `json:"cap_minor"`
	Currency      string   `json:"currency"`
	DueDay        string   `json:"due_day"`
	Description   string   `json:"description"`
	Version       string   `json:"version"`
	EffectiveFrom string   `json:"effective_from"`
	Mock          bool     `json:"mock"`
	Label         string   `json:"label"`
}

var statutoryOnce sync.Once
var statutoryRows []statutoryOut

func statutoryView() []statutoryOut {
	statutoryOnce.Do(func() {
		rb, err := payengine.DefaultRules()
		if err != nil {
			return
		}
		for _, rs := range rb.Versions() {
			base := statutoryOut{Country: rs.Country, Currency: rs.Currency, Version: rs.Version, EffectiveFrom: rs.EffectiveFrom, Mock: rs.Mock, Label: rs.Label}
			tax := base
			tax.Code, tax.Kind = "PAYE", "income_tax"
			tax.Name = rs.Tax.Name
			if tax.Name == "" {
				tax.Name = "Income tax"
			}
			tax.DueDay = "10th of next month"
			tax.Description = taxDescription(rs)
			statutoryRows = append(statutoryRows, tax)
			for _, c := range rs.Contributions {
				o := base
				o.Code, o.Name, o.Kind, o.Party, o.Category = c.Code, c.Label, "contribution", c.Party, c.Category
				rate := float64(c.RateBp) / 100
				if c.Party == "employee" {
					o.EmployeeRate = &rate
				} else {
					o.EmployerRate = &rate
				}
				if c.BaseCapAnnual > 0 {
					cp := c.BaseCapAnnual
					o.CapMinor = &cp
				}
				o.DueDay = "15th of next month"
				o.Description = "Base: " + c.Base + "; party: " + c.Party + "; category: " + c.Category
				statutoryRows = append(statutoryRows, o)
			}
		}
	})
	return statutoryRows
}

func taxDescription(rs *payengine.RuleSet) string {
	return "Progressive annual bands (" + strconv.Itoa(len(rs.Tax.Bands)) + "), annualised from the period's taxable pay. " + rs.Label
}

// StatutoryConfig handles GET /admin/payroll/statutory-config. Optional filter ?country=NG.
func StatutoryConfig(ctx contractshttp.Context) contractshttp.Response {
	country := ctx.Request().Query("country")
	out := []statutoryOut{}
	for _, r := range statutoryView() {
		if country == "" || r.Country == country {
			out = append(out, r)
		}
	}
	if country != "" && len(out) == 0 {
		return core.Fail(ctx, validation("country", "no statutory rules for this country"))
	}
	return core.OK(ctx, out)
}
