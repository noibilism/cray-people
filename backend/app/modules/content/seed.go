package content

import (
	"context"
	"fmt"
	"hash/fnv"
	"math/rand"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

type seedEmployee struct {
	ID     uuid.UUID
	First  string
	Last   string
	Title  string
	Entity uuid.UUID
	Dept   *uuid.UUID
	UserID *uuid.UUID
}

func (e seedEmployee) name() string { return e.First + " " + e.Last }

func pgText(vals []string) string {
	var sb strings.Builder
	sb.WriteByte('{')
	for i, v := range vals {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteByte('"')
		sb.WriteString(strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v))
		sb.WriteByte('"')
	}
	sb.WriteByte('}')
	return sb.String()
}

func pgUUIDs(vals []uuid.UUID) string {
	s := make([]string, len(vals))
	for i, v := range vals {
		s[i] = v.String()
	}
	return pgText(s)
}

func pgTimes(vals []time.Time) string {
	s := make([]string, len(vals))
	for i, v := range vals {
		s[i] = v.UTC().Format(time.RFC3339)
	}
	return pgText(s)
}

func seedID(tenant uuid.UUID, kind, key string) uuid.UUID {
	return uuid.NewMD5(tenant, []byte(kind+":"+key))
}

type newsSeed struct{ cat, title, summary string }

var seedCategories = []struct{ key, name string }{
	{"company", "Company news"}, {"hr", "HR and people"}, {"it", "IT and security"}, {"benefits", "Benefits and wellbeing"},
	{"events", "Events"}, {"community", "Community and CSR"}, {"product", "Product and engineering"},
}

var seedNews = []newsSeed{
	{"company", "Welcome to Happy People", "Your new home for HR, time off, payslips and company news."},
	{"company", "Annual all-hands next month", "Save the date and send your questions in advance."},
	{"company", "We crossed 250 colleagues across six entities", "A milestone for the group and a thank you to every team."},
	{"company", "Q3 results: strongest quarter on record", "Revenue, retention and customer scores all improved."},
	{"hr", "New hybrid working guidelines", "Two anchor days a week in the office, flexibility around them."},
	{"hr", "Open enrolment for the learning budget", "Every employee can claim a yearly learning allowance."},
	{"hr", "Performance cycle opens on Monday", "What managers and employees need to prepare."},
	{"hr", "Meet the new People Operations team", "Introducing the colleagues who now support your HR questions."},
	{"hr", "Parental leave policy gets more generous", "Longer paid leave for all parents, effective next month."},
	{"hr", "How to read your payslip", "A short guide to earnings, deductions and employer contributions."},
	{"it", "Rolling out hardware keys to all engineers", "Phishing resistant sign in is coming to every team."},
	{"it", "Reminder: report lost devices within 24 hours", "How to flag a lost or stolen laptop or phone."},
	{"it", "Scheduled maintenance this Saturday", "The HR platform will be read only between 22:00 and 23:00."},
	{"it", "Phishing simulation results", "Click rates fell by half; here is what we learned."},
	{"benefits", "Health insurance renewal for the new year", "Your cover continues with a wider hospital network."},
	{"benefits", "Pension contributions explained", "Employer and employee contributions by country."},
	{"benefits", "Wellness week: schedule and sign up", "Yoga, mental health talks and free health checks."},
	{"benefits", "Employee assistance programme now 24/7", "Confidential counselling for you and your family."},
	{"events", "Year-end party: save the date", "Vote in the feed poll for the venue."},
	{"events", "Lagos team offsite photos", "Highlights from two days of planning and play."},
	{"events", "Nairobi tech meetup recap", "Talks and slides from this month's community meetup."},
	{"events", "Women in Tech breakfast", "Join us for a morning of mentorship and networking."},
	{"community", "Back to school drive", "We donated 400 school kits to partner schools."},
	{"community", "Volunteer day sign up", "Pick a cause and spend a paid day giving back."},
	{"community", "Tree planting results", "Colleagues planted 1,200 trees this quarter."},
	{"product", "Release notes: faster onboarding", "New joiners now complete paperwork in half the time."},
	{"product", "Engineering handbook updated", "Review practices, incident response and on-call expectations."},
	{"product", "Roadmap preview for next year", "The big bets across product and platform."},
	{"company", "Customer story: scaling payroll across Africa", "How a regional retailer moved to one platform."},
	{"company", "Office move: Accra team relocates in January", "New address, parking and commuting options."},
}

