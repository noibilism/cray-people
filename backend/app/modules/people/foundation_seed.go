package people

import (
	"context"
	"fmt"
	"strings"
	"time"

	"crayhr/app/core"
)

// Foundation seed: deterministic employees for every tenant so every other module can seed against them.
// The people module agent may enrich it, but must keep: same employee ids semantics (generated, looked up by
// work_email), the demo users linked to employees, and the headcounts (cray 268, acme 12).

var firstNames = []string{"Adaeze", "Tunde", "Ngozi", "Chidi", "Amina", "Kwame", "Esi", "Wanjiru", "Kofi", "Zainab", "Emeka", "Folake", "Musa", "Njeri", "Yaw", "Ifeoma", "Segun", "Akosua", "Brian", "Halima", "Dami", "Efe", "Ruth", "Peter", "Mercy", "Samuel", "Linda", "Joseph", "Grace", "Daniel", "Aisha", "Kelvin", "Nana", "Bola", "Chiamaka", "Ibrahim", "Wambui", "Kojo", "Sade", "Tobi"}
var lastNames = []string{"Okafor", "Bello", "Amadi", "Eze", "Mensah", "Adjei", "Kamau", "Otieno", "Boateng", "Lawal", "Nwosu", "Adeyemi", "Abdullahi", "Wanjiku", "Owusu", "Okonkwo", "Balogun", "Asante", "Mwangi", "Yusuf", "Ojo", "Ibekwe", "Akinola", "Kariuki", "Appiah", "Chukwu", "Danjuma", "Ochieng", "Quartey", "Fashola"}
var titles = map[string][]string{
	"ENG":  {"Software Engineer", "Senior Software Engineer", "QA Engineer", "DevOps Engineer", "Engineering Manager"},
	"PROD": {"Product Manager", "Product Designer", "Business Analyst"},
	"FIN":  {"Accountant", "Finance Analyst", "Payments Reconciliation Officer", "Finance Manager"},
	"PEO":  {"People Partner", "Recruiter", "HR Officer"},
	"OPS":  {"Operations Officer", "Settlements Analyst", "Operations Manager"},
	"CMP":  {"Compliance Officer", "AML Analyst", "Risk Analyst"},
	"CS":   {"Customer Support Agent", "Customer Success Manager", "Support Lead"},
	"SAL":  {"Sales Executive", "Partnerships Manager", "Account Manager"},
}
var deptOrder = []string{"ENG", "OPS", "CS", "FIN", "CMP", "PROD", "SAL", "PEO"}

var crayHeadcount = []struct {
	Code string
	N    int
}{{"GPAY", 92}, {"BLOC", 61}, {"MAMLAKA", 48}, {"ERL", 34}, {"GACCEL", 22}, {"UVA", 11}}

// demo users pinned to an entity and department so personas have employee records.
var demoDept = map[string]string{
	"owner@cray.test": "PEO", "amina.okafor@cray.test": "PEO", "kwame.mensah@cray.test": "OPS", "tunde.bello@cray.test": "OPS",
	"ngozi.amadi@cray.test": "FIN", "chidi.eze@cray.test": "ENG", "admin@acme.test": "PEO", "jane.doe@acme.test": "FIN",
}
var demoTitle = map[string]string{
	"owner@cray.test": "Chief People Officer", "amina.okafor@cray.test": "HR Administrator", "kwame.mensah@cray.test": "Operations Manager",
	"tunde.bello@cray.test": "Settlements Analyst", "ngozi.amadi@cray.test": "Finance Manager", "chidi.eze@cray.test": "IT Administrator",
	"admin@acme.test": "HR Director", "jane.doe@acme.test": "Finance Analyst",
}

// SeedOrder implements core.Seeder.
func (*Module) SeedOrder() int { return 100 }

