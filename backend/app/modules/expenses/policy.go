package expenses

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// defaultCategories are created for a tenant the first time it uses expenses.
var defaultCategories = []struct {
	Code, Name, Desc, GL string
	Order                int
	PerClaimNGN          int64 // whole naira; scaled per currency, 0 = no limit
	PerMonthNGN          int64
}{
	{"travel", "Travel", "Flights, intercity transport and visas", "expense:travel", 1, 800000, 0},
	{"accommodation", "Accommodation", "Hotels and lodging on approved trips", "expense:accommodation", 2, 600000, 0},
	{"meals", "Meals", "Meals while travelling or working late", "expense:meals", 3, 25000, 150000},
	{"transport", "Local transport", "Taxi, ride hailing, fuel and tolls", "expense:transport", 4, 40000, 250000},
	{"communication", "Phone and data", "Airtime, data bundles and phone bills", "expense:communication", 5, 30000, 60000},
	{"software", "Software and subscriptions", "SaaS tools and licences", "expense:software", 6, 250000, 0},
	{"office", "Office supplies", "Stationery, small equipment and refreshments", "expense:office", 7, 100000, 0},
	{"training", "Training", "Courses, books and conferences", "expense:training", 8, 500000, 0},
	{"client_entertainment", "Client entertainment", "Hosting clients and partners", "expense:entertainment", 9, 150000, 0},
	{"other", "Other", "Anything that does not fit another category", "expense:other", 10, 50000, 0},
}

// perNGN is the approximate number of units of a currency per 1 NGN, used only to
// scale the default policy to each entity currency. It is a seed default, not an FX rate.
var perNGN = map[string]float64{"NGN": 1, "KES": 0.086, "GHS": 0.0069, "CAD": 0.00092, "USD": 0.00067, "GBP": 0.0005, "EUR": 0.00059, "ZAR": 0.012}

func scaledMinor(ngnWhole int64, currency string) (int64, bool) {
	f, ok := perNGN[currency]
	if !ok {
		return 0, false
	}
	v := float64(ngnWhole) * f
	// round to a tidy whole amount
	step := 1.0
	switch {
	case v >= 100000:
		step = 5000
	case v >= 10000:
		step = 1000
	case v >= 1000:
		step = 50
	case v >= 100:
		step = 5
	case v >= 10:
		step = 1
	}
	whole := int64((v+step/2)/step) * int64(step)
	if whole < 1 {
		whole = 1
	}
	mult := int64(1)
	for i := 0; i < exponent(currency); i++ {
		mult *= 10
	}
	return whole * mult, true
}

