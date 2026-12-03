package recruitment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/exprec/bulk"
	"crayhr/app/lib/exprec/files"
)

// funnelPlan is how many seeded applications end where. Reached counts follow from it:
// offer = hired+offerOpen+offerDeclined, interview adds interviewOpen+rejInterview,
// screening adds screenOpen+rejScreen, applied adds appliedOpen+rejApplied.
type funnelPlan struct {
	Hired, OfferOpen, OfferDeclined, InterviewOpen, RejInterview, ScreenOpen, RejScreen, AppliedOpen, RejApplied int
}

func (f funnelPlan) total() int {
	return f.Hired + f.OfferOpen + f.OfferDeclined + f.InterviewOpen + f.RejInterview + f.ScreenOpen + f.RejScreen + f.AppliedOpen + f.RejApplied
}

// crayPlan gives the 214 / 96 / 41 / 12 / 9 funnel over 90 days.
var crayPlan = funnelPlan{Hired: 9, OfferOpen: 2, OfferDeclined: 1, InterviewOpen: 9, RejInterview: 20, ScreenOpen: 14, RejScreen: 41, AppliedOpen: 41, RejApplied: 77}

var smallPlan = funnelPlan{Hired: 1, OfferOpen: 1, OfferDeclined: 0, InterviewOpen: 1, RejInterview: 1, ScreenOpen: 1, RejScreen: 2, AppliedOpen: 2, RejApplied: 3}

type seedVacancy struct {
	Title, Dept, Location, Entity, Type, Mode, Cur string
	Min, Max                                       int64 // whole currency units per year
	Visible                                        bool
	Weight                                         int
	id                                             uuid.UUID
	status                                         string
	posted                                         time.Time
	entityID                                       *uuid.UUID
}

var crayVacancies = []seedVacancy{
	{Title: "Senior Backend Engineer", Dept: "Engineering", Location: "Lagos", Entity: "GPAY", Type: "full_time", Mode: "hybrid", Cur: "NGN", Min: 18000000, Max: 30000000, Visible: true, Weight: 9},
	{Title: "Frontend Engineer", Dept: "Engineering", Location: "Lagos", Entity: "GPAY", Type: "full_time", Mode: "hybrid", Cur: "NGN", Min: 12000000, Max: 20000000, Visible: true, Weight: 8},
	{Title: "Mobile Engineer (Flutter)", Dept: "Engineering", Location: "Nairobi", Entity: "MAMLAKA", Type: "full_time", Mode: "hybrid", Cur: "KES", Min: 3600000, Max: 6000000, Weight: 6},
	{Title: "Compliance Analyst", Dept: "Compliance", Location: "Lagos", Entity: "BLOC", Type: "full_time", Mode: "on_site", Cur: "NGN", Min: 9000000, Max: 14000000, Weight: 7},
	{Title: "Settlements Officer", Dept: "Operations", Location: "Lagos", Entity: "GPAY", Type: "full_time", Mode: "on_site", Cur: "NGN", Min: 5000000, Max: 8000000, Visible: true, Weight: 10},
	{Title: "Customer Success Associate", Dept: "Customer Success", Location: "Accra", Entity: "GPAY", Type: "full_time", Mode: "on_site", Cur: "GHS", Min: 60000, Max: 96000, Weight: 9},
	{Title: "Product Manager, Payments", Dept: "Product", Location: "Lagos", Entity: "GPAY", Type: "full_time", Mode: "hybrid", Cur: "NGN", Min: 20000000, Max: 32000000, Weight: 8},
	{Title: "Data Analyst", Dept: "Engineering", Location: "Toronto", Entity: "UVA", Type: "full_time", Mode: "remote", Cur: "CAD", Min: 70000, Max: 95000, Weight: 6},
	{Title: "Risk Manager", Dept: "Compliance", Location: "Lagos", Entity: "ERL", Type: "full_time", Mode: "on_site", Cur: "NGN", Min: 24000000, Max: 38000000, Weight: 4},
	{Title: "Sales Executive, B2B", Dept: "Sales", Location: "Nairobi", Entity: "MAMLAKA", Type: "full_time", Mode: "hybrid", Cur: "KES", Min: 2800000, Max: 4800000, Visible: true, Weight: 7},
	{Title: "Finance Business Partner", Dept: "Finance", Location: "Lagos", Entity: "BLOC", Type: "full_time", Mode: "on_site", Cur: "NGN", Min: 16000000, Max: 26000000, Weight: 5},
	{Title: "People Operations Partner", Dept: "People and Culture", Location: "Lagos", Entity: "GPAY", Type: "full_time", Mode: "hybrid", Cur: "NGN", Min: 10000000, Max: 16000000, Weight: 5},
	{Title: "Site Reliability Engineer", Dept: "Engineering", Location: "Remote", Entity: "GPAY", Type: "contract", Mode: "remote", Cur: "USD", Min: 48000, Max: 72000, Weight: 5},
	{Title: "Merchant Support Lead", Dept: "Customer Success", Location: "Lagos", Entity: "GACCEL", Type: "full_time", Mode: "on_site", Cur: "NGN", Min: 8000000, Max: 13000000, Visible: true, Weight: 6},
}