// Seed implements core.Seeder.
func (*Module) Seed(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	counts := map[string]int{}
	if sc.TenantSlug == "cray" {
		for _, h := range crayHeadcount {
			counts[h.Code] = h.N
		}
	} else {
		n := 0
		for code := range sc.Entities {
			n++
			counts[code] = 0
		}
		per, extra := 12/n, 12%n
		i := 0
		for code := range sc.Entities {
			counts[code] = per
			if i < extra {
				counts[code]++
			}
			i++
		}
	}
	type ref struct{ id, dept, loc, ccy, country string }
	// lookups
	dept := map[string]string{}
	rows, err := db.QueryContext(ctx, `SELECT code, id::text FROM departments WHERE tenant_id=$1`, sc.TenantID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var c, id string
		if err := rows.Scan(&c, &id); err != nil {
			rows.Close()
			return err
		}
		dept[c] = id
	}
	rows.Close()
	loc := map[string]string{}
	rows, err = db.QueryContext(ctx, `SELECT country, id::text FROM locations WHERE tenant_id=$1 ORDER BY code`, sc.TenantID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var c, id string
		if err := rows.Scan(&c, &id); err != nil {
			rows.Close()
			return err
		}
		if _, ok := loc[c]; !ok {
			loc[c] = id
		}
	}
	rows.Close()
	grade := map[int]string{}
	rows, err = db.QueryContext(ctx, `SELECT level, id::text FROM grades WHERE tenant_id=$1`, sc.TenantID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var l int
		var id string
		if err := rows.Scan(&l, &id); err != nil {
			rows.Close()
			return err
		}
		grade[l] = id
	}
	rows.Close()
	cc := map[string]string{}
	rows, err = db.QueryContext(ctx, `SELECT code, id::text FROM cost_centres WHERE tenant_id=$1`, sc.TenantID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var c, id string
		if err := rows.Scan(&c, &id); err != nil {
			rows.Close()
			return err
		}
		cc[c] = id
	}
	rows.Close()

	// demo users by entity code
	type du struct{ email, name string }
	demoByEntity := map[string][]du{}
	// Only the pinned demo accounts count: logins created later (hire-to-login) also carry an entity and must not shift the seed.
	demoEmails := make([]string, 0, len(demoDept))
	for em := range demoDept {
		demoEmails = append(demoEmails, em)
	}
	urows, err := db.QueryContext(ctx, `SELECT u.email, u.name, e.code FROM users u JOIN entities e ON e.tenant_id=u.tenant_id AND e.id=u.entity_id WHERE u.tenant_id=$1 AND lower(u.email) = ANY($2::text[]) ORDER BY u.email`, sc.TenantID, "{"+strings.Join(demoEmails, ",")+"}")
	if err != nil {
		return err
	}
	for urows.Next() {
		var em, nm, code string
		if err := urows.Scan(&em, &nm, &code); err != nil {
			urows.Close()
			return err
		}
		demoByEntity[code] = append(demoByEntity[code], du{em, nm})
	}
	urows.Close()

	prefix := map[string]string{"cray": "CRY", "acme": "ACM"}[sc.TenantSlug]
	if prefix == "" {
		prefix = "EMP"
	}
	base := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	seq := 0
	// deterministic order of entities
	order := []string{"GPAY", "BLOC", "MAMLAKA", "ERL", "GACCEL", "UVA"}
	if sc.TenantSlug != "cray" {
		order = order[:0]
		for code := range sc.Entities {
			order = append(order, code)
		}
		sortStrings(order)
	}
	leads := map[string]string{} // entity|dept -> employee id
	for _, code := range order {
		entID, ok := sc.Entities[code]
		if !ok {
			continue
		}
		var country, ccy string
		if err := db.QueryRowContext(ctx, `SELECT country, currency FROM entities WHERE tenant_id=$1 AND id=$2`, sc.TenantID, entID).Scan(&country, &ccy); err != nil {
			return err
		}
		n := counts[code]
		demos := demoByEntity[code]
		for i := 0; i < n; i++ {
			seq++
			var fn, ln, email, title, dcode, userEmail string
			if i < len(demos) {
				d := demos[i]
				userEmail = d.email
				email = d.email
				fn, ln = splitName(d.name)
				dcode = demoDept[d.email]
				title = demoTitle[d.email]
			} else {
				fn = firstNames[(seq*7)%len(firstNames)]
				ln = lastNames[(seq*11+seq/len(firstNames))%len(lastNames)]
				email = fmt.Sprintf("%s.%s.%d@%s.test", lower(fn), lower(ln), seq, sc.TenantSlug)
				dcode = deptOrder[(seq*5)%len(deptOrder)]
				if code == "BLOC" && seq%3 == 0 {
					dcode = "CMP"
				}
				ts := titles[dcode]
				title = ts[(seq/3)%len(ts)]
			}
			lvl := 2 + (seq*3)%6
			if i < len(demos) {
				lvl = 6
			}
			start := base.AddDate(0, 0, -(30 + (seq*37)%1500))
			status := "active"
			if seq%47 == 0 {
				start = base.AddDate(0, 0, 4+seq%10)
				status = "onboarding"
			}
			empNo := fmt.Sprintf("%s-%04d", prefix, seq)
			var empID string
			err := db.QueryRowContext(ctx, `INSERT INTO employees (tenant_id, entity_id, employee_number, first_name, last_name, work_email, phone, department_id, grade_id, location_id, cost_centre_id, job_title, employment_type, status, start_date, probation_end, country, pay_currency)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'full_time',$13,$14,$15,$16,$17)
				ON CONFLICT (tenant_id, employee_number) DO UPDATE SET updated_at=employees.updated_at RETURNING id::text`,
				sc.TenantID, entID, empNo, fn, ln, email, fmt.Sprintf("+234800%07d", seq), nullable(dept[dcode]), nullable(grade[lvl]), nullable(loc[country]), nullable(cc["CC-"+dcode]), title, status, start, start.AddDate(0, 6, 0), country, ccy).Scan(&empID)
			if err != nil {
				return fmt.Errorf("employee %s: %w", empNo, err)
			}
			key := code + "|" + dcode
			if _, ok := leads[key]; !ok {
				leads[key] = empID
			} else if i >= len(demos) {
				if _, err := db.ExecContext(ctx, `UPDATE employees SET manager_id=$3 WHERE tenant_id=$1 AND id=$2 AND manager_id IS NULL`, sc.TenantID, empID, leads[key]); err != nil {
					return err
				}
			}
			if userEmail != "" {
				if _, err := db.ExecContext(ctx, `UPDATE users SET employee_id=$3 WHERE tenant_id=$1 AND lower(email)=lower($2)`, sc.TenantID, userEmail, empID); err != nil {
					return err
				}
				if _, err := db.ExecContext(ctx, `UPDATE employees SET user_id=u.id FROM users u WHERE employees.tenant_id=$1 AND employees.id=$2 AND u.tenant_id=$1 AND lower(u.email)=lower($3)`, sc.TenantID, empID, userEmail); err != nil {
					return err
				}
			}
		}
	}
	if err := spreadAcrossSubDepartments(ctx, db, sc); err != nil {
		return err
	}
	// demo reporting line: Tunde reports to Kwame
	if _, err := db.ExecContext(ctx, `UPDATE employees e SET manager_id=m.id FROM employees m WHERE e.tenant_id=$1 AND m.tenant_id=$1 AND lower(e.work_email)='tunde.bello@cray.test' AND lower(m.work_email)='kwame.mensah@cray.test'`, sc.TenantID); err != nil {
		return err
	}
	// people module extras: profiles, encrypted bank details, documents, employment history, change requests
	return seedPeopleExtras(ctx, db, sc)
}

