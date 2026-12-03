package payroll

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/modules/benefits"
)

// benefitsModule feeds the benefits module's premiums (HMO, life, pension add-on...) into the run as
// employee deductions. It is the default BenefitDeductions provider; SetBenefitDeductions replaces it.
type benefitsModule struct{}

func (benefitsModule) DeductionsFor(ctx context.Context, db core.DBTX, _, entityID uuid.UUID, period, currency string) ([]BenefitDeduction, error) {
	ds, err := benefits.BenefitDeductions(ctx, db, entityID, period)
	if err != nil {
		return nil, err
	}
	out := make([]BenefitDeduction, 0, len(ds))
	for _, d := range ds {
		if d.EmployeeAmountMinor <= 0 || d.Currency != currency {
			continue
		}
		label := d.PlanName
		if d.ProviderName != "" {
			label += " (" + d.ProviderName + ")"
		}
		out = append(out, BenefitDeduction{EmployeeID: d.EmployeeID, Code: strings.TrimPrefix(d.Code, "BEN-"), Label: label, Amount: d.EmployeeAmountMinor, Currency: d.Currency})
	}
	return out, nil
}
