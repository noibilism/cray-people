package payroll

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/payengine"
)

// Seed data: pay groups, structures and profiles for every employee, 36 months of history per entity
// (calculated by the real engine, scaled back in time), a reversal example and the in-flight current month.
// It is idempotent (skipped once the tenant has pay groups) and writes in bulk to stay fast.

type seedEntity struct {
	id                            uuid.UUID
	code, name, country, currency string
	groupID                       uuid.UUID
}

type seedEmp struct {
	id         uuid.UUID
	entityCode string
	number     string
	grade      string
	start      time.Time
	status     string
}

var seedNow = func() time.Time { return time.Now().UTC() }

func h32(s string) uint32 {
	f := fnv.New32a()
	_, _ = f.Write([]byte(s))
	return f.Sum32()
}

// grossRange returns the monthly gross range in major units and the rounding step for a currency and grade.
func grossRange(cur, grade string) (lo, hi, step int64) {
	g := map[string]int{"G6": 3, "G7": 3, "G8": 3, "G5": 2, "G4": 2, "G3": 1}[grade]
	if g == 0 {
		g = 1
	}
	type r struct{ lo, hi, step int64 }
	tab := map[string][4]r{
		"NGN": {{}, {380000, 650000, 5000}, {900000, 1800000, 5000}, {2600000, 3400000, 10000}},
		"KES": {{}, {95000, 160000, 1000}, {260000, 480000, 1000}, {850000, 1100000, 5000}},
		"GHS": {{}, {4500, 7500, 50}, {12000, 22000, 100}, {38000, 48000, 500}},
		"CAD": {{}, {4800, 6200, 50}, {7500, 10500, 50}, {14000, 17000, 100}},
		"GBP": {{}, {2600, 4200, 50}, {4500, 8000, 50}, {9000, 12000, 100}},
	}
	t, ok := tab[cur]
	if !ok {
		t = tab["NGN"]
	}
	return t[g].lo, t[g].hi, t[g].step
}

func seedGross(cur, grade, number string) int64 {
	lo, hi, step := grossRange(cur, grade)
	v := lo + int64(h32("sal|"+number))%(hi-lo+1)
	v = v / step * step
	return v * 100
}

func numDigits(seed string, n int) string {
	var b strings.Builder
	x := h32(seed)
	for b.Len() < n {
		x = x*1664525 + 1013904223
		fmt.Fprintf(&b, "%09d", x%1000000000)
	}
	return b.String()[:n]
}

func bankFor(country, number string) (code, name, acct string) {
	switch country {
	case "NG":
		bs := [][2]string{{"044", "Access Bank"}, {"058", "Guaranty Trust Bank"}, {"057", "Zenith Bank"}, {"033", "United Bank for Africa"}, {"011", "First Bank of Nigeria"}}
		b := bs[h32("bank|"+number)%uint32(len(bs))] // #nosec G115 -- demo seed data only, never runs outside seeding (bounded index arithmetic)
		return b[0], b[1], numDigits("acct|"+number, 10)
	case "KE":
		return "68", "Equity Bank", numDigits("acct|"+number, 10)
	case "GH":
		return "GCB", "GCB Bank", numDigits("acct|"+number, 13)
	default:
		return "004", "Royal Trust Bank", numDigits("acct|"+number, 9)
	}
}

func idsFor(country, number string) (tax, pension, pfa, nhf string) {
	switch country {
	case "NG":
		pfas := []string{"ARM Pensions", "Stanbic IBTC Pension", "Premium Pension", "Leadway Pensure"}
		return numDigits("tin|"+number, 10), "PEN" + numDigits("pin|"+number, 12), pfas[h32("pfa|"+number)%4], "NHF" + numDigits("nhf|"+number, 9)
	case "KE":
		return "A" + numDigits("kra|"+number, 9) + "Z", "NSSF" + numDigits("nssf|"+number, 8), "", ""
	case "GH":
		return "C" + numDigits("gra|"+number, 10), "SSNIT" + numDigits("ssnit|"+number, 9), "", ""
	}
	return "", "", "", ""
}

func seedScale(monthsBack int) int64 {
	return 10000 - int64(monthsBack)*40
}

