package benefits

import (
	"context"
	"fmt"
	"hash/fnv"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/timeben"
)

// SeedOrder places the benefits seed after payroll (250) and before content seeds.
func (*Module) SeedOrder() int { return 350 }

type priceSet struct {
	Basic, Gold, Plat       [3]int64 // employee, employer, per dependant (minor units per month)
	Pension, Life, Wellness [2]int64 // employee, employer
}

var prices = map[string]priceSet{
	"NGN": {[3]int64{650000, 4000000, 500000}, [3]int64{1200000, 5800000, 900000}, [3]int64{1850000, 7400000, 1400000}, [2]int64{1000000, 0}, [2]int64{150000, 350000}, [2]int64{200000, 300000}},
	"KES": {[3]int64{60000, 360000, 45000}, [3]int64{110000, 520000, 80000}, [3]int64{170000, 670000, 125000}, [2]int64{90000, 0}, [2]int64{15000, 32000}, [2]int64{18000, 28000}},
	"GHS": {[3]int64{6000, 36000, 4500}, [3]int64{11000, 52000, 8000}, [3]int64{17000, 67000, 12500}, [2]int64{9000, 0}, [2]int64{1400, 3200}, [2]int64{1700, 2700}},
	"CAD": {[3]int64{9000, 28000, 6500}, [3]int64{14000, 42000, 9500}, [3]int64{21000, 60000, 14000}, [2]int64{15000, 0}, [2]int64{1500, 2500}, [2]int64{2000, 3000}},
	"GBP": {[3]int64{8000, 24000, 5500}, [3]int64{13000, 38000, 9000}, [3]int64{19000, 54000, 13000}, [2]int64{12000, 0}, [2]int64{1200, 2200}, [2]int64{1800, 2600}},
}

// providers by currency: HMO A (basic, gold), HMO B (platinum), insurer (life), pension, wellness.
var providerNames = map[string][5]string{
	"NGN": {"Hygeia HMO", "AXA Mansard Health", "Leadway Assurance", "Stanbic IBTC Pension", "Gymfit Wellness"},
	"KES": {"Jubilee Health", "AAR Healthcare", "Britam Life", "Old Mutual Pension", "Zuri Wellness"},
	"GHS": {"Acacia Health Insurance", "Glico Healthcare", "Enterprise Life", "Petra Trust", "Accra Fit Club"},
	"CAD": {"Sun Life Health", "Manulife Health", "Canada Life", "Sun Life Group RRSP", "GoodLife Wellness"},
	"GBP": {"Bupa", "AXA Health UK", "Aviva Life", "Aviva Pension", "Vitality Wellness"},
}

func hv(parts ...string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.Join(parts, "|")))
	return h.Sum32()
}

// pickBy returns a deterministic number in [0,100) for a key.
func pickBy(parts ...string) int { return int(hv(parts...) % 100) }

type seedEmp struct {
	ID       uuid.UUID
	Number   string
	Email    string
	EntityID uuid.UUID
	Currency string
	Grade    int
	Start    time.Time
	Status   string
}

var firstNames = []string{"Ada", "Kofi", "Zainab", "Tolu", "Efua", "Kemi", "Obi", "Ama", "Sade", "Yaw", "Nneka", "Femi", "Abena", "Chinedu", "Wanjiru", "Kamau", "Aisha", "Emeka", "Lola", "Kwesi"}
var lastNames = []string{"Mensah", "Bello", "Okafor", "Adeyemi", "Owusu", "Kamau", "Nwosu", "Boateng", "Ibrahim", "Otieno", "Eze", "Asante"}