var seedParagraphs = []string{
	"This update applies to everyone in scope and takes effect from the date shown above. If your role is affected, your manager will walk you through what changes in practice.",
	"We listened to feedback from the last engagement survey and the working groups that followed. The result is a simpler process with fewer steps and clearer ownership.",
	"If you have questions, post them in the feed or write to the People Operations team. We will collect common questions and publish answers in an FAQ next week.",
	"Please take a few minutes to read the details carefully. Where an action is needed from you, it will appear in your tasks list on the home page.",
	"Thank you to everyone who contributed ideas and time. Real progress comes from many small improvements made consistently across teams and countries.",
	"Teams in different countries may see small local differences because of regulation or payroll calendars. Those differences are noted wherever they apply.",
	"Leadership will share more at the next all-hands, including timelines, success measures and how we will report on progress in the coming months.",
	"Managers: please make time in your next one to ones to discuss this with your team and capture any concerns so we can address them early.",
}

type policySeed struct {
	title, cat, owner, kind string
	requires                bool
	versions                int
	status                  string
	entities                []int // indexes into the entity list; nil = everyone
}

var seedPolicies = []policySeed{
	{"Code of Conduct", "Ethics", "Legal", "policy", true, 2, "published", nil},
	{"Anti-Bribery and Corruption", "Ethics", "Legal", "policy", true, 1, "published", nil},
	{"Data Protection and Privacy", "Compliance", "Legal", "policy", true, 2, "published", nil},
	{"Information Security", "Security", "IT", "policy", true, 3, "published", nil},
	{"Acceptable Use of Devices", "Security", "IT", "policy", true, 1, "published", nil},
	{"Remote and Hybrid Working", "HR", "People Operations", "policy", true, 2, "published", nil},
	{"Leave and Time Off", "HR", "People Operations", "policy", true, 1, "published", nil},
	{"Expense and Travel", "Finance", "Finance", "policy", true, 1, "published", []int{0, 1}},
	{"Anti-Harassment and Dignity at Work", "HR", "People Operations", "policy", true, 1, "published", nil},
	{"Whistleblowing", "Ethics", "Legal", "policy", true, 2, "published", nil},
	{"Conflict of Interest", "Ethics", "Legal", "policy", true, 1, "published", nil},
	{"Gifts and Hospitality", "Ethics", "Legal", "policy", true, 1, "published", nil},
	{"Health and Safety", "Safety", "Facilities", "policy", true, 2, "published", []int{0}},
	{"Social Media", "Communications", "Marketing", "policy", true, 1, "published", nil},
	{"Procurement", "Finance", "Finance", "policy", false, 1, "published", nil},
	{"Equal Opportunity", "HR", "People Operations", "policy", false, 1, "published", nil},
	{"Disciplinary and Grievance (2019)", "HR", "People Operations", "policy", false, 1, "archived", nil},
	{"Device and Asset Return", "Security", "IT", "policy", false, 1, "published", nil},
	{"Business Continuity", "Operations", "Operations", "policy", false, 1, "draft", nil},
	{"Overtime and Working Hours", "HR", "People Operations", "policy", false, 1, "draft", nil},
	{"Employee Handbook", "HR", "People Operations", "document", false, 2, "published", nil},
	{"Benefits Guide", "Benefits", "People Operations", "document", false, 1, "published", nil},
	{"Expense Claim Checklist", "Finance", "Finance", "document", false, 1, "published", nil},
	{"Onboarding Checklist", "HR", "People Operations", "document", false, 1, "published", nil},
	{"Org Chart FAQ", "General", "People Operations", "document", false, 1, "published", nil},
}

var seedChangeNotes = []string{"Initial release", "Annual review", "Clarified scope and examples", "Aligned with new regulation"}

