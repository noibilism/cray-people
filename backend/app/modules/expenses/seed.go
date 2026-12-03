package expenses

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/exprec/bulk"
	"crayhr/app/lib/exprec/files"
)

// SeedOrder places expense seeds after the people foundation seed (100).
func (*Module) SeedOrder() int { return 400 }

type seedEmp struct {
	ID, EntityID           uuid.UUID
	GradeID, DeptID, MgrID *uuid.UUID
	UserID                 *uuid.UUID
	Name, Currency, Dept   string
	Email                  string
}

type seedLine struct {
	cat         category
	amount      int64
	date        time.Time
	desc, merch string
}

type seedClaim struct {
	id        uuid.UUID
	num       string
	emp       *seedEmp
	currency  string
	lines     []seedLine
	desc      string
	status    string
	flags     []string
	details   map[string]any
	message   string
	receipts  int
	created   time.Time
	submitted *time.Time
	mgrAt     *time.Time
	finAt     *time.Time
	paidAt    *time.Time
	rejAt     *time.Time
	reason    string
	infoMsg   string
	infoFrom  string
	mgrUser   *uuid.UUID
	mgrName   string
	batch     uuid.UUID
	payoutRef string
}

func (c *seedClaim) total() int64 {
	var t int64
	for _, l := range c.lines {
		t += l.amount
	}
	return t
}

func (c *seedClaim) primary() seedLine {
	b := c.lines[0]
	for _, l := range c.lines[1:] {
		if l.amount > b.amount {
			b = l
		}
	}
	return b
}

func (c *seedClaim) latest() time.Time {
	d := c.lines[0].date
	for _, l := range c.lines {
		if l.date.After(d) {
			d = l.date
		}
	}
	return d
}

var merchants = map[string]map[string][]string{
	"meals": {
		"NGN": {"Chicken Republic", "The Place", "Cafe Neo", "Mr Biggs", "Sweet Sensation", "Yellow Chilli"},
		"KES": {"Java House", "Artcaffe", "Kenchic Inn", "Pizza Inn"},
		"GHS": {"Papaye", "Buka Restaurant", "Cafe Kwae", "Pizza Man Chickenman"},
		"CAD": {"Tim Hortons", "Subway", "Harvey's", "Starbucks"},
		"USD": {"Panera Bread", "Shake Shack", "Starbucks"},
	},
	"transport": {
		"NGN": {"Uber", "Bolt", "inDrive", "Total Energies"},
		"KES": {"Uber", "Little Cab", "Bolt", "Rubis"},
		"GHS": {"Yango", "Bolt", "Uber", "Goil"},
		"CAD": {"Uber", "TTC", "Presto", "Petro-Canada"},
		"USD": {"Uber", "Lyft", "Hertz"},
	},
	"travel": {
		"NGN": {"Air Peace", "Arik Air", "Ibom Air", "Ethiopian Airlines"},
		"KES": {"Kenya Airways", "Jambojet", "Ethiopian Airlines"},
		"GHS": {"Africa World Airlines", "Passion Air", "Ethiopian Airlines"},
		"CAD": {"Air Canada", "WestJet", "Porter Airlines"},
		"USD": {"Delta", "Emirates", "British Airways", "Kenya Airways"},
	},
	"accommodation": {
		"NGN": {"Transcorp Hilton Abuja", "Radisson Blu Lagos", "Ibis Styles Ikeja", "Eko Hotels"},
		"KES": {"Serena Hotel", "Tamarind Tree Hotel", "Sarova Stanley"},
		"GHS": {"Labadi Beach Hotel", "Kempinski Gold Coast", "Alisa Hotel"},
		"CAD": {"Fairmont Royal York", "Hilton Toronto", "Delta Hotels"},
		"USD": {"Marriott", "Hilton", "Radisson"},
	},
	"communication": {
		"NGN": {"MTN", "Airtel", "Glo"}, "KES": {"Safaricom", "Airtel Kenya"}, "GHS": {"Vodafone Ghana", "MTN Ghana"}, "CAD": {"Bell", "Rogers"}, "USD": {"T-Mobile"},
	},
	"software": {
		"NGN": {"Notion", "Figma", "JetBrains", "GitHub", "Postman", "Atlassian"}, "KES": {"Notion", "Figma", "GitHub", "Slack"},
		"GHS": {"Notion", "Figma", "GitHub"}, "CAD": {"Notion", "Figma", "GitHub"}, "USD": {"Notion", "Figma", "JetBrains", "GitHub", "Postman", "Datadog"},
	},
	"office": {
		"NGN": {"Jumia", "Shoprite", "Office World", "Konga"}, "KES": {"Naivas", "Text Book Centre"}, "GHS": {"Melcom", "Shoprite"}, "CAD": {"Staples", "Amazon.ca"}, "USD": {"Staples", "Amazon"},
	},
	"training": {
		"NGN": {"Coursera", "Lagos Business School", "ACAMS", "Udemy"}, "KES": {"Strathmore Business School", "Coursera"}, "GHS": {"GIMPA", "Coursera"}, "CAD": {"Coursera", "Humber College"}, "USD": {"Coursera", "ACAMS", "Pluralsight"},
	},
	"client_entertainment": {
		"NGN": {"Nok by Alara", "RSVP Lagos", "Cactus Restaurant"}, "KES": {"Carnivore", "Talisman"}, "GHS": {"Skybar 25", "Santoku"}, "CAD": {"Canoe", "Reds Bistro"}, "USD": {"Nobu", "Smith & Wollensky"},
	},
	"other": {
		"NGN": {"DHL", "GTBank charges", "NIPOST"}, "KES": {"G4S Courier", "Posta Kenya"}, "GHS": {"Ghana Post", "DHL"}, "CAD": {"Canada Post", "Purolator"}, "USD": {"FedEx", "DHL"},
	},
}