var crayClosed = []seedVacancy{
	{Title: "Treasury Analyst", Dept: "Finance", Location: "Lagos", Entity: "BLOC", Type: "full_time", Mode: "on_site", Cur: "NGN", Min: 12000000, Max: 18000000},
	{Title: "QA Engineer", Dept: "Engineering", Location: "Lagos", Entity: "GPAY", Type: "full_time", Mode: "hybrid", Cur: "NGN", Min: 9000000, Max: 15000000},
	{Title: "Operations Associate", Dept: "Operations", Location: "Accra", Entity: "GPAY", Type: "full_time", Mode: "on_site", Cur: "GHS", Min: 48000, Max: 72000},
}

var crayDraft = seedVacancy{Title: "Head of Partnerships", Dept: "Sales", Location: "Lagos", Entity: "GPAY", Type: "full_time", Mode: "hybrid", Cur: "NGN", Min: 30000000, Max: 48000000}

var acmeVacancies = []seedVacancy{
	{Title: "Payroll Specialist", Dept: "Finance", Location: "London", Type: "full_time", Mode: "hybrid", Cur: "GBP", Min: 45000, Max: 60000, Visible: true, Weight: 3},
	{Title: "Software Engineer", Dept: "Engineering", Location: "Remote", Type: "full_time", Mode: "remote", Cur: "GBP", Min: 60000, Max: 85000, Weight: 2},
}
var acmeClosed = []seedVacancy{{Title: "Office Coordinator", Dept: "Operations", Location: "London", Type: "part_time", Mode: "on_site", Cur: "GBP", Min: 24000, Max: 30000}}
var acmeDraft = seedVacancy{Title: "Marketing Manager", Dept: "Marketing", Location: "London", Type: "full_time", Mode: "hybrid", Cur: "GBP", Min: 55000, Max: 70000}

var firstNames = []string{"Adaeze", "Chinedu", "Ifeoma", "Tolu", "Emeka", "Funmi", "Kelechi", "Yetunde", "Segun", "Amara", "Bola", "Ngozi", "Femi", "Kemi", "Obinna", "Halima", "Ibrahim", "Zainab",
	"Wanjiru", "Kamau", "Achieng", "Otieno", "Njeri", "Mwangi", "Akinyi", "Kofi", "Ama", "Kwesi", "Esi", "Yaw", "Abena", "Kojo", "Daniel", "Sarah", "Michael", "Priya", "Ethan", "Grace", "Samuel", "Hannah"}