var seedFeedPosts = []string{
	"Great turnout at today's townhall. Thank you to everyone who joined and asked tough questions.",
	"Reminder: the supplier portal is down for maintenance tonight, so please submit invoices before 5pm.",
	"We just shipped the new onboarding flow. Huge effort by the product and design teams.",
	"Anyone up for a lunchtime walk around the block? Meet at reception at 1pm.",
	"The new coffee machine on the third floor is officially the best thing that happened this week.",
	"Congratulations to the finance team for closing the quarter two days early.",
	"Our Nairobi colleagues are hosting a tech meetup on Thursday. Come along, everyone is welcome.",
	"Please remember to book desks before you come in on anchor days.",
	"Proud of how the support team handled last week's incident. Calm, clear, and kind to customers.",
	"Photos from the offsite are in the shared album. Tag yourself.",
	"Quick tip: use the keyboard shortcut ? in the HR app to see all shortcuts.",
	"Welcome to all our new joiners this month. Say hello when you see them in the office.",
}

var seedKudos = []string{
	"Huge thanks to %s for staying late to help us close the audit on time.",
	"Shout out to %s for patiently walking me through the new expense flow.",
	"%s went above and beyond supporting our new joiners this week. Thank you!",
	"Thank you %s for the brilliant workshop on customer interviews.",
	"%s fixed our payroll export in record time. Legend.",
}

var seedQuestions = []string{
	"Does anyone know how to request a standing desk? Is it through IT or facilities?",
	"What is the process for carrying leave days over into next year?",
	"Can someone point me to the template for the quarterly business review?",
	"Is the shuttle to the Lekki office running over the holiday week?",
}

var seedComments = []string{
	"Thanks for sharing!", "Great news, well done everyone.", "Agreed, this was really helpful.", "Can we get a recording of this?",
	"Love this.", "Thank you, that clears it up.", "Count me in.", "Congratulations to the whole team.", "Good question, following this thread.",
	"This is exactly what we needed.", "Well deserved!", "Could you share the link again please?",
}

type seedPoll struct {
	body    string
	options []string
	closes  time.Duration
}

var seedPolls = []seedPoll{
	{"Where should we hold the year-end party?", []string{"Beachfront dinner", "Rooftop BBQ", "Virtual quiz night"}, 10 * 24 * time.Hour},
	{"Which working hours do you prefer for the festive week?", []string{"9 to 5", "8 to 4", "Flexible"}, 6 * 24 * time.Hour},
	{"Which training topic should we run next quarter?", []string{"Excel and data", "Public speaking", "Cyber hygiene", "Leadership basics"}, -2 * 24 * time.Hour},
}

func loadSeedEmployees(ctx context.Context, db core.DBTX, tenant uuid.UUID) ([]seedEmployee, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, first_name, last_name, job_title, entity_id, department_id, user_id FROM employees WHERE tenant_id=$1 AND status<>'terminated' ORDER BY employee_number`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []seedEmployee
	for rows.Next() {
		var e seedEmployee
		if err := rows.Scan(&e.ID, &e.First, &e.Last, &e.Title, &e.Entity, &e.Dept, &e.UserID); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Seed loads the intranet demo data: news with categories and audiences, policies with versions and
// acknowledgements (70 to 100 percent), a feed with polls, reactions and comments, and the holiday calendar.
// It is deterministic, set based and skipped when the tenant already has categories.
func (*Module) Seed(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	var existing int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM news_categories WHERE tenant_id=$1`, sc.TenantID).Scan(&existing); err != nil {
		return err
	}
	if existing > 0 {
		return nil
	}
	emps, err := loadSeedEmployees(ctx, db, sc.TenantID)
	if err != nil {
		return err
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte("content:" + sc.TenantSlug))
	rng := rand.New(rand.NewSource(int64(h.Sum64() & 0x7fffffffffffffff))) // #nosec G404 -- demo seed data only, never runs outside seeding (not security relevant)
	now := time.Now().UTC().Truncate(time.Hour)
	small := sc.TenantSlug != "cray"

	var entIDs, deptIDs []uuid.UUID
	if err := idsInto(ctx, db, &entIDs, `SELECT id FROM entities WHERE tenant_id=$1 ORDER BY code`, sc.TenantID); err != nil {
		return err
	}
	if err := idsInto(ctx, db, &deptIDs, `SELECT id FROM departments WHERE tenant_id=$1 AND parent_id IS NULL ORDER BY code LIMIT 4`, sc.TenantID); err != nil {
		return err
	}
	var author *uuid.UUID
	for _, email := range []string{"amina.okafor@cray.test", "admin@acme.test", "owner@cray.test"} {
		if id, ok := sc.Users[email]; ok {
			author = &id
			break
		}
	}

	newsIDs, newsAt, err := seedNewsPosts(ctx, db, sc, rng, now, author, entIDs, deptIDs, small)
	if err != nil {
		return fmt.Errorf("news: %w", err)
	}
	if err := seedPolicyLibrary(ctx, db, sc, rng, now, author, entIDs, emps, small); err != nil {
		return fmt.Errorf("policies: %w", err)
	}
	postIDs, postAt, err := seedFeedActivity(ctx, db, sc, rng, now, emps, small)
	if err != nil {
		return fmt.Errorf("feed: %w", err)
	}
	if err := seedSocial(ctx, db, sc, rng, now, emps, newsIDs, newsAt, postIDs, postAt); err != nil {
		return fmt.Errorf("social: %w", err)
	}
	if err := seedCalendar(ctx, db, sc, now); err != nil {
		return fmt.Errorf("calendar: %w", err)
	}
	return nil
}