var descriptions = map[string][]string{
	"meals":                {"Working lunch during audit prep", "Team lunch after release", "Late night dinner during incident", "Lunch with settlement partners", "Breakfast meeting with compliance"},
	"transport":            {"Client visit transport", "Office to bank branch", "Airport transfer", "Fuel for field visit", "Ride to partner meeting"},
	"travel":               {"Return flight for client workshop", "Flight to regional office review", "Flight for partner bank visit", "Conference travel"},
	"accommodation":        {"Hotel for two nights, client workshop", "Hotel for regional review", "Accommodation during partner onboarding"},
	"communication":        {"Monthly data bundle", "Airtime for customer calls", "Mobile bill reimbursement"},
	"software":             {"Annual licence renewal", "Team plan subscription", "Developer tooling subscription"},
	"office":               {"Printer toner and paper", "Stationery for onboarding", "Small equipment for the support desk", "Refreshments for training day"},
	"training":             {"Compliance certification exam fee", "Online course for payments engineering", "Conference registration"},
	"client_entertainment": {"Dinner with partner bank team", "Client appreciation lunch", "Hosting prospect delegation"},
	"other":                {"Courier charges for signed agreements", "Bank charges for verification", "Document notarisation"},
}

// share of claims per category and amount range in NGN equivalents.
var catMix = []struct {
	code   string
	weight int
	lo, hi float64
}{
	{"meals", 28, 3000, 21000}, {"transport", 24, 2000, 34000}, {"travel", 9, 80000, 700000}, {"accommodation", 7, 60000, 480000},
	{"communication", 10, 3000, 24000}, {"software", 6, 15000, 200000}, {"office", 6, 5000, 80000}, {"training", 3, 40000, 450000},
	{"client_entertainment", 4, 20000, 140000}, {"other", 3, 5000, 40000},
}

var rejectReasons = []string{"Missing receipt", "Not a business expense", "Duplicate of an earlier claim", "Exceeds policy limit without prior approval", "Personal expense"}

var tinyPNG = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0xda, 0x63, 0x64, 0x60, 0xf8, 0x5f, 0x0f, 0x00, 0x02, 0x87, 0x01, 0x80, 0xeb, 0x47, 0xba, 0x92, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82}

type gen struct {
	rng     *rand.Rand
	now     time.Time
	cats    map[string]category
	rules   ruleSet
	emps    []*seedEmp
	cum     []float64
	counter int
	byEmail map[string]*seedEmp
	byID    map[uuid.UUID]*seedEmp
}

func (g *gen) pickEmp() *seedEmp {
	x := g.rng.Float64() * g.cum[len(g.cum)-1]
	i := sort.SearchFloat64s(g.cum, x)
	if i >= len(g.emps) {
		i = len(g.emps) - 1
	}
	return g.emps[i]
}

func (g *gen) money(ngn float64, cur string) int64 {
	f := perNGN[cur]
	if f == 0 {
		f = 1
	}
	whole := math.Round(ngn * f)
	if whole < 1 {
		whole = 1
	}
	mult := int64(1)
	for i := 0; i < exponent(cur); i++ {
		mult *= 10
	}
	m := int64(whole) * mult
	if exponent(cur) == 2 && g.rng.Float64() < 0.3 {
		m += 50
	}
	return m
}

func (g *gen) pickCat() (string, float64, float64) {
	total := 0
	for _, c := range catMix {
		total += c.weight
	}
	x := g.rng.Intn(total)
	for _, c := range catMix {
		if x < c.weight {
			return c.code, c.lo, c.hi
		}
		x -= c.weight
	}
	return "meals", 3000, 21000
}