func periodAdd(period string, delta int) string {
	var y, m int
	fmt.Sscanf(period, "%d-%d", &y, &m)
	t := time.Date(y, time.Month(m)+time.Month(delta), 1, 0, 0, 0, 0, time.UTC)
	return t.Format("2006-01")
}

func seedPayroll(ctx context.Context, tx core.DBTX, sc core.SeedCtx) error {
	tenant := sc.TenantID
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM payroll_pay_groups WHERE tenant_id=$1`, tenant).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	maker, checker := sc.Users["owner@cray.test"], sc.Users["ngozi.amadi@cray.test"]
	if sc.TenantSlug != "cray" {
		maker = sc.Users["admin@acme.test"]
		checker = maker
	}
	if maker == uuid.Nil {
		return nil // no users to attribute the data to (custom tenant)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO payroll_settings (tenant_id) VALUES ($1) ON CONFLICT DO NOTHING`, tenant); err != nil {
		return err
	}
	comps, _ := json.Marshal(defaultComponents)
	structs := map[string]uuid.UUID{}
	for _, s := range []struct {
		name, desc string
		basic, alw int
	}{{"Standard", "Basic 60%, allowances 40%", 60, 40}, {"Executive", "Basic 50%, allowances 50%", 50, 50}} {
		var id uuid.UUID
		if err := tx.QueryRowContext(ctx, `INSERT INTO payroll_structures (tenant_id, name, description, basic_percent, allowances_percent, components) VALUES ($1,$2,$3,$4,$5,$6::jsonb) RETURNING id`,
			tenant, s.name, s.desc, s.basic, s.alw, string(comps)).Scan(&id); err != nil {
			return err
		}
		structs[s.name] = id
	}
	// entities and employees
	rows, err := tx.QueryContext(ctx, `SELECT id, code, name, country, (SELECT coalesce(max(pay_currency),'') FROM employees x WHERE x.tenant_id=e.tenant_id AND x.entity_id=e.id) FROM entities e WHERE tenant_id=$1 ORDER BY code`, tenant)
	if err != nil {
		return err
	}
	var ents []*seedEntity
	for rows.Next() {
		e := &seedEntity{}
		if err := rows.Scan(&e.id, &e.code, &e.name, &e.country, &e.currency); err != nil {
			rows.Close()
			return err
		}
		if e.currency != "" {
			ents = append(ents, e)
		}
	}
	rows.Close()
	byCode := map[string]*seedEntity{}
	for _, e := range ents {
		byCode[e.code] = e
		if err := tx.QueryRowContext(ctx, `INSERT INTO payroll_pay_groups (tenant_id, entity_id, code, name, currency, pay_day) VALUES ($1,$2,'MONTHLY',$3,$4,25) RETURNING id`,
			tenant, e.id, e.name+" monthly payroll", e.currency).Scan(&e.groupID); err != nil {
			return err
		}
	}
	erows, err := tx.QueryContext(ctx, `SELECT e.id, en.code, e.employee_number, coalesce(g.code,''), e.start_date, e.status
		FROM employees e JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id LEFT JOIN grades g ON g.tenant_id=e.tenant_id AND g.id=e.grade_id
		WHERE e.tenant_id=$1 ORDER BY e.employee_number`, tenant)
	if err != nil {
		return err
	}
	var emps []seedEmp
	for erows.Next() {
		var e seedEmp
		if err := erows.Scan(&e.id, &e.entityCode, &e.number, &e.grade, &e.start, &e.status); err != nil {
			erows.Close()
			return err
		}
		emps = append(emps, e)
	}
	erows.Close()
	if err := seedProfiles(ctx, tx, tenant, byCode, structs, emps); err != nil {
		return err
	}
	if err := seedPayScales(ctx, tx, tenant, ents, structs); err != nil {
		return err
	}
	if err := seedCatalogue(ctx, tx, tenant, byCode, emps, maker); err != nil {
		return err
	}
	return seedRuns(ctx, tx, sc, ents, maker, checker)
}