var lastNames = []string{"Okafor", "Adeyemi", "Nwosu", "Balogun", "Eze", "Ogunleye", "Abubakar", "Okonkwo", "Bello", "Adebayo", "Ibekwe", "Lawal", "Chukwu", "Danjuma", "Ojo", "Mensah", "Owusu",
	"Boateng", "Asante", "Agyeman", "Mutua", "Kariuki", "Odhiambo", "Wafula", "Njoroge", "Kimani", "Smith", "Brown", "Patel", "Nguyen", "Campbell", "Wilson", "Taylor", "Clarke"}
var locations = []string{"Lagos", "Abuja", "Ibadan", "Port Harcourt", "Nairobi", "Mombasa", "Accra", "Kumasi", "Toronto", "London"}
var sources = []string{"careers", "careers", "careers", "careers", "referral", "linkedin", "agency"}
var rejectionReasons = []string{"Not enough relevant experience", "Salary expectations out of range", "Role filled by another candidate", "Did not pass screening call", "Withdrew from process", "Skills assessment below threshold"}
var noteBodies = []string{"Strong communicator, good grasp of the domain.", "Asked sensible questions about the product roadmap.", "Notice period is one month.", "Referred by a current team member.",
	"Salary expectation is at the top of the band.", "Available to start within six weeks.", "Needs a follow up on right to work.", "Portfolio is solid, discuss depth of ownership in the panel."}
var interviewPanels = []string{"Kwame Mensah, Amina Okafor", "Amina Okafor", "Kwame Mensah", "Hiring manager and People partner", "Panel of three"}

// minimal valid PDF used as the seeded CV file.
var seedCV = []byte("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>endobj\ntrailer<</Root 1 0 R/Size 4>>\n%%EOF\n")

type seedApp struct {
	id, vacancy, candidate uuid.UUID
	vac                    *seedVacancy
	path                   []string
	times                  []time.Time
	outcome                string
	first, last, email     string
	phone, location, src   string
	reason                 string
	cvKey                  string
	note                   string
}

func (a *seedApp) final() string { return a.path[len(a.path)-1] }

func dwellDays(rng *rand.Rand, from string) int {
	switch from {
	case "applied":
		return 1 + rng.Intn(4)
	case "screening":
		return 2 + rng.Intn(5)
	case "interview":
		return 3 + rng.Intn(6)
	case "offer":
		return 2 + rng.Intn(5)
	}
	return 1
}

