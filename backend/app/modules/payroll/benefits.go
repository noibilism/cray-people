package payroll

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// BenefitDeduction is the employee's share of a benefit premium (for example HMO) taken from pay.
type BenefitDeduction struct {
	EmployeeID uuid.UUID
	Code       string // payroll code, letters/digits/_/-, becomes DED:BEN-<code>
	Label      string
	Amount     int64 // minor units, > 0
	Currency   string
	PreTax     bool
}

// BenefitDeductions is the seam the benefits module satisfies: the premium deductions due for one entity
// and period in one currency. Payroll calls it once per calculation (a batch, never per employee).
// The default implementation reads the benefits module (benefits_module.go); emptyBenefits stays as the no-op.
type BenefitDeductions interface {
	DeductionsFor(ctx context.Context, db core.DBTX, tenantID, entityID uuid.UUID, period, currency string) ([]BenefitDeduction, error)
}

// NoBenefitDeductions is a provider that never returns anything (tests, tenants without the benefits module).
var NoBenefitDeductions BenefitDeductions = emptyBenefits{}

type emptyBenefits struct{}

func (emptyBenefits) DeductionsFor(context.Context, core.DBTX, uuid.UUID, uuid.UUID, string, string) ([]BenefitDeduction, error) {
	return nil, nil
}

var (
	benefitsMu       sync.RWMutex
	benefitsProvider BenefitDeductions = benefitsModule{}
)

// SetBenefitDeductions replaces the provider (tests, custom wiring). Nil restores the default, which reads
// the benefits module's enrolments.
func SetBenefitDeductions(p BenefitDeductions) {
	benefitsMu.Lock()
	defer benefitsMu.Unlock()
	if p == nil {
		p = benefitsModule{}
	}
	benefitsProvider = p
}

func benefitDeductions() BenefitDeductions {
	benefitsMu.RLock()
	defer benefitsMu.RUnlock()
	return benefitsProvider
}