func seedProfiles(ctx context.Context, tx core.DBTX, tenant uuid.UUID, ents map[string]*seedEntity, structs map[string]uuid.UUID, emps []seedEmp) error {
	n := len(emps)
	id, grp, st, cur := make([]string, 0, n), make([]string, 0, n), make([]string, 0, n), make([]string, 0, n)
	pay := make([]string, 0, n)
	for _, e := range emps {
		en := ents[e.entityCode]
		if en == nil {
			continue
		}
		sec := paySecrets{GrossMinor: seedGross(en.currency, e.grade, e.number)}
		sec.TaxID, sec.PensionID, sec.PFA, sec.NHFNumber = idsFor(en.country, e.number)
		if en.country == "NG" {
			sec.RentAnnualMinor = (sec.GrossMinor * 12 / 10) / 100 * 100
		}
		enc, err := encryptSecrets(tenant, sec)
		if err != nil {
			return err
		}
		sname := "Standard"
		if e.grade == "G6" || e.grade == "G7" || e.grade == "G8" {
			sname = "Executive"
		}
		id, grp, st, cur = append(id, e.id.String()), append(grp, en.groupID.String()), append(st, structs[sname].String()), append(cur, en.currency)
		pay = append(pay, enc)
	}
	// bank accounts are not seeded here: people owns them (employee_bank_accounts) and payroll reads them through bankacct
	_, err := tx.ExecContext(ctx, `INSERT INTO payroll_pay_profiles (tenant_id, employee_id, pay_group_id, structure_id, currency, pay_enc, effective_from)
		SELECT $1, t.e::uuid, t.g::uuid, t.s::uuid, t.c, t.p, date '2022-01-01'
		FROM unnest($2::text[], $3::text[], $4::text[], $5::text[], $6::text[]) AS t(e,g,s,c,p)
		ON CONFLICT (tenant_id, employee_id) DO NOTHING`, tenant, id, grp, st, cur, pay)
	return err
}

func seedCatalogue(ctx context.Context, tx core.DBTX, tenant uuid.UUID, ents map[string]*seedEntity, emps []seedEmp, maker uuid.UUID) error {
	tc := "NGN"
	if ents["GPAY"] == nil {
		for _, e := range ents {
			if e.country == "NG" {
				tc = e.currency
				break
			}
		}
	}
	var bonusID, coopID uuid.UUID
	if err := tx.QueryRowContext(ctx, `INSERT INTO payroll_bonuses (tenant_id, name, code, type, amount_minor, currency, taxable, pensionable) VALUES ($1,'Remote work allowance','REMOTE','recurring',2000000,$2,true,false) RETURNING id`, tenant, tc).Scan(&bonusID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO payroll_bonuses (tenant_id, name, code, type, amount_minor, currency, taxable, pensionable) VALUES ($1,'Performance bonus','PERF','one_off',0,$2,true,false)`, tenant, tc); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `INSERT INTO payroll_deductions (tenant_id, name, code, method, amount_minor, currency) VALUES ($1,'Cooperative contribution','COOP','fixed',1000000,$2) RETURNING id`, tenant, tc).Scan(&coopID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO payroll_deductions (tenant_id, name, code, method, percent, currency) VALUES ($1,'Staff welfare fund','WELFARE','percent',0.5,$2)`, tenant, tc); err != nil {
		return err
	}
	// loans and recurring items for long-serving staff in Nigerian entities
	var ng []seedEmp
	for _, e := range emps {
		if en := ents[e.entityCode]; en != nil && en.country == "NG" && e.status == "active" && e.start.Before(time.Date(2024, 12, 1, 0, 0, 0, 0, time.UTC)) && e.grade != "G6" {
			ng = append(ng, e)
		}
	}
	for i, e := range ng {
		if i >= 16 {
			break
		}
		switch {
		case i < 6:
			if err := seedLoan(ctx, tx, tenant, e.id, tc, "Staff loan", 60000000, 5000000, "2026-01", maker); err != nil {
				return err
			}
		case i == 6:
			if err := seedLoan(ctx, tx, tenant, e.id, tc, "Rent advance", 18000000, 3000000, "2025-02", maker); err != nil {
				return err
			}
		case i < 12:
			if _, err := tx.ExecContext(ctx, `INSERT INTO payroll_recurring_items (tenant_id, employee_id, kind, deduction_id, start_period, created_by) VALUES ($1,$2,'deduction',$3,'2025-01',$4)`, tenant, e.id, coopID, maker); err != nil {
				return err
			}
		default:
			if _, err := tx.ExecContext(ctx, `INSERT INTO payroll_recurring_items (tenant_id, employee_id, kind, bonus_id, start_period, created_by) VALUES ($1,$2,'bonus',$3,'2025-06',$4)`, tenant, e.id, bonusID, maker); err != nil {
				return err
			}
		}
	}
	return nil
}

