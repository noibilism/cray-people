package expenses

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// ---- input model ----

type lineIn struct {
	CategoryID   uuid.UUID
	CategoryCode string
	Amount       int64
	Date         time.Time
	Description  string
	Merchant     string
}

type claimIn struct {
	Currency    string
	Description string
	Merchant    string
	Lines       []lineIn
}

func (in claimIn) total() (int64, error) {
	var t int64
	for _, l := range in.Lines {
		if l.Amount <= 0 || l.Amount > maxAmountMinor {
			return 0, fmt.Errorf("amount out of range")
		}
		t += l.Amount
		if t > maxAmountMinor {
			return 0, fmt.Errorf("total out of range")
		}
	}
	return t, nil
}

func (in claimIn) primary() lineIn {
	best := in.Lines[0]
	for _, l := range in.Lines[1:] {
		if l.Amount > best.Amount {
			best = l
		}
	}
	return best
}

func (in claimIn) latestDate() time.Time {
	d := in.Lines[0].Date
	for _, l := range in.Lines[1:] {
		if l.Date.After(d) {
			d = l.Date
		}
	}
	return d
}

// ---- persistence ----

func insertLines(ctx context.Context, db core.DBTX, tenant, claimID uuid.UUID, currency string, lines []lineIn) error {
	if len(lines) == 0 {
		return nil
	}
	var sb strings.Builder
	args := make([]any, 0, len(lines)*8)
	sb.WriteString(`INSERT INTO expense_claim_lines (tenant_id, claim_id, position, category_id, description, merchant, expense_date, amount_minor, currency) VALUES `)
	for i, l := range lines {
		if i > 0 {
			sb.WriteByte(',')
		}
		n := len(args)
		fmt.Fprintf(&sb, "($%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d)", n+1, n+2, n+3, n+4, n+5, n+6, n+7, n+8, n+9)
		args = append(args, tenant, claimID, i, l.CategoryID, l.Description, l.Merchant, l.Date.Format("2006-01-02"), l.Amount, currency)
	}
	_, err := db.ExecContext(ctx, sb.String(), args...)
	return err
}

func insertClaim(ctx context.Context, db core.DBTX, tenant uuid.UUID, emp *empRef, actor uuid.UUID, in claimIn) (uuid.UUID, error) {
	total, err := in.total()
	if err != nil {
		return uuid.Nil, err
	}
	prim := in.primary()
	merchant := in.Merchant
	if merchant == "" {
		merchant = prim.Merchant
	}
	var id uuid.UUID
	for i := 0; i < 6; i++ {
		err = db.QueryRowContext(ctx, `INSERT INTO expense_claims
			(tenant_id, claim_number, employee_id, entity_id, department_id, grade_id, category_id, description, merchant, amount_minor, currency, expense_date, status, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'draft',$13)
			ON CONFLICT (tenant_id, claim_number) DO NOTHING RETURNING id`,
			tenant, "EXP-"+randBase32(8), emp.ID, emp.EntityID, emp.DeptID, emp.GradeID, prim.CategoryID, in.Description, merchant, total, in.Currency,
			in.latestDate().Format("2006-01-02"), actor).Scan(&id)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return uuid.Nil, err
		}
		break
	}
	if id == uuid.Nil {
		return uuid.Nil, fmt.Errorf("could not allocate a claim number")
	}
	if err := insertLines(ctx, db, tenant, id, in.Currency, in.Lines); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// replaceClaim rewrites the editable content of a claim and its lines.
func replaceClaim(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, in claimIn) error {
	total, err := in.total()
	if err != nil {
		return err
	}
	prim := in.primary()
	merchant := in.Merchant
	if merchant == "" {
		merchant = prim.Merchant
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM expense_claim_lines WHERE tenant_id=$1 AND claim_id=$2`, tenant, id); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `UPDATE expense_claims SET category_id=$3, description=$4, merchant=$5, amount_minor=$6, currency=$7, expense_date=$8,
		version=version+1, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenant, id, prim.CategoryID, in.Description, merchant, total, in.Currency, in.latestDate().Format("2006-01-02")); err != nil {
		return err
	}
	return insertLines(ctx, db, tenant, id, in.Currency, in.Lines)
}