func idsInto(ctx context.Context, db core.DBTX, dst *[]uuid.UUID, q string, args ...any) error {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return err
		}
		*dst = append(*dst, id)
	}
	return rows.Err()
}

func seedNewsPosts(ctx context.Context, db core.DBTX, sc core.SeedCtx, rng *rand.Rand, now time.Time, author *uuid.UUID, ents, depts []uuid.UUID, small bool) ([]uuid.UUID, []time.Time, error) {
	catID := map[string]uuid.UUID{}
	for i, c := range seedCategories {
		id := seedID(sc.TenantID, "newscat", c.key)
		catID[c.key] = id
		if _, err := db.ExecContext(ctx, `INSERT INTO news_categories (id, tenant_id, key, name, position) VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, id, sc.TenantID, c.key, c.name, i); err != nil {
			return nil, nil, err
		}
	}
	count := len(seedNews)
	if small {
		count = 5
	}
	var ids []uuid.UUID
	var at []time.Time
	for i := 0; i < count; i++ {
		n := seedNews[i]
		id := seedID(sc.TenantID, "news", n.title)
		status, pinned := "published", i == 1 || i == 4
		if i == count-1 && !small {
			status = "draft"
		}
		if i == count-2 && !small {
			status = "archived"
		}
		published := now.Add(-time.Duration(i*92+rng.Intn(60)) * time.Hour)
		var body strings.Builder
		body.WriteString(n.summary + "\n\n")
		for _, p := range rng.Perm(len(seedParagraphs))[:3+rng.Intn(3)] {
			body.WriteString(seedParagraphs[p] + "\n\n")
		}
		var pub any
		if status != "draft" {
			pub = published
		}
		res, err := db.ExecContext(ctx, `INSERT INTO news_posts (id, tenant_id, title, summary, body, status, pinned, author_id, category_id, read_minutes, published_at, created_at, updated_at)
			SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::timestamptz,$12,$12 WHERE NOT EXISTS (SELECT 1 FROM news_posts WHERE tenant_id=$2 AND title=$3)`,
			id, sc.TenantID, n.title, n.summary, strings.TrimSpace(body.String()), status, pinned, author, catID[n.cat], readMinutes(body.String()), pub, published.Add(-2*time.Hour))
		if err != nil {
			return nil, nil, err
		}
		if k, _ := res.RowsAffected(); k == 0 || status != "published" {
			continue
		}
		ids = append(ids, id)
		at = append(at, published)
		// a few posts are addressed to one entity or department only
		switch {
		case !small && (i == 5 || i == 11 || i == 17) && len(ents) > 0:
			if _, err := db.ExecContext(ctx, `INSERT INTO news_audience (tenant_id, post_id, entity_id) VALUES ($1,$2,$3)`, sc.TenantID, id, ents[(i/6)%len(ents)]); err != nil {
				return nil, nil, err
			}
		case !small && i == 9 && len(depts) > 0:
			if _, err := db.ExecContext(ctx, `INSERT INTO news_audience (tenant_id, post_id, department_id) VALUES ($1,$2,$3)`, sc.TenantID, id, depts[0]); err != nil {
				return nil, nil, err
			}
		}
	}
	return ids, at, nil
}

func seedPolicyLibrary(ctx context.Context, db core.DBTX, sc core.SeedCtx, rng *rand.Rand, now time.Time, author *uuid.UUID, ents []uuid.UUID, emps []seedEmployee, small bool) error {
	list := seedPolicies
	if small {
		list = []policySeed{seedPolicies[0], seedPolicies[2], seedPolicies[20]}
	}
	var ackIDs []uuid.UUID
	var ackPct []int32
	var ackVer []int32
	var ackPub []time.Time
	var v1IDs []uuid.UUID
	var v1Pub []time.Time
	var requiredFirst []uuid.UUID
	for i, p := range list {
		id := seedID(sc.TenantID, "policy", p.title)
		cur := p.versions
		status := p.status
		if status == "draft" {
			cur = 0
		}
		publishedAt := now.Add(-time.Duration(30+i*9) * 24 * time.Hour)
		latestPub := publishedAt
		if p.versions > 1 {
			latestPub = now.Add(-time.Duration(5+i*3) * 24 * time.Hour)
		}
		due := 14
		if i%3 == 0 {
			due = 30
		}
		var pubAt any
		if status != "draft" {
			pubAt = latestPub
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO policies (id, tenant_id, kind, title, category, owner, status, requires_acknowledgement, ack_due_days, current_version, review_date, created_by, created_at, updated_at, published_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::date,$12,$13,$14,$15::timestamptz)`,
			id, sc.TenantID, p.kind, p.title, p.cat, p.owner, status, p.requires, due, cur, now.AddDate(0, 6+i%6, 0).Format("2006-01-02"), author, publishedAt.Add(-24*time.Hour), latestPub, pubAt); err != nil {
			return err
		}
		for v := 1; v <= p.versions; v++ {
			vs := "superseded"
			vAt := publishedAt.Add(time.Duration(v-1) * (latestPub.Sub(publishedAt)) / time.Duration(max(1, p.versions-1)))
			if v == p.versions {
				vs = "published"
				vAt = latestPub
			}
			var vPub any
			if status == "draft" {
				vs = "draft"
			} else {
				vPub = vAt
			}
			body := fmt.Sprintf("# %s\n\nVersion %d. Owner: %s.\n\n%s\n\n%s\n\n%s", p.title, v, p.owner,
				seedParagraphs[(i+v)%len(seedParagraphs)], seedParagraphs[(i+v+3)%len(seedParagraphs)], seedParagraphs[(i+v+5)%len(seedParagraphs)])
			if _, err := db.ExecContext(ctx, `INSERT INTO policy_versions (tenant_id, policy_id, version, status, body, change_note, created_by, created_at, published_at, published_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::timestamptz,$10)`, sc.TenantID, id, v, vs, body, seedChangeNotes[min(v-1, len(seedChangeNotes)-1)], author, vAt.Add(-time.Hour), vPub, func() any {
				if vPub == nil {
					return nil
				}
				return author
			}()); err != nil {
				return err
			}
			if vs == "superseded" && p.requires {
				v1IDs, v1Pub = append(v1IDs, id), append(v1Pub, vAt)
				ackVer = append(ackVer, int32(v))
			}
		}
		if len(p.entities) > 0 {
			for _, ix := range p.entities {
				if ix < len(ents) {
					if _, err := db.ExecContext(ctx, `INSERT INTO policy_audience (tenant_id, policy_id, entity_id) VALUES ($1,$2,$3)`, sc.TenantID, id, ents[ix]); err != nil {
						return err
					}
				}
			}
		}
		if status == "published" && p.requires {
			ackIDs = append(ackIDs, id)
			ackPct = append(ackPct, int32(72+(i*7)%29))
			ackPub = append(ackPub, latestPub)
			if len(requiredFirst) < 3 {
				requiredFirst = append(requiredFirst, id)
			}
		}
	}
	// acknowledgements of the current versions, 70 to 100 percent of each audience
	if len(ackIDs) > 0 {
		if _, err := db.ExecContext(ctx, `WITH t AS (SELECT * FROM unnest($2::uuid[], $3::int[], $4::timestamptz[]) AS x(pid, pct, pub)),
			aud AS (SELECT p.id pid, p.current_version ver, t.pct, t.pub, e.id eid,
				row_number() OVER (PARTITION BY p.id ORDER BY md5(e.id::text || p.id::text)) rn, count(*) OVER (PARTITION BY p.id) cnt
				FROM policies p JOIN t ON t.pid=p.id JOIN employees e ON e.tenant_id=p.tenant_id AND e.status<>'terminated'
				AND `+audCond+` WHERE p.tenant_id=$1)
			INSERT INTO policy_acknowledgements (tenant_id, policy_id, version, employee_id, acknowledged_at)
			SELECT $1::uuid, pid, ver, eid, LEAST(now(), pub + (abs(hashtext(eid::text || pid::text)) % 4320) * interval '1 minute' + interval '1 hour') FROM aud WHERE rn <= ceil(cnt * pct / 100.0)`,
			sc.TenantID, pgUUIDs(ackIDs), pgInts(ackPct), pgTimes(ackPub)); err != nil {
			return err
		}
	}
	// older versions were acknowledged by most people at the time
	for i, id := range v1IDs {
		if _, err := db.ExecContext(ctx, `INSERT INTO policy_acknowledgements (tenant_id, policy_id, version, employee_id, acknowledged_at)
			SELECT p.tenant_id, p.id, $3, e.id, $4::timestamptz + (abs(hashtext(e.id::text)) % 4320) * interval '1 minute'
			FROM policies p JOIN employees e ON e.tenant_id=p.tenant_id AND e.status<>'terminated' AND `+audCond+`
			WHERE p.tenant_id=$1 AND p.id=$2 AND abs(hashtext(e.id::text || p.id::text)) % 100 < 88`, sc.TenantID, id, ackVer[i], v1Pub[i]); err != nil {
			return err
		}
	}
	// the demo employee always has something waiting to be signed
	for _, e := range emps {
		if e.UserID != nil && sc.Users["tunde.bello@cray.test"] == *e.UserID {
			if _, err := db.ExecContext(ctx, `DELETE FROM policy_acknowledgements WHERE tenant_id=$1 AND employee_id=$2 AND policy_id = ANY($3::uuid[])`, sc.TenantID, e.ID, pgUUIDs(requiredFirst[:min(2, len(requiredFirst))])); err != nil {
				return err
			}
		}
	}
	return nil
}