func (g *gen) pickStr(ss []string) string { return ss[g.rng.Intn(len(ss))] }

func (g *gen) merchant(code, cur string) string {
	m := merchants[code][cur]
	if len(m) == 0 {
		m = merchants[code]["USD"]
	}
	return g.pickStr(m)
}

func weekday(t time.Time, back bool) time.Time {
	for t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		if back {
			t = t.AddDate(0, 0, -1)
		} else {
			t = t.AddDate(0, 0, 1)
		}
	}
	return t
}

func day(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }

// newClaim builds one claim without status. over multiplies the amount past the policy limit.
func (g *gen) newClaim(emp *seedEmp, ageDays int, weekendOK bool, over bool, forceCat string) *seedClaim {
	code, lo, hi := g.pickCat()
	if forceCat != "" {
		code = forceCat
		for _, c := range catMix {
			if c.code == forceCat {
				lo, hi = c.lo, c.hi
			}
		}
	}
	cur := emp.Currency
	if (code == "travel" || code == "accommodation" || code == "software") && g.rng.Float64() < 0.12 {
		cur = "USD"
	}
	g.counter++
	c := &seedClaim{id: uuid.New(), num: fmt.Sprintf("EXP-%07d", 1000000+g.counter*7%8999999), emp: emp, currency: cur}
	date := day(g.now.AddDate(0, 0, -ageDays))
	if !(weekendOK && g.rng.Float64() < 0.06) {
		date = weekday(date, true)
	}
	n := 1
	switch r := g.rng.Float64(); {
	case r > 0.95:
		n = 3
	case r > 0.80:
		n = 2
	}
	cat := g.cats[code]
	for i := 0; i < n; i++ {
		lc, llo, lhi := code, lo, hi
		if i > 0 { // trips: flight + hotel + meals, or meals + transport
			alt := []string{"meals", "transport"}
			lc = alt[(i+g.rng.Intn(2))%2]
			for _, m := range catMix {
				if m.code == lc {
					llo, lhi = m.lo, m.hi
				}
			}
		}
		amt := llo + g.rng.Float64()*(lhi-llo)
		if cur == "USD" && lc == code {
			amt = amt * 0.9
		}
		mer := g.merchant(lc, cur)
		d := date
		if i > 0 {
			d = date.AddDate(0, 0, -g.rng.Intn(2))
		}
		c.lines = append(c.lines, seedLine{cat: g.cats[lc], amount: g.money(amt, cur), date: d, desc: g.pickStr(descriptions[lc]), merch: mer})
	}
	c.desc = c.lines[0].desc
	if n > 1 {
		c.desc = "Trip: " + strings.ToLower(c.lines[0].desc[:1]) + c.lines[0].desc[1:]
	}
	_ = cat
	if over {
		p := c.lines[0]
		lim := g.rules.resolve(p.cat.ID, emp.EntityID, emp.GradeID, cur)
		if lim.PerClaim != nil {
			c.lines[0].amount = int64(float64(*lim.PerClaim) * (1.3 + g.rng.Float64()*1.2))
			c.lines[0].amount -= c.lines[0].amount % 100
		}
	}
	c.created = day(c.latest()).Add(time.Duration(1+g.rng.Intn(3))*24*time.Hour + time.Duration(8+g.rng.Intn(9))*time.Hour)
	if c.created.After(g.now) {
		c.created = g.now.Add(-time.Hour)
	}
	return c
}