func addHistory(ctx context.Context, db core.DBTX, tenant, claimID uuid.UUID, action, from, to string, actor *uuid.UUID, actorName, note string) error {
	var f, t any
	if from != "" {
		f = from
	}
	if to != "" {
		t = to
	}
	var a any
	if actor != nil {
		a = *actor
	}
	if len(note) > 1000 {
		note = note[:1000]
	}
	_, err := db.ExecContext(ctx, `INSERT INTO expense_history (tenant_id, claim_id, action, from_status, to_status, actor_user_id, actor_name, note, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8, clock_timestamp())`,
		tenant, claimID, action, f, t, a, actorName, note)
	return err
}

// ---- flags ----

type flagLine struct {
	CategoryID uuid.UUID
	Code, Name string
	Amount     int64
	Date       time.Time
}

type flagResult struct {
	Flags   []string
	Details map[string]any
	Message string
	Matches []uuid.UUID // claims whose duplicate flag should be refreshed
}

var alcoholRe = regexp.MustCompile(`(?i)\b(beer|beers|wine|wines|whisky|whiskey|vodka|liquor|cocktail|cocktails|champagne|brewery|tequila|brandy|cognac|spirits|nightclub)\b`)

// computeFlags evaluates every policy flag for a claim from stored data.
func computeFlags(ctx context.Context, db core.DBTX, tenant, claimID uuid.UUID) (*flagResult, string, error) {
	var (
		empID, entityID                  uuid.UUID
		gradeID                          uuid.NullUUID
		currency, desc, merchant, status string
		submitted                        sql.NullTime
		receipts                         int
	)
	err := db.QueryRowContext(ctx, `SELECT employee_id, entity_id, grade_id, currency, description, merchant, status, submitted_at, receipts_count
		FROM expense_claims WHERE tenant_id=$1 AND id=$2`, tenant, claimID).Scan(&empID, &entityID, &gradeID, &currency, &desc, &merchant, &status, &submitted, &receipts)
	if err != nil {
		return nil, "", err
	}
	var grade *uuid.UUID
	if gradeID.Valid {
		g := gradeID.UUID
		grade = &g
	}
	rows, err := db.QueryContext(ctx, `SELECT l.category_id, cat.code, cat.name, l.amount_minor, l.expense_date, l.description, l.merchant
		FROM expense_claim_lines l JOIN expense_categories cat ON cat.tenant_id=l.tenant_id AND cat.id=l.category_id
		WHERE l.tenant_id=$1 AND l.claim_id=$2 ORDER BY l.position`, tenant, claimID)
	if err != nil {
		return nil, "", err
	}
	var lines []flagLine
	var text strings.Builder
	text.WriteString(desc + " " + merchant)
	for rows.Next() {
		var l flagLine
		var ld, lm string
		if err := rows.Scan(&l.CategoryID, &l.Code, &l.Name, &l.Amount, &l.Date, &ld, &lm); err != nil {
			rows.Close()
			return nil, "", err
		}
		text.WriteString(" " + ld + " " + lm)
		lines = append(lines, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	res := &flagResult{Details: map[string]any{}}
	if len(lines) == 0 {
		return res, status, nil
	}
	st, err := loadSettings(ctx, db, tenant)
	if err != nil {
		return nil, "", err
	}
	rules, err := loadRules(ctx, db, tenant, currency)
	if err != nil {
		return nil, "", err
	}
	var msgs []string
	add := func(code string) {
		for _, f := range res.Flags {
			if f == code {
				return
			}
		}
		res.Flags = append(res.Flags, code)
	}

	// per category totals on this claim
	type catSum struct {
		id     uuid.UUID
		code   string
		name   string
		amount int64
		min    time.Time
		max    time.Time
	}
	sums := map[uuid.UUID]*catSum{}
	var order []uuid.UUID
	for _, l := range lines {
		s := sums[l.CategoryID]
		if s == nil {
			s = &catSum{id: l.CategoryID, code: l.Code, name: l.Name, min: l.Date, max: l.Date}
			sums[l.CategoryID] = s
			order = append(order, l.CategoryID)
		}
		s.amount += l.Amount
		if l.Date.Before(s.min) {
			s.min = l.Date
		}
		if l.Date.After(s.max) {
			s.max = l.Date
		}
	}

	// over limit (per claim and per month)
	over := []map[string]any{}
	for _, cid := range order {
		s := sums[cid]
		lim := rules.resolve(cid, entityID, grade, currency)
		if lim.PerClaim != nil && s.amount > *lim.PerClaim {
			add(FlagOverLimit)
			over = append(over, map[string]any{"category": s.code, "scope": "claim", "limit_minor": *lim.PerClaim, "amount_minor": s.amount})
			msgs = append(msgs, fmt.Sprintf("%s limit is %s per claim; this claim has %s.", s.name, FormatMoney(*lim.PerClaim, currency), FormatMoney(s.amount, currency)))
		}
		if lim.PerMonth != nil {
			first := time.Date(s.min.Year(), s.min.Month(), 1, 0, 0, 0, 0, time.UTC)
			next := time.Date(s.max.Year(), s.max.Month()+1, 1, 0, 0, 0, 0, time.UTC)
			mrows, err := db.QueryContext(ctx, `SELECT date_trunc('month', l.expense_date)::date, coalesce(sum(l.amount_minor),0)
				FROM expense_claim_lines l JOIN expense_claims c ON c.tenant_id=l.tenant_id AND c.id=l.claim_id
				WHERE l.tenant_id=$1 AND c.employee_id=$2 AND c.currency=$3 AND c.id<>$4 AND c.status NOT IN ('draft','withdrawn','rejected')
				  AND l.category_id=$5 AND l.expense_date >= $6 AND l.expense_date < $7 GROUP BY 1`,
				tenant, empID, currency, claimID, cid, first.Format("2006-01-02"), next.Format("2006-01-02"))
			if err != nil {
				return nil, "", err
			}
			other := map[string]int64{}
			for mrows.Next() {
				var m time.Time
				var v int64
				if err := mrows.Scan(&m, &v); err != nil {
					mrows.Close()
					return nil, "", err
				}
				other[m.Format("2006-01")] = v
			}
			mrows.Close()
			if err := mrows.Err(); err != nil {
				return nil, "", err
			}
			mine := map[string]int64{}
			for _, l := range lines {
				if l.CategoryID == cid {
					mine[l.Date.Format("2006-01")] += l.Amount
				}
			}
			months := make([]string, 0, len(mine))
			for m := range mine {
				months = append(months, m)
			}
			sort.Strings(months)
			for _, m := range months {
				if tot := mine[m] + other[m]; tot > *lim.PerMonth {
					add(FlagOverLimit)
					over = append(over, map[string]any{"category": s.code, "scope": "month", "month": m, "limit_minor": *lim.PerMonth, "amount_minor": tot})
					msgs = append(msgs, fmt.Sprintf("%s monthly limit is %s; you would reach %s in %s.", s.name, FormatMoney(*lim.PerMonth, currency), FormatMoney(tot, currency), m))
				}
			}
		}
	}
	if len(over) > 0 {
		res.Details[FlagOverLimit] = over
	}

	// missing receipt
	if receipts == 0 {
		need := false
		for _, l := range lines {
			if lim := rules.resolve(l.CategoryID, entityID, grade, currency); lim.ReceiptAbove != nil && l.Amount > *lim.ReceiptAbove {
				need = true
				res.Details[FlagNoReceipt] = map[string]any{"threshold_minor": *lim.ReceiptAbove}
				msgs = append(msgs, fmt.Sprintf("A receipt is required for amounts above %s.", FormatMoney(*lim.ReceiptAbove, currency)))
				break
			}
		}
		if need {
			add(FlagNoReceipt)
		}
	}

	// duplicate amount and date
	dupArgs := []any{tenant, empID, currency, claimID}
	var conds []string
	for _, l := range lines {
		dupArgs = append(dupArgs, l.Amount, l.Date.Format("2006-01-02"))
		n := len(dupArgs)
		conds = append(conds, fmt.Sprintf("(l.amount_minor=$%d AND l.expense_date=$%d)", n-1, n))
	}
	drows, err := db.QueryContext(ctx, `SELECT DISTINCT c.id, c.claim_number FROM expense_claims c
		JOIN expense_claim_lines l ON l.tenant_id=c.tenant_id AND l.claim_id=c.id
		WHERE c.tenant_id=$1 AND c.employee_id=$2 AND c.currency=$3 AND c.id<>$4 AND c.status NOT IN ('draft','withdrawn','rejected')
		  AND (`+strings.Join(conds, " OR ")+`) LIMIT 5`, dupArgs...)
	if err != nil {
		return nil, "", err
	}
	var dupNums []string
	for drows.Next() {
		var id uuid.UUID
		var num string
		if err := drows.Scan(&id, &num); err != nil {
			drows.Close()
			return nil, "", err
		}
		dupNums = append(dupNums, num)
		res.Matches = append(res.Matches, id)
	}
	drows.Close()
	if err := drows.Err(); err != nil {
		return nil, "", err
	}
	if len(dupNums) > 0 {
		add(FlagDuplicate)
		res.Details[FlagDuplicate] = map[string]any{"of": dupNums}
		msgs = append(msgs, "This looks like a duplicate of an earlier claim with the same amount and date.")
	}

	// duplicate receipt content
	hrows, err := db.QueryContext(ctx, `SELECT DISTINCT c.id, c.claim_number FROM expense_receipts r
		JOIN expense_claims c ON c.tenant_id=r.tenant_id AND c.id=r.claim_id
		WHERE r.tenant_id=$1 AND r.claim_id<>$2 AND c.status NOT IN ('draft','withdrawn','rejected')
		  AND r.sha256 IN (SELECT sha256 FROM expense_receipts WHERE tenant_id=$1 AND claim_id=$2) LIMIT 5`, tenant, claimID)
	if err != nil {
		return nil, "", err
	}
	var rcNums []string
	for hrows.Next() {
		var id uuid.UUID
		var num string
		if err := hrows.Scan(&id, &num); err != nil {
			hrows.Close()
			return nil, "", err
		}
		rcNums = append(rcNums, num)
		res.Matches = append(res.Matches, id)
	}
	hrows.Close()
	if err := hrows.Err(); err != nil {
		return nil, "", err
	}
	if len(rcNums) > 0 {
		add(FlagDuplicateReceipt)
		res.Details[FlagDuplicateReceipt] = map[string]any{"of": rcNums}
		msgs = append(msgs, "This receipt was already attached to another claim.")
	}

	// weekend
	for _, l := range lines {
		if wd := l.Date.Weekday(); wd == time.Saturday || wd == time.Sunday {
			add(FlagWeekend)
			res.Details[FlagWeekend] = map[string]any{"date": l.Date.Format("2006-01-02")}
			break
		}
	}
	// late submission
	if st.WindowDays > 0 {
		ref := time.Now().UTC()
		if submitted.Valid {
			ref = submitted.Time
		}
		latest := lines[0].Date
		for _, l := range lines {
			if l.Date.After(latest) {
				latest = l.Date
			}
		}
		if ref.Sub(latest) > time.Duration(st.WindowDays)*24*time.Hour {
			add(FlagLate)
			res.Details[FlagLate] = map[string]any{"window_days": st.WindowDays}
			msgs = append(msgs, fmt.Sprintf("Claims should be submitted within %d days of the expense date.", st.WindowDays))
		}
	}
	// alcohol keywords
	if alcoholRe.MatchString(text.String()) {
		add(FlagAlcohol)
		msgs = append(msgs, "Alcohol is not reimbursable under the policy.")
	}
	sort.Strings(res.Flags)
	res.Message = strings.Join(msgs, " ")
	if len(res.Message) > 1000 {
		res.Message = res.Message[:1000]
	}
	return res, status, nil
}

// refreshFlags recomputes and stores the flags of a claim. When refreshMatches is
// true, claims that now duplicate this one are refreshed too (one level only).
func refreshFlags(ctx context.Context, db core.DBTX, tenant, claimID uuid.UUID, refreshMatches bool) (*flagResult, error) {
	res, status, err := computeFlags(ctx, db, tenant, claimID)
	if err != nil {
		return nil, err
	}
	det, err := jsonString(res.Details)
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `UPDATE expense_claims SET flags=string_to_array($3, ','), flag_details=$4::jsonb, policy_message=$5, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenant, claimID, strings.Join(res.Flags, ","), det, res.Message); err != nil {
		return nil, err
	}
	if refreshMatches && status != StDraft && status != StWithdrawn && status != StRejected {
		seen := map[uuid.UUID]bool{}
		for _, m := range res.Matches {
			if seen[m] {
				continue
			}
			seen[m] = true
			var mst string
			if err := db.QueryRowContext(ctx, `SELECT status FROM expense_claims WHERE tenant_id=$1 AND id=$2`, tenant, m).Scan(&mst); err != nil {
				return nil, err
			}
			if mst == StSubmitted || mst == StManagerApproved || mst == StInfoRequested || mst == StFinanceApproved {
				if _, err := refreshFlags(ctx, db, tenant, m, false); err != nil {
					return nil, err
				}
			}
		}
	}
	return res, nil
}

func jsonString(v any) (string, error) {
	b, err := jsonMarshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