func pgInts(v []int32) string {
	s := make([]string, len(v))
	for i, n := range v {
		s[i] = fmt.Sprint(n)
	}
	return "{" + strings.Join(s, ",") + "}"
}

func seedFeedActivity(ctx context.Context, db core.DBTX, sc core.SeedCtx, rng *rand.Rand, now time.Time, emps []seedEmployee, small bool) ([]uuid.UUID, []time.Time, error) {
	if len(emps) < 3 {
		return nil, nil, nil
	}
	total := 45
	if small {
		total = 6
	}
	var ids []uuid.UUID
	var at []time.Time
	pollsLeft := len(seedPolls)
	if small {
		pollsLeft = 1
	}
	pollIx := 0
	for i := 0; i < total; i++ {
		author := emps[rng.Intn(len(emps))]
		id := seedID(sc.TenantID, "feed", fmt.Sprint(i))
		created := now.Add(-time.Duration(i*13+rng.Intn(12)) * time.Hour)
		kind, body := "post", seedFeedPosts[rng.Intn(len(seedFeedPosts))]
		var to *uuid.UUID
		var closes any
		switch {
		case i%9 == 4 && pollsLeft > 0:
			kind, body = "poll", seedPolls[pollIx].body
			closes = created.Add(seedPolls[pollIx].closes + time.Duration(i*13)*time.Hour)
			if seedPolls[pollIx].closes < 0 {
				closes = now.Add(seedPolls[pollIx].closes)
			}
		case i%4 == 1:
			t := emps[rng.Intn(len(emps))]
			if t.ID != author.ID {
				kind, body, to = "kudos", fmt.Sprintf(seedKudos[rng.Intn(len(seedKudos))], t.name()), &t.ID
			}
		case i%7 == 3:
			kind, body = "question", seedQuestions[rng.Intn(len(seedQuestions))]
		}
		status := "published"
		if i == total-1 {
			status = "removed"
		}
		var removedAt any
		if status == "removed" {
			removedAt = created.Add(time.Hour)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO feed_posts (id, tenant_id, author_employee_id, kind, body, to_employee_id, poll_closes_at, pinned, status, removed_at, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7::timestamptz,$8,$9,$10::timestamptz,$11)`, id, sc.TenantID, author.ID, kind, body, to, closes, i == 17, status, removedAt, created); err != nil {
			return nil, nil, err
		}
		if kind == "poll" {
			for pos, label := range seedPolls[pollIx].options {
				if _, err := db.ExecContext(ctx, `INSERT INTO feed_poll_options (tenant_id, post_id, label, position) VALUES ($1,$2,$3,$4)`, sc.TenantID, id, label, pos); err != nil {
					return nil, nil, err
				}
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO feed_poll_votes (tenant_id, post_id, option_id, employee_id)
				SELECT $1::uuid, $2::uuid, o.id, e.id FROM employees e JOIN LATERAL (SELECT id FROM feed_poll_options WHERE tenant_id=$1 AND post_id=$2 ORDER BY position OFFSET (abs(hashtext(e.id::text)) % $3::int) LIMIT 1) o ON true
				WHERE e.tenant_id=$1 AND e.status<>'terminated' AND abs(hashtext(e.id::text || $2::uuid::text)) % 100 < 45`, sc.TenantID, id, len(seedPolls[pollIx].options)); err != nil {
				return nil, nil, err
			}
			pollIx++
			pollsLeft--
		}
		if status == "published" {
			ids, at = append(ids, id), append(at, created)
		}
	}
	// moderation demo: two open reports and one dismissed
	var reported []uuid.UUID
	if len(ids) >= 3 {
		reported = ids[1:4]
		for k, pid := range reported {
			st, resolved := "open", any(nil)
			if k == 2 {
				st, resolved = "dismissed", now.Add(-time.Hour)
			}
			reporter := emps[(k*7+3)%len(emps)]
			if _, err := db.ExecContext(ctx, `INSERT INTO feed_reports (tenant_id, target_type, target_id, reporter_employee_id, reason, status, resolved_at)
				VALUES ($1,'post',$2,$3,$4,$5,$6::timestamptz)`, sc.TenantID, pid, reporter.ID, []string{"Off topic", "Possibly inappropriate", "Spam"}[k], st, resolved); err != nil {
				return nil, nil, err
			}
		}
	}
	return ids, at, nil
}