// pdfBytes is a minimal valid one page PDF used as demo document content.
func pdfBytes(title string) []byte {
	t := strings.NewReplacer("(", "", ")", "", `\`, "").Replace(title)
	return []byte("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 300 120]/Contents 4 0 R/Resources<</Font<</F1 5 0 R>>>>>>endobj\n" +
		"4 0 obj<</Length 60>>stream\nBT /F1 12 Tf 20 60 Td (" + t + ") Tj ET\nendstream endobj\n5 0 obj<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n")
}

// Seed inserts providers, plans, open-enrolment windows, dependants and enrolments. Idempotent: reference data
// uses unique keys and the enrolment history is written once (source = 'seed').
func (*Module) Seed(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	tenant := sc.TenantID
	now := today()
	// currencies in use by entities of this tenant
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT currency FROM entities WHERE tenant_id=$1 ORDER BY 1`, tenant)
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
		curs = append(curs, strings.TrimSpace(c))
	}
	rows.Close()

	type pl struct {
		Name, Cat, Desc string
		Prov            int
		Emp, Er, Dep    int64
		MaxDep          int
		MinGrade        *int
	}
	five := 5
	planIDs := map[string]uuid.UUID{} // currency|key
	for _, cur := range curs {
		ps, ok := prices[cur]
		pn, ok2 := providerNames[cur]
		if !ok || !ok2 {
			continue
		}
		prov := [5]uuid.UUID{}
		kinds := [5]string{"hmo", "hmo", "insurer", "pension", "wellness"}
		for i, n := range pn {
			if err := db.QueryRowContext(ctx, `INSERT INTO benefit_providers (tenant_id, name, kind, contact_email, phone) VALUES ($1,$2,$3,$4,$5)
				ON CONFLICT (tenant_id, lower(name)) DO UPDATE SET name=benefit_providers.name RETURNING id`,
				tenant, n, kinds[i], "support@"+strings.ToLower(strings.NewReplacer(" ", "", ".", "").Replace(n))+".example", fmt.Sprintf("+1555%07d", hv(n)%10000000)).Scan(&prov[i]); err != nil {
				return err
			}
		}
		defs := []struct {
			Key string
			P   pl
		}{
			{"basic", pl{"Basic HMO", "hmo", "Primary care, outpatient and basic inpatient cover.", 0, ps.Basic[0], ps.Basic[1], ps.Basic[2], 4, nil}},
			{"gold", pl{"Gold HMO", "hmo", "Wider hospital network, dental and optical.", 0, ps.Gold[0], ps.Gold[1], ps.Gold[2], 4, nil}},
			{"plat", pl{"Platinum HMO", "hmo", "Private rooms, overseas emergency cover and specialist care.", 1, ps.Plat[0], ps.Plat[1], ps.Plat[2], 4, &five}},
			{"life", pl{"Group life cover", "life", "Pays four times annual salary to your nominated beneficiary.", 2, ps.Life[0], ps.Life[1], 0, 0, nil}},
			{"pension", pl{"Voluntary pension top-up", "pension_addon", "Extra pre-tax pension contribution on top of the statutory scheme.", 3, ps.Pension[0], ps.Pension[1], 0, 0, nil}},
			{"wellness", pl{"Wellness allowance", "wellness", "Gym membership and mental health support.", 4, ps.Wellness[0], ps.Wellness[1], 0, 0, nil}},
		}
		for _, d := range defs {
			var id uuid.UUID
			if err := db.QueryRowContext(ctx, `INSERT INTO benefit_plans (tenant_id, provider_id, name, category, description, currency, employee_premium_minor, employer_premium_minor, per_dependant_minor, max_dependants, min_grade_level)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT (tenant_id, lower(name), currency) DO UPDATE SET name=benefit_plans.name RETURNING id`,
				tenant, prov[d.P.Prov], d.P.Name, d.P.Cat, d.P.Desc, cur, d.P.Emp, d.P.Er, d.P.Dep, d.P.MaxDep, d.P.MinGrade).Scan(&id); err != nil {
				return err
			}
			planIDs[cur+"|"+d.Key] = id
		}
	}

	// windows: one closed last year, one open now for everyone
	closedOpens, closedCloses := now.AddDate(0, -8, 0), now.AddDate(0, -7, 0)
	winDefs := []struct {
		Name                     string
		Opens, Closes, Effective time.Time
		Status                   string
	}{
		{"Open enrolment " + closedOpens.Format("Jan 2006"), closedOpens, closedCloses, firstOfNextMonth(closedCloses), "closed"},
		{"Open enrolment " + now.AddDate(0, 0, -7).Format("Jan 2006"), now.AddDate(0, 0, -7), now.AddDate(0, 0, 23), firstOfNextMonth(now.AddDate(0, 0, 23)), "active"},
	}
	var activeWin uuid.UUID
	var activeEff time.Time
	for _, w := range winDefs {
		var id uuid.UUID
		err := db.QueryRowContext(ctx, `SELECT id FROM benefit_open_enrolments WHERE tenant_id=$1 AND name=$2`, tenant, w.Name).Scan(&id)
		if err != nil {
			if err := db.QueryRowContext(ctx, `INSERT INTO benefit_open_enrolments (tenant_id, name, opens_on, closes_on, effective_date, status) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
				tenant, w.Name, fmtDate(w.Opens), fmtDate(w.Closes), fmtDate(w.Effective), w.Status).Scan(&id); err != nil {
				return err
			}
		}
		if w.Status == "active" {
			activeWin, activeEff = id, w.Effective
		}
	}

	var has bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM benefit_enrolments WHERE tenant_id=$1 AND source='seed')`, tenant).Scan(&has); err != nil {
		return err
	}
	if has || len(planIDs) == 0 {
		return nil
	}
	return seedEnrolments(ctx, db, tenant, planIDs, activeWin, activeEff, now)
}

func seedEnrolments(ctx context.Context, db core.DBTX, tenant uuid.UUID, planIDs map[string]uuid.UUID, activeWin uuid.UUID, activeEff, now time.Time) error {
	// plan snapshot (premiums) by id
	type pinfo struct {
		Emp, Er, Dep int64
		MaxDep       int
		Cat          string
		MinGrade     int
	}
	info := map[uuid.UUID]pinfo{}
	pr, err := db.QueryContext(ctx, `SELECT id, employee_premium_minor, employer_premium_minor, per_dependant_minor, max_dependants, category, coalesce(min_grade_level,0) FROM benefit_plans WHERE tenant_id=$1`, tenant)
	if err != nil {
		return err
	}
	for pr.Next() {
		var id uuid.UUID
		var p pinfo
		if err := pr.Scan(&id, &p.Emp, &p.Er, &p.Dep, &p.MaxDep, &p.Cat, &p.MinGrade); err != nil {
			pr.Close()
			return err
		}
		info[id] = p
	}
	pr.Close()

	er, err := db.QueryContext(ctx, `SELECT e.id, e.employee_number, lower(e.work_email), e.entity_id, en.currency, coalesce(g.level,0), e.start_date, e.status
		FROM employees e JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id LEFT JOIN grades g ON g.tenant_id=e.tenant_id AND g.id=e.grade_id
		WHERE e.tenant_id=$1 AND e.status IN ('active','on_leave','notice') AND e.start_date <= $2::date ORDER BY e.employee_number`, tenant, fmtDate(now))
	if err != nil {
		return err
	}
	var emps []seedEmp
	for er.Next() {
		var e seedEmp
		if err := er.Scan(&e.ID, &e.Number, &e.Email, &e.EntityID, &e.Currency, &e.Grade, &e.Start, &e.Status); err != nil {
			er.Close()
			return err
		}
		e.Currency = strings.TrimSpace(e.Currency)
		e.Start = day(e.Start)
		emps = append(emps, e)
	}
	er.Close()

	ns := uuid.NewSHA1(uuid.NameSpaceOID, []byte("cray-people-benefits-seed:"+tenant.String()))
	var drows, erows, lrows [][]any
	pdfs := 0
	for _, e := range emps {
		if e.Email == "tunde.bello@cray.test" {
			continue // left unenrolled on purpose: the open window lets the demo enrol him
		}
		// HMO: about 93% of people are enrolled
		persona := e.Email == "kwame.mensah@cray.test"
		if !persona && pickBy(e.Number, "hmo") >= 93 {
			continue
		}
		key := "basic"
		switch r := pickBy(e.Number, "tier"); {
		case persona:
			key = "gold"
		case e.Grade >= 5 && r < 30:
			key = "plat"
		case r < 55:
			key = "basic"
		default:
			key = "gold"
		}
		pid, ok := planIDs[e.Currency+"|"+key]
		if !ok {
			continue
		}
		pi := info[pid]
		if pi.MinGrade > e.Grade {
			pid = planIDs[e.Currency+"|gold"]
			pi = info[pid]
		}
		// dependants
		nDep := 0
		switch {
		case persona:
			nDep = 3
		case pickBy(e.Number, "deps") < 45:
			nDep = 1 + pickBy(e.Number, "ndeps")%3
		}
		if nDep > pi.MaxDep {
			nDep = pi.MaxDep
		}
		eid := uuid.NewSHA1(ns, []byte("hmo:"+e.Number))
		eff := e.Start
		if eff.After(now) {
			eff = now
		}
		var depIDs []uuid.UUID
		for i := 0; i < nDep; i++ {
			did := uuid.NewSHA1(ns, []byte(fmt.Sprintf("dep:%s:%d", e.Number, i)))
			rel := "child"
			dob := now.AddDate(-(1 + pickBy(e.Number, "dob", fmt.Sprint(i))%17), -pickBy(e.Number, "dobm", fmt.Sprint(i))%11, 0)
			if i == 0 && (persona || pickBy(e.Number, "spouse") < 60) {
				rel = "spouse"
				dob = now.AddDate(-(27 + pickBy(e.Number, "sdob")%18), -pickBy(e.Number, "sdobm")%11, 0)
			}
			name := firstNames[(hv(e.Number, "fn")+uint32(i)*3)%uint32(len(firstNames))] + " " + lastNames[hv(e.Number, "ln")%uint32(len(lastNames))] // #nosec G115 -- demo seed data only, never runs outside seeding (bounded index arithmetic)
			status := "verified"
			switch r := pickBy(e.Number, "docs", fmt.Sprint(i)); {
			case persona:
				status = "verified"
			case r < 70:
				status = "verified"
			case r < 82:
				status = "submitted"
			case r < 94:
				status = "missing"
			default:
				status = "rejected"
			}
			var dkey, dname, dtype, note any
			var uploaded any
			if status != "missing" {
				fname := fmt.Sprintf("%s-%d.pdf", strings.ToLower(rel), i+1)
				k, err := timeben.SeedFile(tenant, "dependants", did.String()+".pdf", pdfBytes("Supporting document for "+name))
				if err != nil {
					return err
				}
				dkey, dname, dtype, uploaded = k, fname, "application/pdf", eff.Add(9*time.Hour)
				pdfs++
			}
			if status == "rejected" {
				note = "The scan is unreadable. Please upload a clearer copy."
			} else {
				note = ""
			}
			drows = append(drows, []any{did, tenant, e.ID, name, rel, fmtDate(dob), status, dkey, dname, dtype, uploaded, note, eff.Add(8 * time.Hour)})
			depIDs = append(depIDs, did)
		}
		emp, er := pi.Emp+pi.Dep*int64(len(depIDs)), pi.Er
		var win any
		erows = append(erows, []any{eid, tenant, e.ID, e.EntityID, pid, "hmo", win, "active", fmtDate(eff), nil, emp, er, e.Currency, len(depIDs), "seed", eff.Add(9 * time.Hour)})
		for _, d := range depIDs {
			lrows = append(lrows, []any{tenant, eid, d})
		}
		// the other categories
		extra := []struct {
			Key  string
			Pct  int
			Cat  string
			Gone bool
		}{{"life", 70, "life", false}, {"pension", 30, "pension_addon", false}, {"wellness", 40, "wellness", false}}
		for _, x := range extra {
			if !persona && pickBy(e.Number, x.Key) >= x.Pct {
				continue
			}
			if persona && x.Key != "life" {
				continue
			}
			xp, ok := planIDs[e.Currency+"|"+x.Key]
			if !ok {
				continue
			}
			xi := info[xp]
			xid := uuid.NewSHA1(ns, []byte(x.Key+":"+e.Number))
			var end any
			status := "active"
			if x.Key == "wellness" && pickBy(e.Number, "gone") < 12 {
				status, end = "cancelled", fmtDate(now.AddDate(0, 0, -(20+pickBy(e.Number, "goned")%100)))
			}
			xeff := eff
			var xwin any
			// a few people joined a plan in the current window and it starts next month (pending)
			if x.Key == "wellness" && status == "active" && pickBy(e.Number, "pend") < 9 {
				xeff, xwin = activeEff, activeWin
			}
			if end != nil {
				if xe, _ := parseDate(end.(string)); xe.Before(xeff) {
					end = fmtDate(xeff)
				}
			}
			erows = append(erows, []any{xid, tenant, e.ID, e.EntityID, xp, x.Cat, xwin, status, fmtDate(xeff), end, xi.Emp, xi.Er, e.Currency, 0, "seed", minTime(xeff.Add(9*time.Hour), now)})
		}
	}
	if err := batchInsert(ctx, db, `INSERT INTO benefit_dependants (id, tenant_id, employee_id, name, relationship, dob, document_status, document_key, document_name, document_content_type, document_uploaded_at, review_note, created_at) VALUES `, 13, drows, ` ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	if err := batchInsert(ctx, db, `INSERT INTO benefit_enrolments (id, tenant_id, employee_id, entity_id, plan_id, category, window_id, status, effective_date, end_date, employee_premium_minor, employer_premium_minor, currency, dependants_count, source, created_at) VALUES `, 16, erows, ` ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	return batchInsert(ctx, db, `INSERT INTO benefit_enrolment_dependants (tenant_id, enrolment_id, dependant_id) VALUES `, 3, lrows, ` ON CONFLICT DO NOTHING`)
}

func minTime(a, b time.Time) time.Time {
	if a.After(b) {
		return b
	}
	return a
}

// batchInsert inserts rows in chunks (placeholders are bound, never concatenated).
func batchInsert(ctx context.Context, db core.DBTX, prefix string, cols int, rows [][]any, suffix string) error {
	per := 3000 / cols
	for i := 0; i < len(rows); i += per {
		j := min(i+per, len(rows))
		var sb strings.Builder
		sb.WriteString(prefix)
		args := make([]any, 0, (j-i)*cols)
		n := 0
		for k := i; k < j; k++ {
			if k > i {
				sb.WriteString(",")
			}
			sb.WriteString("(")
			for c := 0; c < cols; c++ {
				if c > 0 {
					sb.WriteString(",")
				}
				n++
				fmt.Fprintf(&sb, "$%d", n)
			}
			sb.WriteString(")")
			args = append(args, rows[k]...)
		}
		sb.WriteString(suffix)
		if _, err := db.ExecContext(ctx, sb.String(), args...); err != nil {
			return err
		}
	}
	return nil
}
