package expenses

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

type lineReq struct {
	Category    string `json:"category" validate:"required,max=40"`
	AmountMinor int64  `json:"amount_minor" validate:"required,gt=0"`
	Date        string `json:"date" validate:"required,max=10"`
	Description string `json:"description" validate:"max=300"`
	Merchant    string `json:"merchant" validate:"max=120"`
}

type claimReq struct {
	Category    string    `json:"category" validate:"omitempty,max=40"`
	AmountMinor int64     `json:"amount_minor" validate:"omitempty,gt=0"`
	Date        string    `json:"date" validate:"omitempty,max=10"`
	Currency    string    `json:"currency" validate:"required,len=3"`
	Description string    `json:"description" validate:"required,notblank,max=500"`
	Merchant    string    `json:"merchant" validate:"max=120"`
	Lines       []lineReq `json:"lines" validate:"omitempty,max=20,dive"`
}

type claimPatch struct {
	Category    *string    `json:"category" validate:"omitempty,max=40"`
	AmountMinor *int64     `json:"amount_minor" validate:"omitempty,gt=0"`
	Date        *string    `json:"date" validate:"omitempty,max=10"`
	Currency    *string    `json:"currency" validate:"omitempty,len=3"`
	Description *string    `json:"description" validate:"omitempty,notblank,max=500"`
	Merchant    *string    `json:"merchant" validate:"omitempty,max=120"`
	Lines       *[]lineReq `json:"lines" validate:"omitempty,min=1,max=20,dive"`
}

type reasonReq struct {
	Reason string `json:"reason" validate:"required,notblank,min=3,max=1000"`
}

type messageReq struct {
	Message string `json:"message" validate:"required,notblank,min=3,max=1000"`
}

type batchPayReq struct {
	IDs       []string `json:"ids" validate:"required,min=1,max=200"`
	Reference string   `json:"reference" validate:"omitempty,min=6,max=40"`
}

func parseDate(s string) (time.Time, error) {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		return d, fmt.Errorf("must be a date like 2026-03-31")
	}
	if d.Year() < 2000 || d.After(time.Now().UTC().AddDate(5, 0, 0)) {
		return d, fmt.Errorf("is out of range")
	}
	return d, nil
}

func buildLine(l lineReq, byCode map[string]category, field string, errs map[string]string) (lineIn, bool) {
	c, ok := byCode[l.Category]
	if !ok || !c.Active {
		errs[field+"category"] = "is not an active category"
		return lineIn{}, false
	}
	d, err := parseDate(l.Date)
	if err != nil {
		errs[field+"date"] = err.Error()
		return lineIn{}, false
	}
	if l.AmountMinor > maxAmountMinor {
		errs[field+"amount_minor"] = "is too large"
		return lineIn{}, false
	}
	return lineIn{CategoryID: c.ID, CategoryCode: c.Code, Amount: l.AmountMinor, Date: d, Description: strings.TrimSpace(l.Description), Merchant: strings.TrimSpace(l.Merchant)}, true
}

// buildClaimInput validates a create request against the active categories.
func buildClaimInput(r claimReq, cats []category) (claimIn, error) {
	byCode, _ := categoryIndex(cats)
	errs := map[string]string{}
	in := claimIn{Currency: strings.ToUpper(r.Currency), Description: strings.TrimSpace(r.Description), Merchant: strings.TrimSpace(r.Merchant)}
	if !ValidCurrency(in.Currency) {
		errs["currency"] = "is not a supported currency"
	}
	switch {
	case len(r.Lines) > 0:
		if r.Category != "" || r.AmountMinor != 0 || r.Date != "" {
			errs["lines"] = "use either lines or category, amount_minor and date, not both"
		}
		for i, l := range r.Lines {
			if ln, ok := buildLine(l, byCode, fmt.Sprintf("lines.%d.", i), errs); ok {
				in.Lines = append(in.Lines, ln)
			}
		}
	default:
		if r.Category == "" {
			errs["category"] = "is required"
		}
		if r.AmountMinor == 0 {
			errs["amount_minor"] = "is required"
		}
		if r.Date == "" {
			errs["date"] = "is required"
		}
		if len(errs) == 0 {
			if ln, ok := buildLine(lineReq{Category: r.Category, AmountMinor: r.AmountMinor, Date: r.Date, Description: "", Merchant: r.Merchant}, byCode, "", errs); ok {
				in.Lines = append(in.Lines, ln)
			}
		}
	}
	if len(errs) == 0 {
		if _, err := in.total(); err != nil {
			errs["amount_minor"] = "total is too large"
		}
	}
	if len(errs) > 0 {
		return in, core.ErrValidation(errs)
	}
	return in, nil
}

// currentLines loads the stored lines as input lines (for PATCH merging).
func (in *claimIn) fromStored(lines []lineOut, byCode map[string]category) {
	for _, l := range lines {
		c := byCode[l.Category]
		d, _ := time.Parse("2006-01-02", l.Date)
		in.Lines = append(in.Lines, lineIn{CategoryID: c.ID, CategoryCode: c.Code, Amount: l.AmountMinor, Date: d, Description: l.Description, Merchant: l.Merchant})
	}
}

func parseUUIDs(ss []string) ([]uuid.UUID, error) {
	seen := map[uuid.UUID]bool{}
	out := make([]uuid.UUID, 0, len(ss))
	for _, s := range ss {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, core.ErrValidation(map[string]string{"ids": "must be a list of claim ids"})
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}