// seedSocial adds reactions and comments to news and feed posts with set based SQL.
func seedSocial(ctx context.Context, db core.DBTX, sc core.SeedCtx, rng *rand.Rand, now time.Time, emps []seedEmployee, newsIDs []uuid.UUID, newsAt []time.Time, postIDs []uuid.UUID, postAt []time.Time) error {
	if len(emps) == 0 {
		return nil
	}
	type tgt struct {
		typ string
		id  uuid.UUID
		at  time.Time
	}
	var targets []tgt
	for i, id := range newsIDs {
		targets = append(targets, tgt{"news", id, newsAt[i]})
	}
	for i, id := range postIDs {
		targets = append(targets, tgt{"post", id, postAt[i]})
	}
	var rt, rid []string
	var rdens []int32
	var ct, cid, cauthor, cbody []string
	var cat []time.Time
	for _, t := range targets {
		rt, rid, rdens = append(rt, t.typ), append(rid, t.id.String()), append(rdens, int32(3+rng.Intn(35))) // #nosec G115 -- demo seed data only, never runs outside seeding (bounded index arithmetic)
		if rng.Intn(100) < 65 {
			for k := 0; k < 1+rng.Intn(5); k++ {
				span := int(now.Sub(t.at).Minutes())
				at := t.at.Add(time.Duration(5+rng.Intn(max(span, 6))) * time.Minute)
				if at.After(now) {
					at = now
				}
				ct, cid = append(ct, t.typ), append(cid, t.id.String())
				cauthor = append(cauthor, emps[rng.Intn(len(emps))].ID.String())
				cbody, cat = append(cbody, seedComments[rng.Intn(len(seedComments))]), append(cat, at)
			}
		}
	}
	if len(rt) > 0 {
		if _, err := db.ExecContext(ctx, `INSERT INTO feed_reactions (tenant_id, target_type, target_id, employee_id, kind)
			SELECT $1::uuid, t.typ, t.id, e.id, (ARRAY['like','celebrate','love','insightful'])[1 + abs(hashtext(e.id::text)) % 4]
			FROM unnest($2::text[], $3::uuid[], $4::int[]) AS t(typ, id, dens)
			JOIN employees e ON e.tenant_id=$1 AND e.status<>'terminated' AND abs(hashtext(e.id::text || t.id::text)) % 100 < t.dens
			ON CONFLICT DO NOTHING`, sc.TenantID, pgText(rt), pgText(rid), pgInts(rdens)); err != nil {
			return err
		}
	}
	if len(ct) > 0 {
		if _, err := db.ExecContext(ctx, `INSERT INTO feed_comments (tenant_id, target_type, target_id, author_employee_id, body, created_at)
			SELECT $1::uuid, typ, id, author, body, at FROM unnest($2::text[], $3::uuid[], $4::uuid[], $5::text[], $6::timestamptz[]) AS c(typ, id, author, body, at)`,
			sc.TenantID, pgText(ct), pgText(cid), pgText(cauthor), pgText(cbody), pgTimes(cat)); err != nil {
			return err
		}
	}
	return nil
}