// spreadAcrossSubDepartments moves most of the generated (non-login) staff of each root department into its sub
// departments, deterministically, so the demo tenant has real hierarchy: Finance people sit in Accounts, Settlements
// and Recon (and Accounts has its own sub teams) while about one in five stays on the parent. Demo personas with a
// login never move, and headcounts are unchanged.
func spreadAcrossSubDepartments(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	for _, root := range deptOrder {
		kids := core.SeedSubDepartmentCodes(root)
		if len(kids) == 0 {
			continue
		}
		// a third level exists under some children (Accounts, Platform Engineering)
		var all []string
		for _, k := range kids {
			all = append(all, k)
			all = append(all, core.SeedSubDepartmentCodes(k)...)
		}
		var already int
		if err := db.QueryRowContext(ctx, `SELECT count(*)::int FROM employees e JOIN departments d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
			WHERE e.tenant_id=$1 AND d.code = ANY($2::text[])`, sc.TenantID, "{"+strings.Join(all, ",")+"}").Scan(&already); err != nil {
			return err
		}
		if already > 0 {
			continue // seeded before: keep the demo data stable across re-runs
		}
		rows, err := db.QueryContext(ctx, `SELECT e.id::text FROM employees e JOIN departments d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
			WHERE e.tenant_id=$1 AND d.code=$2 AND e.user_id IS NULL ORDER BY e.employee_number`, sc.TenantID, root)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		for k, id := range ids {
			if k%5 == 4 {
				continue
			}
			if _, err := db.ExecContext(ctx, `UPDATE employees SET department_id=(SELECT id FROM departments WHERE tenant_id=$1 AND code=$3) WHERE tenant_id=$1 AND id=$2`,
				sc.TenantID, id, all[k%len(all)]); err != nil {
				return err
			}
		}
	}
	return nil
}