// ensureDefaults creates categories, settings and default policy rules for a tenant on first use.
// It is idempotent and cheap once done (one indexed existence check).
func ensureDefaults(ctx context.Context, db core.DBTX, tenant uuid.UUID) error {
	var one int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM expense_categories WHERE tenant_id=$1 LIMIT 1`, tenant).Scan(&one)
	if err == nil {
		return nil
	}
	if err != sql.ErrNoRows {
		return err
	}
	return seedDefaults(ctx, db, tenant)
}

func seedDefaults(ctx context.Context, db core.DBTX, tenant uuid.UUID) error {
	if _, err := db.ExecContext(ctx, `INSERT INTO expense_settings (tenant_id) VALUES ($1) ON CONFLICT DO NOTHING`, tenant); err != nil {
		return err
	}
	for _, c := range defaultCategories {
		if _, err := db.ExecContext(ctx, `INSERT INTO expense_categories (tenant_id, code, name, description, gl_account, sort_order) VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (tenant_id, code) DO NOTHING`, tenant, c.Code, c.Name, c.Desc, c.GL, c.Order); err != nil {
			return err
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT currency FROM entities WHERE tenant_id=$1`, tenant)
	if err != nil {
		return err
	}
	var curs []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			rows.Close()
			return err
		}
		curs = append(curs, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	hasUSD := false
	for _, c := range curs {
		hasUSD = hasUSD || c == "USD"
	}
	if !hasUSD {
		curs = append(curs, "USD")
	}
	for _, cur := range curs {
		if !ValidCurrency(cur) {
			continue
		}
		if rcpt, ok := scaledMinor(5000, cur); ok {
			if _, err := db.ExecContext(ctx, `INSERT INTO expense_policy_rules (tenant_id, currency, receipt_required_above_minor) VALUES ($1,$2,$3)
				ON CONFLICT (tenant_id, coalesce(category_id,'00000000-0000-0000-0000-000000000000'::uuid), coalesce(entity_id,'00000000-0000-0000-0000-000000000000'::uuid), coalesce(grade_id,'00000000-0000-0000-0000-000000000000'::uuid), currency) DO NOTHING`,
				tenant, cur, rcpt); err != nil {
				return err
			}
		}
		for _, c := range defaultCategories {
			pc, ok := scaledMinor(c.PerClaimNGN, cur)
			if !ok || c.PerClaimNGN == 0 {
				continue
			}
			var pm any
			if c.PerMonthNGN > 0 {
				v, _ := scaledMinor(c.PerMonthNGN, cur)
				pm = v
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO expense_policy_rules (tenant_id, category_id, currency, per_claim_minor, per_month_minor)
				SELECT $1, id, $3, $4, $5 FROM expense_categories WHERE tenant_id=$1 AND code=$2
				ON CONFLICT (tenant_id, coalesce(category_id,'00000000-0000-0000-0000-000000000000'::uuid), coalesce(entity_id,'00000000-0000-0000-0000-000000000000'::uuid), coalesce(grade_id,'00000000-0000-0000-0000-000000000000'::uuid), currency) DO NOTHING`,
				tenant, c.Code, cur, pc, pm); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---- settings ----

type settings struct {
	WindowDays           int
	AllowFinanceOverride bool
	DistinctApprovers    bool
	FinanceSkipBelow     map[string]int64
}

func loadSettings(ctx context.Context, db core.DBTX, tenant uuid.UUID) (settings, error) {
	s := settings{WindowDays: 30, AllowFinanceOverride: true, DistinctApprovers: true, FinanceSkipBelow: map[string]int64{}}
	var raw []byte
	err := db.QueryRowContext(ctx, `SELECT submission_window_days, allow_finance_override, distinct_approvers, finance_skip_below FROM expense_settings WHERE tenant_id=$1`, tenant).
		Scan(&s.WindowDays, &s.AllowFinanceOverride, &s.DistinctApprovers, &raw)
	if err == sql.ErrNoRows {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	m := map[string]int64{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &m)
	}
	s.FinanceSkipBelow = m
	return s, nil
}

// ---- rules ----

type rule struct {
	ID                 uuid.UUID
	CategoryID         *uuid.UUID
	EntityID           *uuid.UUID
	GradeID            *uuid.UUID
	Currency           string
	PerClaim, PerMonth *int64
	ReceiptAbove       *int64
}

type ruleSet []rule

func loadRules(ctx context.Context, db core.DBTX, tenant uuid.UUID, currency string) (ruleSet, error) {
	q := `SELECT id, category_id, entity_id, grade_id, currency, per_claim_minor, per_month_minor, receipt_required_above_minor
		FROM expense_policy_rules WHERE tenant_id=$1`
	args := []any{tenant}
	if currency != "" {
		q += ` AND currency=$2`
		args = append(args, currency)
	}
	q += ` ORDER BY id`
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out ruleSet
	for rows.Next() {
		var r rule
		var cat, ent, gr uuid.NullUUID
		var pc, pm, ra sql.NullInt64
		if err := rows.Scan(&r.ID, &cat, &ent, &gr, &r.Currency, &pc, &pm, &ra); err != nil {
			return nil, err
		}
		if cat.Valid {
			v := cat.UUID
			r.CategoryID = &v
		}
		if ent.Valid {
			v := ent.UUID
			r.EntityID = &v
		}
		if gr.Valid {
			v := gr.UUID
			r.GradeID = &v
		}
		if pc.Valid {
			v := pc.Int64
			r.PerClaim = &v
		}
		if pm.Valid {
			v := pm.Int64
			r.PerMonth = &v
		}
		if ra.Valid {
			v := ra.Int64
			r.ReceiptAbove = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// limits are the resolved values for one (category, entity, grade, currency).
type limits struct {
	PerClaim, PerMonth, ReceiptAbove *int64
}

// resolve picks, per attribute, the most specific applicable rule that defines it.
// Specificity: category 4, grade 2, entity 1. A rule applies when each attribute
// it sets equals the subject's.
func (rs ruleSet) resolve(cat uuid.UUID, entity uuid.UUID, grade *uuid.UUID, currency string) limits {
	var out limits
	bestPC, bestPM, bestRA := -1, -1, -1
	for i := range rs {
		r := &rs[i]
		if r.Currency != currency {
			continue
		}
		score := 0
		if r.CategoryID != nil {
			if *r.CategoryID != cat {
				continue
			}
			score += 4
		}
		if r.GradeID != nil {
			if grade == nil || *r.GradeID != *grade {
				continue
			}
			score += 2
		}
		if r.EntityID != nil {
			if *r.EntityID != entity {
				continue
			}
			score++
		}
		if r.PerClaim != nil && score > bestPC {
			bestPC, out.PerClaim = score, r.PerClaim
		}
		if r.PerMonth != nil && score > bestPM {
			bestPM, out.PerMonth = score, r.PerMonth
		}
		if r.ReceiptAbove != nil && score > bestRA {
			bestRA, out.ReceiptAbove = score, r.ReceiptAbove
		}
	}
	return out
}

// ---- categories ----

type category struct {
	ID          uuid.UUID `json:"id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	GLAccount   string    `json:"gl_account"`
	Active      bool      `json:"active"`
	SortOrder   int       `json:"sort_order"`
}

func loadCategories(ctx context.Context, db core.DBTX, tenant uuid.UUID, activeOnly bool) ([]category, error) {
	q := `SELECT id, code, name, description, gl_account, active, sort_order FROM expense_categories WHERE tenant_id=$1`
	if activeOnly {
		q += ` AND active`
	}
	q += ` ORDER BY sort_order, code`
	rows, err := db.QueryContext(ctx, q, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []category{}
	for rows.Next() {
		var c category
		if err := rows.Scan(&c.ID, &c.Code, &c.Name, &c.Description, &c.GLAccount, &c.Active, &c.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func categoryIndex(cs []category) (byCode map[string]category, byID map[uuid.UUID]category) {
	byCode = map[string]category{}
	byID = map[uuid.UUID]category{}
	for _, c := range cs {
		byCode[c.Code] = c
		byID[c.ID] = c
	}
	return
}

func sortedKeys(m map[string]int64) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