func seedTenant(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	var exists int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM vacancies WHERE tenant_id=$1`, sc.TenantID).Scan(&exists); err != nil {
		return err
	}
	if exists > 0 {
		return nil
	}
	if err := ensureStages(ctx, db, sc.TenantID); err != nil {
		return err
	}
	now := time.Now().UTC()
	rng := rand.New(rand.NewSource(int64(len(sc.TenantSlug))*104729 + 450)) // #nosec G404 -- demo seed data only, never runs outside seeding (not security relevant)

	open, closed, draft, plan := crayVacancies, crayClosed, crayDraft, crayPlan
	if sc.TenantSlug != "cray" {
		open, closed, draft, plan = acmeVacancies, acmeClosed, acmeDraft, smallPlan
	}
	entityIDs := make([]uuid.UUID, 0, len(sc.Entities))
	codes := make([]string, 0, len(sc.Entities))
	for c := range sc.Entities {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	for _, c := range codes {
		entityIDs = append(entityIDs, sc.Entities[c])
	}
	entityFor := func(code string, i int) *uuid.UUID {
		if id, ok := sc.Entities[code]; ok {
			return &id
		}
		if len(entityIDs) == 0 || code == "" {
			return nil
		}
		return &entityIDs[i%len(entityIDs)]
	}

	// users who interview and write notes
	names := map[uuid.UUID]string{}
	ur, err := db.QueryContext(ctx, `SELECT id, name FROM users WHERE tenant_id=$1`, sc.TenantID)
	if err != nil {
		return err
	}
	for ur.Next() {
		var id uuid.UUID
		var n string
		if err := ur.Scan(&id, &n); err != nil {
			ur.Close()
			return err
		}
		names[id] = n
	}
	ur.Close()
	var staff []uuid.UUID
	for _, em := range []string{"amina.okafor@cray.test", "kwame.mensah@cray.test", "owner@cray.test", "admin@acme.test", "jane.doe@acme.test"} {
		if id, ok := sc.Users[em]; ok {
			staff = append(staff, id)
		}
	}
	if len(staff) == 0 {
		return nil
	}

	// vacancies
	var vacs []*seedVacancy
	add := func(src []seedVacancy, status string) {
		for i := range src {
			v := src[i]
			v.status = status
			v.id = uuid.New()
			v.entityID = entityFor(v.Entity, len(vacs))
			vacs = append(vacs, &v)
		}
	}
	add(open, VacOpen)
	add(closed, VacClosed)
	add([]seedVacancy{draft}, VacDraft)
	var vrows [][]any
	for i, v := range vacs {
		v.posted = now.AddDate(0, 0, -(8 + (i*5)%80)).Truncate(time.Hour)
		var posted, closedAt, closes any
		if v.status != VacDraft {
			posted = v.posted
		}
		if v.status == VacClosed {
			posted = now.AddDate(0, 0, -(75 + i%12))
			v.posted = posted.(time.Time)
			closedAt = now.AddDate(0, 0, -(4 + i*3))
		}
		if v.status == VacOpen && i%3 == 0 {
			closes = now.AddDate(0, 0, 21+i*4).Format("2006-01-02")
		}
		unit := int64(100)
		mn, mx := v.Min*unit, v.Max*unit
		desc := fmt.Sprintf("%s joins the %s team in %s. You will own outcomes, work closely with colleagues across the group and help us serve merchants and customers across Africa and Canada.", v.Title, v.Dept, v.Location)
		req := "- 3 or more years of relevant experience\n- Clear written and spoken English\n- Comfortable working with regulated financial products\n- Strong ownership and attention to detail"
		pos := v.Weight
		_ = pos
		vrows = append(vrows, []any{v.id, sc.TenantID, v.Title, v.Dept, v.Location, v.entityID, v.Type, v.Mode, desc, req, v.status, 1 + i%3, mn, mx, v.Cur, v.Visible, posted, closes, closedAt, staff[0], now.AddDate(0, 0, -90)})
	}
	if err := bulk.Insert(ctx, db, "vacancies", []string{"id", "tenant_id", "title", "department", "location", "entity_id", "employment_type", "work_mode", "description", "requirements", "status", "openings",
		"salary_min_minor", "salary_max_minor", "salary_currency", "salary_visible", "posted_at", "closes_at", "closed_at", "created_by", "created_at"}, nil, vrows); err != nil {
		return fmt.Errorf("vacancies: %w", err)
	}

	// application outcomes and timelines
	type bucket struct {
		outcome string
		n       int
		path    []string
	}
	buckets := []bucket{
		{"hired", plan.Hired, []string{"applied", "screening", "interview", "offer", "hired"}},
		{"offer_open", plan.OfferOpen, []string{"applied", "screening", "interview", "offer"}},
		{"offer_declined", plan.OfferDeclined, []string{"applied", "screening", "interview", "offer", "rejected"}},
		{"interview_open", plan.InterviewOpen, []string{"applied", "screening", "interview"}},
		{"rej_interview", plan.RejInterview, []string{"applied", "screening", "interview", "rejected"}},
		{"screen_open", plan.ScreenOpen, []string{"applied", "screening"}},
		{"rej_screen", plan.RejScreen, []string{"applied", "screening", "rejected"}},
		{"applied_open", plan.AppliedOpen, []string{"applied"}},
		{"rej_applied", plan.RejApplied, []string{"applied", "rejected"}},
	}
	var closedVacs, openVacs []*seedVacancy
	for _, v := range vacs {
		switch v.status {
		case VacClosed:
			closedVacs = append(closedVacs, v)
		case VacOpen:
			openVacs = append(openVacs, v)
		}
	}
	var weighted []*seedVacancy
	for _, v := range openVacs {
		for i := 0; i < v.Weight+1; i++ {
			weighted = append(weighted, v)
		}
	}
	var apps []*seedApp
	seq := 0
	hiredIdx := 0
	for _, b := range buckets {
		for i := 0; i < b.n; i++ {
			seq++
			a := &seedApp{id: uuid.New(), candidate: uuid.New(), outcome: b.outcome, path: b.path}
			if b.outcome == "hired" && len(closedVacs) > 0 {
				a.vac = closedVacs[hiredIdx%len(closedVacs)]
				hiredIdx++
			} else {
				a.vac = weighted[rng.Intn(len(weighted))]
			}
			a.vacancy = a.vac.id
			a.first = firstNames[rng.Intn(len(firstNames))]
			a.last = lastNames[rng.Intn(len(lastNames))]
			a.email = strings.ToLower(fmt.Sprintf("%s.%s%d@example.test", a.first, a.last, seq))
			a.phone = fmt.Sprintf("+234 80%d %03d %04d", 1+rng.Intn(9), rng.Intn(1000), rng.Intn(10000))
			a.location = locations[rng.Intn(len(locations))]
			a.src = sources[rng.Intn(len(sources))]
			// timeline: dwell in each non final stage, then time spent in the current stage
			total := 0
			var gaps []int
			for k := 0; k < len(a.path)-1; k++ {
				d := dwellDays(rng, a.path[k])
				if a.path[k+1] == "rejected" {
					d = 2 + rng.Intn(9)
				}
				gaps = append(gaps, d)
				total += d
			}
			last := a.final()
			stay := 0
			if last != "hired" && last != "rejected" {
				stay = 1 + rng.Intn(9)
			}
			minAge := total + stay + 1
			maxAge := 89
			switch b.outcome {
			case "hired":
				minAge += 18
			case "offer_open", "offer_declined":
				minAge += 6
			}
			if minAge > maxAge {
				minAge = maxAge
			}
			age := minAge + rng.Intn(maxAge-minAge+1)
			if b.outcome == "hired" || b.outcome == "offer_open" {
				// keep the pipeline weighted towards recent applicants for open stages
				age = minAge + rng.Intn(1+(maxAge-minAge)/2)
			}
			t := now.Add(-time.Duration(age) * 24 * time.Hour).Add(-time.Duration(rng.Intn(10)) * time.Hour)
			a.times = append(a.times, t)
			for _, d := range gaps {
				t = t.Add(time.Duration(d)*24*time.Hour + time.Duration(rng.Intn(6))*time.Hour)
				a.times = append(a.times, t)
			}
			if strings.HasPrefix(b.outcome, "rej") || b.outcome == "offer_declined" {
				a.reason = rejectionReasons[rng.Intn(len(rejectionReasons))]
				if b.outcome == "offer_declined" {
					a.reason = "Candidate declined the offer"
				}
			}
			key, err := files.NewKey(sc.TenantID, "recruitment", "pdf")
			if err != nil {
				return err
			}
			a.cvKey = key
			if rng.Intn(3) == 0 {
				a.note = noteBodies[rng.Intn(len(noteBodies))]
			}
			apps = append(apps, a)
		}
	}
	// give the application list a natural order
	sort.SliceStable(apps, func(i, j int) bool { return apps[i].times[0].Before(apps[j].times[0]) })

	retention := RetentionDays()
	sum := sha256.Sum256(seedCV)
	cvHash := hex.EncodeToString(sum[:])
	store := files.Default()
	var crow, arow, hrow, irow, srow, orow, nrow [][]any
	userName := func(id uuid.UUID) string { return names[id] }
	for _, a := range apps {
		applied := a.times[0]
		crow = append(crow, []any{a.candidate, sc.TenantID, a.first, a.last, a.email, a.phone, a.location, applied.AddDate(0, 0, retention).Format("2006-01-02"), applied})
		if err := store.Put(ctx, a.cvKey, seedCV); err != nil {
			return fmt.Errorf("seed cv: %w", err)
		}
		var hiredAt any
		if a.final() == "hired" {
			hiredAt = a.times[len(a.times)-1]
		}
		arow = append(arow, []any{a.id, sc.TenantID, a.vacancy, a.candidate, a.final(), a.cvKey, "pdf", cvHash, len(seedCV), "", a.src, a.reason, hiredAt, applied, a.times[len(a.times)-1], a.times[len(a.times)-1]})
		for k, st := range a.path {
			var from any
			actor, actorName := any(nil), "Applicant"
			note := "Applied online"
			if k > 0 {
				from = a.path[k-1]
				u := staff[(k+len(a.email))%len(staff)]
				actor, actorName, note = u, userName(u), ""
				if st == "rejected" {
					note = a.reason
				}
				if st == "hired" {
					note = "Hired"
				}
			}
			hrow = append(hrow, []any{sc.TenantID, a.id, from, st, actor, actorName, note, a.times[k]})
		}
		reached := func(s string) int {
			for k, p := range a.path {
				if p == s {
					return k
				}
			}
			return -1
		}
		ik := reached("interview")
		var interviewID *uuid.UUID
		if ik >= 0 {
			id := uuid.New()
			interviewID = &id
			start := a.times[ik].Add(time.Duration(24+rng.Intn(48)) * time.Hour)
			status := "completed"
			if a.outcome == "interview_open" && rng.Intn(3) > 0 {
				start = now.Add(time.Duration(12+rng.Intn(200)) * time.Hour)
				status = "scheduled"
			} else if start.After(now) {
				start = now.Add(-3 * time.Hour)
			}
			typ := []string{"video", "video", "onsite", "panel", "technical", "phone"}[rng.Intn(6)]
			loc := "Google Meet"
			if typ == "onsite" || typ == "panel" {
				loc = "Lagos HQ, 3rd floor meeting room"
			}
			irow = append(irow, []any{id, sc.TenantID, a.id, start, 45 + 15*rng.Intn(3), typ, interviewPanels[rng.Intn(len(interviewPanels))], loc, status, staff[0], a.times[ik], a.times[ik]})
			// completed interviews carry scorecards, except a few left outstanding for the "due" badge
			if status == "completed" && !(a.outcome == "interview_open" && rng.Intn(3) == 0) {
				n := 1 + rng.Intn(min(3, len(staff)))
				for s := 0; s < n; s++ {
					u := staff[s]
					base := 3
					switch a.outcome {
					case "hired", "offer_open":
						base = 4
					case "rej_interview", "offer_declined":
						base = 2 + rng.Intn(2)
					}
					var rs []rating
					tot := 0
					for _, c := range DefaultCriteria {
						score := max(1, min(5, base+rng.Intn(2)-rng.Intn(2)))
						rs = append(rs, rating{c, score})
						tot += score
					}
					raw, _ := json.Marshal(rs)
					overall := math.Round(float64(tot)/float64(len(rs))*100) / 100
					rec := "yes"
					switch {
					case overall >= 4.3:
						rec = "strong_yes"
					case overall >= 3.3:
						rec = "yes"
					case overall >= 2.4:
						rec = "no"
					default:
						rec = "strong_no"
					}
					comment := []string{"Solid answers, good examples.", "Needs more depth on system design.", "Excellent communicator.", "Good culture fit.", ""}[rng.Intn(5)]
					when := start.Add(time.Duration(2+rng.Intn(20)) * time.Hour)
					if when.After(now) {
						when = now.Add(-time.Hour)
					}
					srow = append(srow, []any{uuid.New(), sc.TenantID, a.id, u, userName(u), *interviewID, string(raw), overall, rec, comment, when, when})
				}
			}
		}
		// offers
		if ok := reached("offer"); ok >= 0 {
			cur := a.vac.Cur
			salary := a.vac.Min + (a.vac.Max-a.vac.Min)*int64(30+rng.Intn(60))/100
			salary = salary / 1000 * 1000 * 100
			enc, err := sc.Crypto.EncryptString(sc.TenantID, offerLabel, strconv.FormatInt(salary, 10))
			if err != nil {
				return err
			}
			sent := a.times[ok].Add(4 * time.Hour)
			status, expires := OfferAccepted, sent.AddDate(0, 0, 10)
			var responded any = a.times[len(a.times)-1]
			switch a.outcome {
			case "offer_open":
				status, expires, responded = OfferSent, now.AddDate(0, 0, 3+rng.Intn(10)), nil
			case "offer_declined":
				status = OfferDeclined
			}
			orow = append(orow, []any{uuid.New(), sc.TenantID, a.id, enc, cur, sent.AddDate(0, 0, 30).Format("2006-01-02"), expires, status, sent, responded, staff[0], sent, sent})
		}
		if a.note != "" {
			u := staff[len(a.email)%len(staff)]
			at := a.times[0].Add(6 * time.Hour)
			if len(a.times) > 1 {
				at = a.times[1].Add(2 * time.Hour)
			}
			if at.After(now) {
				at = now.Add(-time.Hour)
			}
			nrow = append(nrow, []any{sc.TenantID, a.id, u, userName(u), a.note, at})
		}
	}
	if err := bulk.Insert(ctx, db, "candidates", []string{"id", "tenant_id", "first_name", "last_name", "email", "phone", "location", "retention_until", "created_at"}, nil, crow); err != nil {
		return fmt.Errorf("candidates: %w", err)
	}
	if err := bulk.Insert(ctx, db, "applications", []string{"id", "tenant_id", "vacancy_id", "candidate_id", "stage_key", "cv_key", "cv_ext", "cv_sha256", "cv_size", "cover_note", "source", "reject_reason",
		"hired_at", "applied_at", "stage_changed_at", "updated_at"}, nil, arow); err != nil {
		return fmt.Errorf("applications: %w", err)
	}
	if err := bulk.Insert(ctx, db, "application_stage_history", []string{"tenant_id", "application_id", "from_stage", "to_stage", "actor_user_id", "actor_name", "note", "created_at"}, nil, hrow); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	if err := bulk.Insert(ctx, db, "interviews", []string{"id", "tenant_id", "application_id", "starts_at", "duration_min", "type", "panel", "location", "status", "created_by", "created_at", "updated_at"}, nil, irow); err != nil {
		return fmt.Errorf("interviews: %w", err)
	}
	tm := make([]string, 12)
	tm[6] = "%s::jsonb"
	if err := bulk.Insert(ctx, db, "scorecards", []string{"id", "tenant_id", "application_id", "interviewer_id", "interviewer_name", "interview_id", "ratings", "overall", "recommendation", "comment", "created_at", "updated_at"}, tm, srow); err != nil {
		return fmt.Errorf("scorecards: %w", err)
	}
	if err := bulk.Insert(ctx, db, "offers", []string{"id", "tenant_id", "application_id", "salary_enc", "currency", "start_date", "expires_at", "status", "sent_at", "responded_at", "created_by", "created_at", "updated_at"}, nil, orow); err != nil {
		return fmt.Errorf("offers: %w", err)
	}
	if err := bulk.Insert(ctx, db, "application_notes", []string{"tenant_id", "application_id", "author_user_id", "author_name", "body", "created_at"}, nil, nrow); err != nil {
		return fmt.Errorf("notes: %w", err)
	}
	core.Log().Info("recruitment seeded", "tenant", sc.TenantSlug, "vacancies", len(vacs), "applications", len(apps))
	return nil
}