// flag computes the flags the live engine would set for this claim (without monthly and duplicate checks).
func (g *gen) flag(c *seedClaim, hasReceipt bool) {
	c.details = map[string]any{}
	add := func(f string) {
		for _, x := range c.flags {
			if x == f {
				return
			}
		}
		c.flags = append(c.flags, f)
	}
	var msgs []string
	sums := map[uuid.UUID]int64{}
	names := map[uuid.UUID]string{}
	for _, l := range c.lines {
		sums[l.cat.ID] += l.amount
		names[l.cat.ID] = l.cat.Name
	}
	ids := make([]uuid.UUID, 0, len(sums))
	for id := range sums {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	for _, id := range ids {
		lim := g.rules.resolve(id, c.emp.EntityID, c.emp.GradeID, c.currency)
		if lim.PerClaim != nil && sums[id] > *lim.PerClaim {
			add(FlagOverLimit)
			msgs = append(msgs, fmt.Sprintf("%s limit is %s per claim; this claim has %s.", names[id], FormatMoney(*lim.PerClaim, c.currency), FormatMoney(sums[id], c.currency)))
		}
	}
	if !hasReceipt {
		for _, l := range c.lines {
			if lim := g.rules.resolve(l.cat.ID, c.emp.EntityID, c.emp.GradeID, c.currency); lim.ReceiptAbove != nil && l.amount > *lim.ReceiptAbove {
				add(FlagNoReceipt)
				msgs = append(msgs, fmt.Sprintf("A receipt is required for amounts above %s.", FormatMoney(*lim.ReceiptAbove, c.currency)))
				break
			}
		}
	}
	for _, l := range c.lines {
		if l.date.Weekday() == time.Saturday || l.date.Weekday() == time.Sunday {
			add(FlagWeekend)
			break
		}
	}
	sort.Strings(c.flags)
	c.message = strings.Join(msgs, " ")
}

// Seed loads about three years of expense claims (and a smaller set for other tenants). Idempotent.
func (*Module) Seed(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	var exists int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM expense_claims WHERE tenant_id=$1`, sc.TenantID).Scan(&exists); err != nil {
		return err
	}
	if exists > 0 {
		return nil
	}
	if err := ensureDefaults(ctx, db, sc.TenantID); err != nil {
		return err
	}
	// make sure USD and entity currency rules exist for tenants seeded earlier without them
	cats, err := loadCategories(ctx, db, sc.TenantID, true)
	if err != nil {
		return err
	}
	rules, err := loadRules(ctx, db, sc.TenantID, "")
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT e.id, e.entity_id, e.grade_id, e.department_id, e.manager_id, e.user_id, e.first_name || ' ' || e.last_name, e.pay_currency, coalesce(d.code,''), lower(e.work_email)
		FROM employees e LEFT JOIN departments d ON d.tenant_id=e.tenant_id AND d.id=e.department_id
		WHERE e.tenant_id=$1 AND e.status IN ('active','on_leave','notice') ORDER BY e.employee_number`, sc.TenantID)
	if err != nil {
		return err
	}
	g := &gen{now: time.Now().UTC(), cats: map[string]category{}, rules: rules, byEmail: map[string]*seedEmp{}, byID: map[uuid.UUID]*seedEmp{}}
	g.rng = rand.New(rand.NewSource(int64(len(sc.TenantSlug))*7919 + 20260101)) // #nosec G404 -- demo seed data only, never runs outside seeding (not security relevant)
	for _, c := range cats {
		g.cats[c.Code] = c
	}
	for rows.Next() {
		e := &seedEmp{}
		var gr, dp, mg, us uuid.NullUUID
		if err := rows.Scan(&e.ID, &e.EntityID, &gr, &dp, &mg, &us, &e.Name, &e.Currency, &e.Dept, &e.Email); err != nil {
			rows.Close()
			return err
		}
		if gr.Valid {
			v := gr.UUID
			e.GradeID = &v
		}
		if dp.Valid {
			v := dp.UUID
			e.DeptID = &v
		}
		if mg.Valid {
			v := mg.UUID
			e.MgrID = &v
		}
		if us.Valid {
			v := us.UUID
			e.UserID = &v
		}
		if !ValidCurrency(e.Currency) {
			e.Currency = "NGN"
		}
		g.emps = append(g.emps, e)
		g.byEmail[e.Email] = e
		g.byID[e.ID] = e
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(g.emps) == 0 {
		return nil
	}
	mult := map[string]float64{"SAL": 2, "OPS": 1.5, "CS": 1.2, "ENG": 0.8}
	var total float64
	for _, e := range g.emps {
		w := 0.0
		if g.rng.Float64() > 0.3 {
			w = 0.3 + g.rng.Float64()*3
			if m, ok := mult[e.Dept]; ok {
				w *= m
			}
		}
		total += w
		g.cum = append(g.cum, total)
	}
	if total == 0 {
		g.cum[len(g.cum)-1] = 1
	}
	finUser, finName := uuid.Nil, "Finance"
	for _, em := range []string{"ngozi.amadi@cray.test", "admin@acme.test"} {
		if id, ok := sc.Users[em]; ok {
			finUser = id
			_ = db.QueryRowContext(ctx, `SELECT name FROM users WHERE tenant_id=$1 AND id=$2`, sc.TenantID, id).Scan(&finName)
			break
		}
	}
	var fin *uuid.UUID
	if finUser != uuid.Nil {
		fin = &finUser
	}
	// managers' names and user ids
	mgrName := func(e *seedEmp) (*uuid.UUID, string) {
		if e.MgrID == nil {
			return nil, ""
		}
		if m := g.byID[*e.MgrID]; m != nil {
			return m.UserID, m.Name
		}
		return nil, "Line manager"
	}

	scale := 1.0
	if sc.TenantSlug != "cray" {
		scale = 0.02
	}
	var claims []*seedClaim
	mk := func(n int, from, to int) {
		for i := 0; i < int(float64(n)*scale+0.5); i++ {
			age := from + g.rng.Intn(to-from)
			c := g.newClaim(g.pickEmp(), age, true, g.rng.Float64() < 0.04, "")
			claims = append(claims, c)
		}
	}
	mk(1240, 14, 365)
	mk(650, 365, 730)
	mk(330, 730, 1095)
	histCount := len(claims)

	// assign terminal statuses and timelines to history claims
	for _, c := range claims {
		r := g.rng.Float64()
		hasReceipt := g.rng.Float64() < 0.93
		for _, l := range c.lines {
			if lim := g.rules.resolve(l.cat.ID, c.emp.EntityID, c.emp.GradeID, c.currency); lim.ReceiptAbove != nil && l.amount <= *lim.ReceiptAbove && g.rng.Float64() < 0.5 {
				hasReceipt = false
			}
		}
		if hasReceipt {
			c.receipts = 1
			if g.rng.Float64() < 0.08 {
				c.receipts = 2
			}
		}
		g.flag(c, hasReceipt)
		sub := c.created.Add(2 * time.Hour)
		c.submitted = &sub
		uid, name := mgrName(c.emp)
		switch {
		case r < 0.06:
			c.status = StRejected
			t := sub.Add(26 * time.Hour)
			c.rejAt = &t
			c.reason = g.pickStr(rejectReasons)
			c.mgrName = name
			if g.rng.Float64() < 0.4 {
				t2 := sub.Add(74 * time.Hour)
				c.rejAt = &t2
				c.mgrName = ""
				m := sub.Add(24 * time.Hour)
				c.mgrAt = &m
				c.mgrUser = uid
				c.infoFrom = "finance"
			}
		case r < 0.09:
			c.status = StWithdrawn
		default:
			c.status = StPaid
			m := sub.Add(time.Duration(8+g.rng.Intn(40)) * time.Hour)
			f := m.Add(time.Duration(20+g.rng.Intn(60)) * time.Hour)
			p := f.Add(time.Duration(3+g.rng.Intn(10)) * 24 * time.Hour)
			if p.After(g.now.Add(-24 * time.Hour)) {
				p = g.now.Add(-24 * time.Hour)
				if f.After(p) {
					f = p.Add(-time.Hour)
					if m.After(f) {
						m = f.Add(-time.Hour)
					}
				}
			}
			if c.emp.MgrID != nil {
				c.mgrAt, c.mgrUser, c.mgrName = &m, uid, name
			}
			c.finAt, c.paidAt = &f, &p
		}
	}

	// the recent window: pending queue, awaiting payout, info requested, recent paid
	recent := func(emp *seedEmp, age int, cat string, ok bool) *seedClaim {
		c := g.newClaim(emp, age, false, false, cat)
		// keep controlled claims inside 70% of the limits
		for i := range c.lines {
			lim := g.rules.resolve(c.lines[i].cat.ID, emp.EntityID, emp.GradeID, c.currency)
			if lim.PerClaim != nil && c.lines[i].amount > *lim.PerClaim*6/10 {
				c.lines[i].amount = *lim.PerClaim * 6 / 10
				c.lines[i].amount -= c.lines[i].amount % 100
				if c.lines[i].amount < 100 {
					c.lines[i].amount = 100
				}
			}
		}
		if len(c.lines) > 1 { // single lines keep the queue readable
			c.lines = c.lines[:1]
			c.desc = c.lines[0].desc
		}
		if ok {
			c.receipts = 1
		}
		g.flag(c, ok)
		sub := c.created.Add(time.Hour)
		c.submitted = &sub
		return c
	}
	withMgr := func() *seedEmp {
		// Prefer an employee with a manager and no login; small tenants may have none, so fall back.
		var anyMgr *seedEmp
		for i := 0; i < 5000; i++ {
			e := g.pickEmp()
			if e.MgrID != nil && e.UserID == nil {
				return e
			}
			if e.MgrID != nil && anyMgr == nil {
				anyMgr = e
			}
		}
		if anyMgr != nil {
			return anyMgr
		}
		return g.pickEmp()
	}
	nPending := 23
	if scale < 1 {
		nPending = 3
	}
	var pending []*seedClaim
	tunde := g.byEmail["tunde.bello@cray.test"]
	if tunde == nil {
		tunde = g.byEmail["jane.doe@acme.test"]
	}
	for i := 0; i < nPending; i++ {
		emp := withMgr()
		cat := []string{"meals", "transport", "software", "communication", "office", "training", "travel"}[i%7]
		if tunde != nil && i < 2 && scale == 1 {
			emp = tunde
			cat = []string{"meals", "transport"}[i]
		}
		c := recent(emp, 1+i/3, cat, true)
		if i < 14 || scale < 1 {
			c.status = StSubmitted
		} else {
			c.status = StManagerApproved
			m := c.submitted.Add(20 * time.Hour)
			c.mgrAt = &m
			uid, name := mgrName(emp)
			c.mgrUser, c.mgrName = uid, name
		}
		pending = append(pending, c)
	}
	if scale == 1 {
		// four flagged: over limit, missing receipt, and one duplicate pair
		p := pending
		// over limit meals
		p[3].lines = []seedLine{{cat: g.cats["meals"], amount: g.money(85000, p[3].currency), date: p[3].lines[0].date, desc: "Team dinner for audit sign-off", merch: g.merchant("meals", p[3].currency)}}
		p[3].desc = p[3].lines[0].desc
		p[3].flags, p[3].message = nil, ""
		g.flag(p[3], true)
		// missing receipt
		p[16].lines = []seedLine{{cat: g.cats["travel"], amount: g.money(340000, p[16].currency), date: p[16].lines[0].date, desc: "Flight for partner bank visit", merch: g.merchant("travel", p[16].currency)}}
		p[16].desc = p[16].lines[0].desc
		p[16].receipts = 0
		p[16].flags, p[16].message = nil, ""
		g.flag(p[16], false)
		// duplicate pair on the same employee, amount and date
		a, b := p[8], p[9]
		b.emp = a.emp
		b.currency = a.currency
		b.lines = []seedLine{{cat: g.cats["software"], amount: g.money(45000, a.currency), date: a.lines[0].date, desc: "Team plan subscription", merch: "Figma"}}
		a.lines = []seedLine{b.lines[0]}
		a.desc, b.desc = "Team plan subscription", "Team plan subscription"
		a.status, b.status = StSubmitted, StSubmitted
		a.mgrAt, b.mgrAt = nil, nil
		for _, c := range []*seedClaim{a, b} {
			c.flags, c.message = nil, ""
			g.flag(c, true)
			c.flags = append(c.flags, FlagDuplicate)
			sort.Strings(c.flags)
			other := a.num
			if c == a {
				other = b.num
			}
			c.details["duplicate"] = map[string]any{"of": []string{other}}
			c.message = strings.TrimSpace(c.message + " This looks like a duplicate of an earlier claim with the same amount and date.")
		}
		p[3].details["over_limit"] = []map[string]any{{"category": "meals", "scope": "claim"}}
	}
	claims = append(claims, pending...)

	nApproved, nInfo, nRecent := 9, 3, 25
	if scale < 1 {
		nApproved, nInfo, nRecent = 1, 1, 2
	}
	for i := 0; i < nApproved; i++ {
		c := recent(g.pickEmp(), 6+i*2, "", true)
		c.status = StFinanceApproved
		uid, name := mgrName(c.emp)
		m := c.submitted.Add(20 * time.Hour)
		f := m.Add(30 * time.Hour)
		if c.emp.MgrID != nil {
			c.mgrAt, c.mgrUser, c.mgrName = &m, uid, name
		}
		c.finAt = &f
		c.flags, c.message = nil, ""
		g.flag(c, true)
		claims = append(claims, c)
	}
	for i := 0; i < nInfo; i++ {
		c := recent(withMgr(), 4+i*3, "", i > 0)
		c.status = StInfoRequested
		c.infoFrom = "finance"
		c.infoMsg = []string{"Please attach the original receipt", "Which client or project was this for?", "The amount differs from the receipt, please confirm"}[i%3]
		uid, name := mgrName(c.emp)
		m := c.submitted.Add(20 * time.Hour)
		c.mgrAt, c.mgrUser, c.mgrName = &m, uid, name
		claims = append(claims, c)
	}
	for i := 0; i < nRecent; i++ {
		c := recent(g.pickEmp(), 8+i/3, "", true)
		uid, name := mgrName(c.emp)
		m := c.submitted.Add(15 * time.Hour)
		f := m.Add(26 * time.Hour)
		p := f.Add(48 * time.Hour)
		if p.After(g.now) {
			p = g.now.Add(-time.Hour)
			if f.After(p) {
				f = p.Add(-time.Hour)
				if m.After(f) {
					m = f.Add(-time.Hour)
				}
			}
		}
		if c.emp.MgrID != nil {
			c.mgrAt, c.mgrUser, c.mgrName = &m, uid, name
		}
		if i%11 == 10 {
			c.status = StRejected
			t := c.submitted.Add(30 * time.Hour)
			c.rejAt, c.reason = &t, g.pickStr(rejectReasons)
		} else {
			c.status = StPaid
			c.finAt, c.paidAt = &f, &p
		}
		c.flags, c.message = nil, ""
		g.flag(c, true)
		claims = append(claims, c)
	}
	_ = histCount

	// payout batches for paid claims, one per entity, currency and month
	type bk struct {
		entity   uuid.UUID
		currency string
		month    string
	}
	type batch struct {
		id    uuid.UUID
		ref   string
		total int64
		count int
		at    time.Time
	}
	batches := map[bk]*batch{}
	var bkeys []bk
	entCode := map[uuid.UUID]string{}
	er, err := db.QueryContext(ctx, `SELECT id, code FROM entities WHERE tenant_id=$1`, sc.TenantID)
	if err != nil {
		return err
	}
	for er.Next() {
		var id uuid.UUID
		var code string
		if err := er.Scan(&id, &code); err != nil {
			er.Close()
			return err
		}
		entCode[id] = code
	}
	er.Close()
	for _, c := range claims {
		if c.status != StPaid || c.paidAt == nil {
			continue
		}
		k := bk{c.emp.EntityID, c.currency, c.paidAt.Format("200601")}
		b := batches[k]
		if b == nil {
			ref := fmt.Sprintf("EXB-%s-%s-%s", k.month, strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(entCode[k.entity])), k.currency)
			b = &batch{id: uuid.New(), ref: ref, at: *c.paidAt}
			batches[k] = b
			bkeys = append(bkeys, k)
		}
		b.total += c.total()
		b.count++
		if c.paidAt.After(b.at) {
			b.at = *c.paidAt
		}
		c.batch, c.payoutRef = b.id, "MOCK-"+b.ref
	}
	sort.Slice(bkeys, func(i, j int) bool {
		a, b := bkeys[i], bkeys[j]
		if a.month != b.month {
			return a.month < b.month
		}
		if a.entity != b.entity {
			return a.entity.String() < b.entity.String()
		}
		return a.currency < b.currency
	})
	var brows [][]any
	for _, k := range bkeys {
		b := batches[k]
		brows = append(brows, []any{b.id, sc.TenantID, k.entity, b.ref, k.currency, b.total, b.count, "mock", fin, b.at})
	}
	if err := bulk.Insert(ctx, db, "expense_payout_batches", []string{"id", "tenant_id", "entity_id", "reference", "currency", "total_minor", "claim_count", "provider", "paid_by", "created_at"}, nil, brows); err != nil {
		return fmt.Errorf("payout batches: %w", err)
	}

	// claims
	var crow, lrow, rrow, hrow [][]any
	var storeKeys []string
	store := files.Default()
	sort.SliceStable(claims, func(i, j int) bool { return claims[i].created.Before(claims[j].created) })
	for _, c := range claims {
		prim := c.primary()
		det, _ := json.Marshal(c.details)
		var mu, fu any
		if c.mgrUser != nil {
			mu = *c.mgrUser
		}
		if c.finAt != nil && fin != nil {
			fu = *fin
		}
		var infoFrom any
		if c.infoFrom != "" && (c.status == StInfoRequested) {
			infoFrom = c.infoFrom
		}
		var rejBy any
		if c.rejAt != nil && fin != nil {
			rejBy = *fin
		}
		var batchID any
		var payRef any
		if c.batch != uuid.Nil {
			batchID, payRef = c.batch, c.payoutRef
		}
		var created any = c.created
		crow = append(crow, []any{c.id, sc.TenantID, c.num, c.emp.ID, c.emp.EntityID, c.emp.DeptID, c.emp.GradeID, prim.cat.ID, c.desc, prim.merch, c.total(), c.currency,
			c.latest().Format("2006-01-02"), c.status, strings.Join(c.flags, ","), string(det), c.message, c.receipts, c.submitted, mu, c.mgrAt, fu, c.finAt, infoFrom, c.infoMsg,
			c.reason, rejBy, c.rejAt, c.paidAt, batchID, payRef, c.emp.UserID, created, c.updated()})
		for i, l := range c.lines {
			lrow = append(lrow, []any{uuid.New(), sc.TenantID, c.id, i, l.cat.ID, l.desc, l.merch, l.date.Format("2006-01-02"), l.amount, c.currency, created})
		}
		for i := 0; i < c.receipts; i++ {
			key, err := files.NewKey(sc.TenantID, "expenses", "png")
			if err != nil {
				return err
			}
			if err := store.Put(ctx, key, tinyPNG); err != nil {
				return fmt.Errorf("seed receipt: %w", err)
			}
			storeKeys = append(storeKeys, key)
			sum := sha256.Sum256([]byte(c.id.String() + fmt.Sprint(i)))
			rrow = append(rrow, []any{uuid.New(), sc.TenantID, c.id, key, "image/png", len(tinyPNG), hex.EncodeToString(sum[:]), c.emp.UserID, c.created.Add(30 * time.Minute)})
		}
		hrow = append(hrow, seedHistory(sc.TenantID, c, fin, finName)...)
	}
	cols := []string{"id", "tenant_id", "claim_number", "employee_id", "entity_id", "department_id", "grade_id", "category_id", "description", "merchant", "amount_minor", "currency",
		"expense_date", "status", "flags", "flag_details", "policy_message", "receipts_count", "submitted_at", "manager_approved_by", "manager_approved_at", "finance_approved_by", "finance_approved_at",
		"info_from", "info_message", "reject_reason", "rejected_by", "rejected_at", "paid_at", "payout_batch_id", "payout_ref", "created_by", "created_at", "updated_at"}
	tmpl := make([]string, len(cols))
	tmpl[14] = "string_to_array(%s, ',')"
	tmpl[15] = "%s::jsonb"
	if err := bulk.Insert(ctx, db, "expense_claims", cols, tmpl, crow); err != nil {
		return fmt.Errorf("claims: %w", err)
	}
	if err := bulk.Insert(ctx, db, "expense_claim_lines", []string{"id", "tenant_id", "claim_id", "position", "category_id", "description", "merchant", "expense_date", "amount_minor", "currency", "created_at"}, nil, lrow); err != nil {
		return fmt.Errorf("lines: %w", err)
	}
	if err := bulk.Insert(ctx, db, "expense_receipts", []string{"id", "tenant_id", "claim_id", "storage_key", "content_type", "size_bytes", "sha256", "uploaded_by", "created_at"}, nil, rrow); err != nil {
		return fmt.Errorf("receipts: %w", err)
	}
	if err := bulk.Insert(ctx, db, "expense_history", []string{"tenant_id", "claim_id", "action", "from_status", "to_status", "actor_user_id", "actor_name", "note", "created_at"}, nil, hrow); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	core.Log().Info("expenses seeded", "tenant", sc.TenantSlug, "claims", len(claims), "receipts", len(rrow))
	return nil
}