func seedLoan(ctx context.Context, tx core.DBTX, tenant, emp uuid.UUID, cur, label string, principal, inst int64, start string, by uuid.UUID) error {
	sched, err := BuildInstalments(principal, inst, 0, cur, start)
	if err != nil {
		return err
	}
	var id uuid.UUID
	if err := tx.QueryRowContext(ctx, `INSERT INTO payroll_loans (tenant_id, employee_id, label, principal_minor, instalment_minor, currency, start_period, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`,
		tenant, emp, label, principal, inst, cur, start, by).Scan(&id); err != nil {
		return err
	}
	periods, amounts := make([]string, len(sched)), make([]int64, len(sched))
	for i, s := range sched {
		periods[i], amounts[i] = s.Period, s.Amount.Minor
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO payroll_loan_installments (tenant_id, loan_id, period, amount_minor) SELECT $1, $2, p, a FROM unnest($3::text[], $4::bigint[]) AS t(p, a)`, tenant, id, periods, amounts)
	return err
}

const historyMonths = 36

func seedRuns(ctx context.Context, tx core.DBTX, sc core.SeedCtx, ents []*seedEntity, maker, checker uuid.UUID) error {
	now := seedNow()
	cur := now.Format("2006-01")
	for _, e := range ents {
		months := historyMonths
		if sc.TenantSlug != "cray" {
			months = 3
		}
		for back := months; back >= 1; back-- {
			p := periodAdd(cur, -back)
			if sc.TenantSlug == "cray" && e.code == "ERL" && p == "2026-03" {
				// the first attempt was reversed and redone
				if _, err := seedOneRun(ctx, tx, sc.TenantID, e, p, maker, checker, "reversed", seedScale(back)+300); err != nil {
					return err
				}
			}
			if _, err := seedOneRun(ctx, tx, sc.TenantID, e, p, maker, checker, "paid", seedScale(back)); err != nil {
				return err
			}
		}
		target := map[string]string{"GPAY": "submitted", "BLOC": "calculated", "ERL": "draft", "MAMLAKA": "approved", "GACCEL": "rejected", "UVA": ""}[e.code]
		if sc.TenantSlug != "cray" {
			target = "calculated"
		}
		if target == "" {
			continue
		}
		if _, err := seedOneRun(ctx, tx, sc.TenantID, e, cur, maker, checker, target, 10000); err != nil {
			return err
		}
	}
	return nil
}

// seedOneRun creates a run for (entity, period), calculates it with the real engine and moves it to the target state.
func seedOneRun(ctx context.Context, tx core.DBTX, tenant uuid.UUID, e *seedEntity, period string, maker, checker uuid.UUID, target string, scale int64) (uuid.UUID, error) {
	pd, err := payDateFor(period, 25)
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	if err := tx.QueryRowContext(ctx, `INSERT INTO payroll_runs (tenant_id, entity_id, pay_group_id, period, currency, pay_date, created_by, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8::timestamptz - interval '9 days') RETURNING id`, tenant, e.id, e.groupID, period, e.currency, pd, maker, pd).Scan(&id); err != nil {
		return uuid.Nil, err
	}
	ri := &runInfo{ID: id, EntityID: e.id, PayGroupID: e.groupID, Period: period, Currency: e.currency, Status: StatusDraft, PayDate: pd, CreatedBy: maker,
		Country: e.country, EntityCode: e.code, EntityName: e.name, GroupCode: "MONTHLY", GroupName: e.name + " monthly payroll"}
	ev := []evRow{{"created", maker, "", -9}}
	if target == "draft" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO payroll_run_inputs (tenant_id, run_id, employee_id, kind, code, label, amount_minor, currency, created_by)
			SELECT $1,$2,e.id,'addition','SPOT','Spot award',5000000,$3,$4 FROM employees e WHERE e.tenant_id=$1 AND e.entity_id=$5 AND e.status='active' ORDER BY e.employee_number LIMIT 1`, tenant, id, e.currency, maker, e.id); err != nil {
			return uuid.Nil, err
		}
		ev = append(ev, evRow{"input_added", maker, "addition: Spot award", -8})
		return id, seedEvents(ctx, tx, tenant, id, pd, ev)
	}
	sum, err := calculateRun(ctx, tx, tenant, ri, calcOpts{Actor: maker, GrossScaleBp: scale, Now: pd})
	if err != nil {
		return uuid.Nil, fmt.Errorf("seed %s %s: %w", e.code, period, err)
	}
	if sum.Employees == 0 { // nobody was employed yet in this entity
		_, err := tx.ExecContext(ctx, `DELETE FROM payroll_runs WHERE tenant_id=$1 AND id=$2`, tenant, id)
		return uuid.Nil, err
	}
	ev = append(ev, evRow{"calculated", maker, "", -7})
	status := map[string]string{"calculated": StatusCalculated, "submitted": StatusSubmitted, "approved": StatusApproved, "paid": StatusPaid, "reversed": StatusReversed, "rejected": StatusDraft}[target]
	sets := `status=$3, calculated_by=$4, calculated_at=$5::timestamptz - interval '7 days', updated_at=$5::timestamptz`
	args := []any{tenant, id, status, maker, pd}
	add := func(frag string, v ...any) {
		for _, x := range v {
			args = append(args, x)
			frag = strings.Replace(frag, "?", fmt.Sprintf("$%d", len(args)), 1)
		}
		sets += ", " + frag
	}
	if target != "calculated" {
		add("submitted_by=?, submitted_at=$5::timestamptz - interval '6 days'", maker)
		ev = append(ev, evRow{"submitted", maker, "", -6})
	}
	switch target {
	case "rejected":
		add("rejected_by=?, rejected_at=$5::timestamptz - interval '5 days', reject_reason=?", checker, "Two new joiners are missing from the run. Please add them and resubmit.")
		ev = append(ev, evRow{"rejected", checker, "Two new joiners are missing from the run. Please add them and resubmit.", -5})
	case "approved", "paid", "reversed":
		add("approved_by=?, approved_at=$5::timestamptz - interval '5 days'", checker)
		ev = append(ev, evRow{"approved", checker, "", -5})
	}
	if target == "paid" {
		add("paid_by=?, paid_at=$5::timestamptz + interval '9 hours', provider='mock', payout_status='completed'", checker)
		ev = append(ev, evRow{"paid", checker, "MOCK-" + strings.ToUpper(shortID(id)), 0})
	}
	if target == "reversed" {
		add("reversed_by=?, reversed_at=$5::timestamptz - interval '3 days', reverse_reason=?", checker, "Bonus file was uploaded with the wrong amounts. Run redone.")
		ev = append(ev, evRow{"reversed", checker, "Bonus file was uploaded with the wrong amounts. Run redone.", -3})
	}
	if _, err := tx.ExecContext(ctx, `UPDATE payroll_runs SET `+sets+` WHERE tenant_id=$1 AND id=$2`, args...); err != nil {
		return uuid.Nil, err
	}
	ri.Status = status
	if target == "approved" || target == "paid" || target == "reversed" {
		slips, err := loadSlipsForRun(ctx, tx, tenant, id)
		if err != nil {
			return uuid.Nil, err
		}
		j, err := accrualJournal(ri, slips)
		if err != nil {
			return uuid.Nil, err
		}
		if err := seedJournal(ctx, tx, tenant, ri, "accrual", j); err != nil {
			return uuid.Nil, err
		}
		if target == "reversed" {
			if err := seedJournal(ctx, tx, tenant, ri, "accrual_reversal", mirrorSeed(j)); err != nil {
				return uuid.Nil, err
			}
		} else if err := applyLoanDeductions(ctx, tx, tenant, id, deductedByLoan(slips)); err != nil {
			return uuid.Nil, err
		}
		if target == "paid" {
			var net int64
			if err := tx.QueryRowContext(ctx, `SELECT total_net_minor FROM payroll_runs WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&net); err != nil {
				return uuid.Nil, err
			}
			batch := "MOCK-" + strings.ToUpper(shortID(id))
			key := fmt.Sprintf("payroll-run-%s-a1", id)
			if _, err := tx.ExecContext(ctx, `UPDATE payroll_lines SET pay_status='success', paid_at=$3::timestamptz + interval '9 hours', provider_ref=$4 || '-' || substr(employee_number,1,8) WHERE tenant_id=$1 AND run_id=$2 AND net_minor > 0`, tenant, id, pd, batch); err != nil {
				return uuid.Nil, err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO payroll_payouts (tenant_id, run_id, attempt, provider, idempotency_key, batch_ref, status, currency, total_minor, succeeded_minor, failed_minor, created_by, created_at)
				VALUES ($1,$2,1,'mock',$3,$4,'completed',$5,$6,$6,0,$7,$8::timestamptz + interval '9 hours')`, tenant, id, key, batch, e.currency, net, checker, pd); err != nil {
				return uuid.Nil, err
			}
			if net > 0 {
				pj, err := payengine.BuildPayoutJournal(&payengine.PayoutResult{BatchRef: batch, RunID: id.String(), Provider: "mock", Status: payengine.BatchCompleted,
					Total: payengine.M(net, e.currency), Succeeded: payengine.M(net, e.currency)}, "main", payengine.JournalOptions{EntityID: e.id.String(), IdempotencyKey: key + "-payout",
					Description: fmt.Sprintf("Payroll payout %s %s", e.code, period), Date: pd})
				if err != nil {
					return uuid.Nil, err
				}
				if err := seedJournal(ctx, tx, tenant, ri, "payout", pj); err != nil {
					return uuid.Nil, err
				}
			}
		}
	}
	return id, seedEvents(ctx, tx, tenant, id, pd, ev)
}

