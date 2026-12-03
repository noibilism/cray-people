package payengine

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed rules/*.json
var embeddedRules embed.FS

// ErrNoRules is returned when no rule set is effective for a country/date.
var ErrNoRules = errors.New("payengine: no rule set for country and date")

// Contribution parties and bases.
const (
	PartyEmployee = "employee"
	PartyEmployer = "employer"

	BaseBasic       = "basic"       // prorated basic salary
	BasePensionable = "pensionable" // basic + pensionable earnings
	BaseGross       = "gross"       // all earnings
	BaseTaxable     = "taxable"     // taxable earnings
)

// Credit kinds.
const (
	CreditFlat          = "flat"            // fixed annual amount off the tax
	CreditBaseAtRate    = "base_at_rate"    // amount * rate off the tax (e.g. basic personal amount)
	CreditContribAtRate = "contrib_at_rate" // #nosec G101 -- name of a tax credit kind, not a credential; annual employee contributions (Codes) * rate
)

// RuleSet is one versioned statutory table for a country. Rules are DATA:
// they are loaded from embedded JSON (or supplied by the caller, e.g. from a
// DB) and never hard-coded in the engine. Every amount is in minor units of
// Currency; annual amounts are per year, rates are basis points.
type RuleSet struct {
	Country       string             `json:"country"`
	Currency      string             `json:"currency"`
	Version       string             `json:"version"`
	EffectiveFrom string             `json:"effective_from"` // YYYY-MM-DD, inclusive
	Mock          bool               `json:"mock"`
	Label         string             `json:"label"`
	Notes         string             `json:"notes,omitempty"`
	Tax           TaxRules           `json:"tax"`
	Contributions []ContributionRule `json:"contributions"`

	from time.Time
}

// From returns the parsed effective-from date.
func (r *RuleSet) From() time.Time { return r.from }

// TaxRules describes progressive income tax.
type TaxRules struct {
	Name               string              `json:"name"` // e.g. "PAYE"
	Bands              []Band              `json:"bands"`
	ConsolidatedRelief *ConsolidatedRelief `json:"consolidated_relief,omitempty"`
	RentRelief         *RentRelief         `json:"rent_relief,omitempty"`
	Credits            []TaxCredit         `json:"credits,omitempty"`
}

// Band is an annual band. UpToAnnual is the cumulative upper bound (0 on the
// last band means unbounded).
type Band struct {
	UpToAnnual int64 `json:"up_to_annual"`
	RateBp     int64 `json:"rate_bp"`
}

// ConsolidatedRelief (Nigeria CRA style): the higher of FixedAnnual and
// GrossPctBp of annual gross, plus ExtraGrossPctBp of annual gross.
type ConsolidatedRelief struct {
	FixedAnnual     int64 `json:"fixed_annual"`
	GrossPctBp      int64 `json:"gross_pct_bp"`
	ExtraGrossPctBp int64 `json:"extra_gross_pct_bp"`
}

// RentRelief deducts PctBp of annual rent paid, capped at CapAnnual.
type RentRelief struct {
	PctBp     int64 `json:"pct_bp"`
	CapAnnual int64 `json:"cap_annual"`
}

// TaxCredit reduces the computed tax (never below zero).
type TaxCredit struct {
	Code   string   `json:"code"`
	Label  string   `json:"label"`
	Kind   string   `json:"kind"`
	Amount int64    `json:"amount_annual,omitempty"`
	RateBp int64    `json:"rate_bp,omitempty"`
	Codes  []string `json:"codes,omitempty"`
}

// ContributionRule is a statutory contribution (pension, NHF, NSITF, SSNIT,
// NSSF, SHIF, housing levy, CPP, EI ...).
//
// The contribution base is chosen by Base, then clamped to the band
// [BaseFloorAnnual, BaseCapAnnual] (both annual, converted to per-period by
// dividing by periods-per-year; cap 0 = no cap): base = clamp(base-floor, 0,
// cap-floor). Amount = base * RateBp, raised to MinAmount (per period) when
// the base is positive.
type ContributionRule struct {
	Code            string `json:"code"`
	Label           string `json:"label"`
	Party           string `json:"party"`
	Category        string `json:"category"` // pension, housing, insurance, levy
	Tier            string `json:"tier,omitempty"`
	Base            string `json:"base"`
	RateBp          int64  `json:"rate_bp"`
	BaseFloorAnnual int64  `json:"base_floor_annual,omitempty"`
	BaseCapAnnual   int64  `json:"base_cap_annual,omitempty"`
	MinAmount       int64  `json:"min_amount,omitempty"`
	Deductible      bool   `json:"deductible,omitempty"` // employee only: reduces taxable income
	Overridable     bool   `json:"overridable,omitempty"`
	MinRateBp       int64  `json:"min_rate_bp,omitempty"`
}

// Validate checks structural soundness of a rule set.
func (r *RuleSet) Validate() error {
	if len(r.Country) != 2 || strings.ToUpper(r.Country) != r.Country {
		return fmt.Errorf("rules: bad country %q", r.Country)
	}
	if !ValidCurrency(r.Currency) {
		return fmt.Errorf("rules %s: bad currency %q", r.Country, r.Currency)
	}
	if r.Version == "" {
		return fmt.Errorf("rules %s: version required", r.Country)
	}
	t, err := time.Parse("2006-01-02", r.EffectiveFrom)
	if err != nil {
		return fmt.Errorf("rules %s/%s: effective_from: %w", r.Country, r.Version, err)
	}
	r.from = t
	if r.Mock && !strings.Contains(r.Label, "MOCK") {
		return fmt.Errorf("rules %s/%s: mock rule sets must carry a label containing MOCK", r.Country, r.Version)
	}
	if len(r.Tax.Bands) == 0 {
		return fmt.Errorf("rules %s/%s: at least one tax band", r.Country, r.Version)
	}
	var prev int64
	for i, b := range r.Tax.Bands {
		if b.RateBp < 0 || b.RateBp > 10000 {
			return fmt.Errorf("rules %s/%s: band %d rate out of range", r.Country, r.Version, i)
		}
		last := i == len(r.Tax.Bands)-1
		if last {
			if b.UpToAnnual != 0 {
				return fmt.Errorf("rules %s/%s: last band must be unbounded (up_to_annual 0)", r.Country, r.Version)
			}
			continue
		}
		if b.UpToAnnual <= prev {
			return fmt.Errorf("rules %s/%s: bands must be strictly ascending", r.Country, r.Version)
		}
		prev = b.UpToAnnual
	}
	seen := map[string]bool{}
	for _, c := range r.Contributions {
		if c.Code == "" || seen[c.Code] {
			return fmt.Errorf("rules %s/%s: contribution code %q empty or duplicated", r.Country, r.Version, c.Code)
		}
		seen[c.Code] = true
		if c.Party != PartyEmployee && c.Party != PartyEmployer {
			return fmt.Errorf("rules %s/%s: %s bad party", r.Country, r.Version, c.Code)
		}
		switch c.Base {
		case BaseBasic, BasePensionable, BaseGross, BaseTaxable:
		default:
			return fmt.Errorf("rules %s/%s: %s bad base %q", r.Country, r.Version, c.Code, c.Base)
		}
		if c.RateBp < 0 || c.RateBp > 10000 || c.BaseFloorAnnual < 0 || c.BaseCapAnnual < 0 ||
			(c.BaseCapAnnual != 0 && c.BaseCapAnnual <= c.BaseFloorAnnual) || c.MinAmount < 0 {
			return fmt.Errorf("rules %s/%s: %s has invalid numbers", r.Country, r.Version, c.Code)
		}
		if c.Deductible && c.Party != PartyEmployee {
			return fmt.Errorf("rules %s/%s: %s: only employee contributions can be deductible", r.Country, r.Version, c.Code)
		}
	}
	for _, cr := range r.Tax.Credits {
		switch cr.Kind {
		case CreditFlat, CreditBaseAtRate, CreditContribAtRate:
		default:
			return fmt.Errorf("rules %s/%s: credit %s bad kind", r.Country, r.Version, cr.Code)
		}
		for _, code := range cr.Codes {
			if !seen[code] {
				return fmt.Errorf("rules %s/%s: credit %s references unknown contribution %s", r.Country, r.Version, cr.Code, code)
			}
		}
	}
	return nil
}

// RuleBook holds versioned rule sets per country.
type RuleBook struct {
	byCountry map[string][]*RuleSet // sorted by effective date ascending
}

// NewRuleBook validates and indexes rule sets.
func NewRuleBook(sets []RuleSet) (*RuleBook, error) {
	rb := &RuleBook{byCountry: map[string][]*RuleSet{}}
	for i := range sets {
		rs := sets[i]
		if err := rs.Validate(); err != nil {
			return nil, err
		}
		for _, o := range rb.byCountry[rs.Country] {
			if o.from.Equal(rs.from) {
				return nil, fmt.Errorf("rules %s: duplicate effective date %s", rs.Country, rs.EffectiveFrom)
			}
		}
		rb.byCountry[rs.Country] = append(rb.byCountry[rs.Country], &rs)
	}
	for _, l := range rb.byCountry {
		sort.Slice(l, func(a, b int) bool { return l[a].from.Before(l[b].from) })
	}
	return rb, nil
}

// LoadRuleBook reads every *.json in dir of fsys (each file holds one RuleSet).
// Unknown JSON fields are rejected so typos in tables are caught.
func LoadRuleBook(fsys fs.FS, dir string) (*RuleBook, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, err
	}
	var sets []RuleSet
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := fs.ReadFile(fsys, dir+"/"+e.Name())
		if err != nil {
			return nil, err
		}
		var rs RuleSet
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&rs); err != nil {
			return nil, fmt.Errorf("rules file %s: %w", e.Name(), err)
		}
		sets = append(sets, rs)
	}
	return NewRuleBook(sets)
}

var (
	defaultBook     *RuleBook
	defaultBookErr  error
	defaultBookOnce sync.Once
)

// DefaultRules returns the embedded MOCK rule book (parsed once).
func DefaultRules() (*RuleBook, error) {
	defaultBookOnce.Do(func() {
		defaultBook, defaultBookErr = LoadRuleBook(embeddedRules, "rules")
	})
	return defaultBook, defaultBookErr
}

// Select returns the rule set effective on the given date (the latest one
// whose effective_from <= date).
func (rb *RuleBook) Select(country string, on time.Time) (*RuleSet, error) {
	list := rb.byCountry[strings.ToUpper(country)]
	day := time.Date(on.Year(), on.Month(), on.Day(), 0, 0, 0, 0, time.UTC)
	var found *RuleSet
	for _, rs := range list {
		if !rs.from.After(day) {
			found = rs
		}
	}
	if found == nil {
		return nil, fmt.Errorf("%w: %s on %s", ErrNoRules, country, day.Format("2006-01-02"))
	}
	return found, nil
}

// Countries lists countries with at least one rule set.
func (rb *RuleBook) Countries() []string {
	out := make([]string, 0, len(rb.byCountry))
	for c := range rb.byCountry {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// Versions lists every rule set (metadata view for a statutory-config endpoint).
func (rb *RuleBook) Versions() []*RuleSet {
	var out []*RuleSet
	for _, c := range rb.Countries() {
		out = append(out, rb.byCountry[c]...)
	}
	return out
}