func seedCalendar(ctx context.Context, db core.DBTX, sc core.SeedCtx, now time.Time) error {
	type ev struct {
		kind, title, md, country string
	}
	evs := []ev{
		{"holiday", "New Year's Day", "01-01", "NG"}, {"holiday", "Workers' Day", "05-01", "NG"}, {"holiday", "Democracy Day", "06-12", "NG"},
		{"holiday", "Independence Day", "10-01", "NG"}, {"holiday", "Christmas Day", "12-25", "NG"}, {"holiday", "Boxing Day", "12-26", "NG"},
		{"holiday", "New Year's Day", "01-01", "KE"}, {"holiday", "Labour Day", "05-01", "KE"}, {"holiday", "Madaraka Day", "06-01", "KE"},
		{"holiday", "Mashujaa Day", "10-20", "KE"}, {"holiday", "Jamhuri Day", "12-12", "KE"}, {"holiday", "Christmas Day", "12-25", "KE"},
		{"holiday", "New Year's Day", "01-01", "GH"}, {"holiday", "Independence Day", "03-06", "GH"}, {"holiday", "Farmers' Day", "12-04", "GH"}, {"holiday", "Christmas Day", "12-25", "GH"},
		{"holiday", "New Year's Day", "01-01", "CA"}, {"holiday", "Canada Day", "07-01", "CA"}, {"holiday", "Remembrance Day", "11-11", "CA"}, {"holiday", "Christmas Day", "12-25", "CA"},
		{"event", "Annual all-hands", "12-10", ""}, {"event", "Year-end party", "12-18", ""}, {"event", "Wellness week", "03-16", ""}, {"event", "Quarterly business review", "03-30", ""},
	}
	var kinds, titles, dates, countries []string
	for _, y := range []int{now.Year(), now.Year() + 1} {
		for _, e := range evs {
			kinds, titles, dates = append(kinds, e.kind), append(titles, e.title), append(dates, fmt.Sprintf("%d-%s", y, e.md))
			countries = append(countries, e.country)
		}
	}
	_, err := db.ExecContext(ctx, `INSERT INTO calendar_events (tenant_id, kind, title, event_date, country)
		SELECT $1::uuid, k, t, d::date, NULLIF(c,'') FROM unnest($2::text[], $3::text[], $4::text[], $5::text[]) AS x(k,t,d,c) ON CONFLICT DO NOTHING`,
		sc.TenantID, pgText(kinds), pgText(titles), pgText(dates), pgText(countries))
	return err
}