func mirrorSeed(j *payengine.Journal) *payengine.Journal {
	m, err := payengine.ReverseJournal(j, j.IdempotencyKey+"-reversal")
	if err != nil {
		return j
	}
	return m
}

func seedJournal(ctx context.Context, tx core.DBTX, tenant uuid.UUID, r *runInfo, kind string, j *payengine.Journal) error {
	oid, err := postJournalFor(ctx, tx, tenant, r.EntityID, j, JournalSource{Type: "payroll_run", ID: r.ID})
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ledger_outbox SET status='posted', attempts=1, posted_at=now(), external_id=$3 WHERE tenant_id=$1 AND id=$2`, tenant, oid, "seed-"+shortID(oid)); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO payroll_run_journals (tenant_id, run_id, kind, outbox_id, idempotency_key) VALUES ($1,$2,$3,$4,$5)`, tenant, r.ID, kind, oid, j.IdempotencyKey)
	return err
}

type evRow struct {
	action string
	actor  uuid.UUID
	note   string
	days   int
}

func seedEvents(ctx context.Context, tx core.DBTX, tenant, run uuid.UUID, pd time.Time, ev []evRow) error {
	a, u, n, d := make([]string, len(ev)), make([]string, len(ev)), make([]string, len(ev)), make([]int64, len(ev))
	for i, e := range ev {
		a[i], u[i], n[i], d[i] = e.action, e.actor.String(), e.note, int64(e.days)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO payroll_run_events (tenant_id, run_id, action, actor_id, note, created_at)
		SELECT $1, $2, t.a, t.u::uuid, t.n, $3::timestamptz + make_interval(days => t.d::int) + make_interval(mins => t.o::int)
		FROM unnest($4::text[], $5::text[], $6::text[], $7::bigint[], $8::bigint[]) AS t(a,u,n,d,o)`, tenant, run, pd, a, u, n, d, orderOffsets(len(ev)))
	return err
}

func orderOffsets(n int) []int64 {
	o := make([]int64, n)
	for i := range o {
		o[i] = int64(i)
	}
	return o
}

// seedPayScales adds a global pay structure for every level and entity currency (the middle of the demo range), and a
// department specific one for the Finance department so the department override can be seen.
func seedPayScales(ctx context.Context, tx core.DBTX, tenant uuid.UUID, ents []*seedEntity, structs map[string]uuid.UUID) error {
	var finance *uuid.UUID
	{
		var id uuid.UUID
		if err := tx.QueryRowContext(ctx, `SELECT id FROM departments WHERE tenant_id=$1 AND active AND (code ILIKE 'FIN%' OR name ILIKE 'Finance%') ORDER BY parent_id NULLS FIRST, code LIMIT 1`, tenant).Scan(&id); err == nil {
			finance = &id
		}
	}
	if _, err := addStandardComponents(ctx, tx, tenant); err != nil {
		return err
	}
	cid := map[string]uuid.UUID{}
	{
		rs, err := tx.QueryContext(ctx, `SELECT code, id FROM payroll_components WHERE tenant_id=$1 AND entity_id IS NULL`, tenant)
		if err != nil {
			return err
		}
		for rs.Next() {
			var c string
			var id uuid.UUID
			if err := rs.Scan(&c, &id); err != nil {
				rs.Close()
				return err
			}
			cid[c] = id
		}
		rs.Close()
	}
	// a structure splits into components like the salary structure it names: basic by its percentage, the rest 50/30/20
	addLines := func(scale uuid.UUID, gross int64, basicPct int64) error {
		basic := gross * basicPct / 100
		rest := gross - basic
		housing, transport := rest*50/100, rest*30/100
		for _, l := range []struct {
			code string
			amt  int64
		}{{"BASIC", basic}, {"HOUSING", housing}, {"TRANSPORT", transport}, {"MEAL", rest - housing - transport}} {
			if _, err := tx.ExecContext(ctx, `INSERT INTO payroll_pay_scale_lines (tenant_id, scale_id, component_id, amount_minor) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`,
				tenant, scale, cid[l.code], l.amt); err != nil {
				return err
			}
		}
		return nil
	}
	grows, err := tx.QueryContext(ctx, `SELECT id, code FROM grades WHERE tenant_id=$1 AND active ORDER BY level, code`, tenant)
	if err != nil {
		return err
	}
	type g struct {
		id   uuid.UUID
		code string
	}
	var grades []g
	for grows.Next() {
		var x g
		if err := grows.Scan(&x.id, &x.code); err != nil {
			grows.Close()
			return err
		}
		grades = append(grades, x)
	}
	grows.Close()
	seen := map[string]bool{}
	for _, en := range ents {
		if seen[en.currency] {
			continue
		}
		seen[en.currency] = true
		for _, gr := range grades {
			lo, hi, step := grossRange(en.currency, gr.code)
			mid := (lo + hi) / 2 / step * step
			sname := "Standard"
			if gr.code == "G6" || gr.code == "G7" || gr.code == "G8" {
				sname = "Executive"
			}
			basicPct := int64(60)
			if sname == "Executive" {
				basicPct = 50
			}
			var sid uuid.UUID
			if err := tx.QueryRowContext(ctx, `INSERT INTO payroll_pay_scales (tenant_id, grade_id, department_id, currency, gross_minor, structure_id) VALUES ($1,$2,NULL,$3,$4,$5)
				ON CONFLICT DO NOTHING RETURNING id`, tenant, gr.id, en.currency, mid*100, structs[sname]).Scan(&sid); err != nil {
				if isNoRows(err) {
					continue
				}
				return err
			}
			if err := addLines(sid, mid*100, basicPct); err != nil {
				return err
			}
			if finance != nil && (gr.code == "G3" || gr.code == "G4" || gr.code == "G5") {
				var fid uuid.UUID
				fg := (mid + mid/10) / step * step * 100
				if err := tx.QueryRowContext(ctx, `INSERT INTO payroll_pay_scales (tenant_id, grade_id, department_id, currency, gross_minor, structure_id) VALUES ($1,$2,$3,$4,$5,$6)
					ON CONFLICT DO NOTHING RETURNING id`, tenant, gr.id, finance, en.currency, fg, structs[sname]).Scan(&fid); err != nil {
					if isNoRows(err) {
						continue
					}
					return err
				}
				if err := addLines(fid, fg, basicPct); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