func (c *seedClaim) updated() time.Time {
	t := c.created
	for _, p := range []*time.Time{c.submitted, c.mgrAt, c.finAt, c.paidAt, c.rejAt} {
		if p != nil && p.After(t) {
			t = *p
		}
	}
	return t
}

func seedHistory(tenant uuid.UUID, c *seedClaim, fin *uuid.UUID, finName string) [][]any {
	var out [][]any
	add := func(action, from, to string, actor *uuid.UUID, name, note string, at time.Time) {
		var f, t, a any
		if from != "" {
			f = from
		}
		if to != "" {
			t = to
		}
		if actor != nil {
			a = *actor
		}
		out = append(out, []any{tenant, c.id, action, f, t, a, name, note, at})
	}
	empName := c.emp.Name
	add("created", "", StDraft, c.emp.UserID, empName, "", c.created)
	if c.submitted != nil {
		add("submitted", StDraft, StSubmitted, c.emp.UserID, empName, "", *c.submitted)
	}
	last := StSubmitted
	if c.status == StWithdrawn {
		add("withdrawn", StSubmitted, StWithdrawn, c.emp.UserID, empName, "", c.created.Add(26*time.Hour))
		return out
	}
	if c.mgrAt != nil {
		add("manager_approved", StSubmitted, StManagerApproved, c.mgrUser, nz(c.mgrName, "Line manager"), "", *c.mgrAt)
		last = StManagerApproved
	} else if c.emp.MgrID == nil && c.submitted != nil && c.status != StSubmitted {
		add("manager_step_skipped", StSubmitted, StManagerApproved, nil, "System", "No line manager is assigned", c.submitted.Add(time.Minute))
		last = StManagerApproved
	}
	switch c.status {
	case StRejected:
		if c.mgrName != "" && c.mgrAt == nil {
			add("manager_rejected", StSubmitted, StRejected, c.mgrUser, c.mgrName, c.reason, *c.rejAt)
		} else {
			add("finance_rejected", last, StRejected, fin, finName, c.reason, *c.rejAt)
		}
	case StInfoRequested:
		add("finance_info_requested", last, StInfoRequested, fin, finName, c.infoMsg, c.submitted.Add(40*time.Hour))
	case StFinanceApproved, StPaid:
		add("finance_approved", last, StFinanceApproved, fin, finName, "", *c.finAt)
		if c.status == StPaid {
			add("paid", StFinanceApproved, StPaid, fin, finName, "Payout "+strings.TrimPrefix(c.payoutRef, "MOCK-"), *c.paidAt)
		}
	}
	return out
}

func nz(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

var _ = sql.ErrNoRows
