package timeoff

import (
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
)

// policy is one row of leave_policies in domain form.
type policy struct {
	ID                uuid.UUID
	TypeID            uuid.UUID
	EntityID          *uuid.UUID
	GradeID           *uuid.UUID
	Name              string
	Annual            Days
	Accrual           string // upfront | monthly | none
	CarryMax          Days
	CarryExpiryMonths int
	Cap               *Days
	Enforce           bool
	MaxPerRequest     *Days
	EffectiveFrom     time.Time
}

// pickPolicy resolves the policy that applies to an employee for a leave type: an entity-specific policy
// beats a grade-specific one, which beats the tenant-wide default; the latest effective_from wins.
func pickPolicy(all []policy, typeID, entityID uuid.UUID, gradeID *uuid.UUID, asOf time.Time) *policy {
	var best *policy
	score := func(p *policy) int {
		s := 0
		if p.EntityID != nil {
			s += 2
		}
		if p.GradeID != nil {
			s++
		}
		return s
	}
	for i := range all {
		p := &all[i]
		if p.TypeID != typeID || p.EffectiveFrom.After(asOf) {
			continue
		}
		if p.EntityID != nil && *p.EntityID != entityID {
			continue
		}
		if p.GradeID != nil && (gradeID == nil || *p.GradeID != *gradeID) {
			continue
		}
		if best == nil || score(p) > score(best) || (score(p) == score(best) && p.EffectiveFrom.After(best.EffectiveFrom)) {
			best = p
		}
	}
	return best
}

// entry is a ledger row to be written.
type entry struct {
	Type      string
	Days      Days
	Year      int
	Effective time.Time
	Expires   *time.Time
	RefKey    string
	Note      string
}

func roundHalf(d Days) Days {
	return Days(math.Round(float64(d)/50) * 50)
}

// entitlement is the policy's annual entitlement for a year, pro-rated by whole months for the year the
// employee joined and rounded to the nearest half day. 0 when the employee had not joined yet.
func entitlement(pol policy, start time.Time, year int) Days {
	if start.Year() > year {
		return 0
	}
	months := 12
	if start.Year() == year {
		months = 12 - int(start.Month()) + 1
	}
	total := pol.Annual
	if months < 12 {
		total = roundHalf(Days(math.Round(float64(pol.Annual) * float64(months) / 12)))
	}
	if pol.Cap != nil && total > *pol.Cap {
		total = *pol.Cap
	}
	return total
}

// planYear returns the ledger entries a (employee, type) needs for a leave year: the grant or monthly accruals
// up to asOf, and the carry-over from the previous year. All rows carry a ref_key, so writing them twice is a no-op.
// prevClosing is the previous year's balance before carry-out; hasPrev says whether the employee existed then.
func planYear(pol policy, start time.Time, year int, asOf time.Time, prevClosing Days, hasPrev bool) []entry {
	var out []entry
	if pol.Accrual == "none" || start.Year() > year {
		return out
	}
	total := entitlement(pol, start, year)
	jan1 := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	first := 1
	if start.Year() == year {
		first = int(start.Month())
	}
	switch pol.Accrual {
	case "upfront":
		if total > 0 && year <= asOf.Year()+1 {
			eff := jan1
			if start.After(eff) {
				eff = day(start)
			}
			out = append(out, entry{Type: "accrual", Days: total, Year: year, Effective: eff, RefKey: fmt.Sprintf("grant:%d", year), Note: "Annual entitlement"})
		}
	case "monthly":
		count := 12 - first + 1
		last := 0
		switch {
		case year < asOf.Year():
			last = 12
		case year == asOf.Year():
			last = int(asOf.Month())
		}
		if total > 0 && last >= first {
			base := Days(math.Round(float64(total) / float64(count)))
			for m := first; m <= last; m++ {
				amt := base
				if m == 12 {
					amt = total - base*Days(count-1)
				}
				if amt <= 0 {
					continue
				}
				eff := time.Date(year, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
				out = append(out, entry{Type: "accrual", Days: amt, Year: year, Effective: eff, RefKey: fmt.Sprintf("acc:%d-%02d", year, m), Note: "Monthly accrual"})
			}
		}
	}
	if pol.CarryMax > 0 && hasPrev && prevClosing > 0 && year <= asOf.Year()+1 {
		carry := prevClosing
		if carry > pol.CarryMax {
			carry = pol.CarryMax
		}
		var exp *time.Time
		if pol.CarryExpiryMonths > 0 {
			e := jan1.AddDate(0, pol.CarryExpiryMonths, -1)
			exp = &e
		}
		out = append(out,
			entry{Type: "carry_out", Days: -carry, Year: year - 1, Effective: jan1.AddDate(0, 0, -1), RefKey: fmt.Sprintf("carry:%d:out", year), Note: fmt.Sprintf("Carried into %d", year)},
			entry{Type: "carry_over", Days: carry, Year: year, Effective: jan1, Expires: exp, RefKey: fmt.Sprintf("carry:%d:in", year), Note: fmt.Sprintf("Carried over from %d", year-1)},
		)
	}
	return out
}

// planExpiry returns the expiry entry for a carry-over that has lapsed: whatever part of it was not used
// (usage inside the leave year up to the expiry date consumes the carry-over first) is removed.
func planExpiry(carry Days, expires time.Time, year int, usedBefore Days, asOf time.Time) *entry {
	if expires.After(asOf) {
		return nil
	}
	if usedBefore > carry {
		usedBefore = carry
	}
	if usedBefore < 0 {
		usedBefore = 0
	}
	unused := carry - usedBefore
	if unused <= 0 {
		return nil
	}
	return &entry{Type: "expiry", Days: -unused, Year: year, Effective: expires, RefKey: fmt.Sprintf("exp:%d", year), Note: "Carry-over expired"}
}
