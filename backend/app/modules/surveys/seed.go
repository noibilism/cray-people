package surveys

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

type seedSurvey struct {
	title, kind string
	anonymous   bool
	launched    string
	closed      string // empty: live
	rate        int    // target response rate, percent
	mean        float64
	questions   []seedQ
}

type seedQ struct {
	kind, prompt, category string
}

var engagementQs = []seedQ{
	{"scale", "I understand how my work contributes to the company's goals.", "Purpose"},
	{"scale", "My manager gives me useful feedback and support.", "Manager"},
	{"scale", "I have opportunities to learn and grow here.", "Growth"},
	{"scale", "I feel recognised for the work I do.", "Recognition"},
	{"scale", "I can maintain a healthy balance between work and life.", "Wellbeing"},
	{"scale", "I trust the senior leadership team to lead us well.", "Leadership"},
	{"scale", "My pay and benefits are fair for my role.", "Reward"},
	{"scale", "People here treat each other with respect.", "Culture"},
	{"enps", "How likely are you to recommend working here to a friend?", "eNPS"},
	{"text", "What is one thing we should change to make this a better place to work?", "Comments"},
}

var pulseQs = []seedQ{
	{"scale", "How would you rate your workload this month?", "Wellbeing"},
	{"scale", "I have the tools and information I need to do my job.", "Enablement"},
	{"scale", "I feel connected to my team.", "Culture"},
	{"text", "Anything else you would like leadership to know?", "Comments"},
}

var enpsQs = []seedQ{
	{"enps", "How likely are you to recommend working here to a friend?", "eNPS"},
	{"text", "What is the main reason for your score?", "Comments"},
}

var seedSurveys = []seedSurvey{
	{"2025 Spring Engagement Survey", "engagement", true, "2025-03-03", "2025-03-21", 78, 3.6, engagementQs},
	{"Remote and Hybrid Working Pulse", "pulse", true, "2025-06-09", "2025-06-20", 64, 3.7, pulseQs},
	{"Q3 2025 eNPS", "enps", true, "2025-09-08", "2025-09-19", 71, 3.8, enpsQs},
	{"Post Review Cycle Pulse", "pulse", false, "2026-02-09", "2026-02-20", 58, 3.7, pulseQs},
	{"2026 Spring Engagement Survey", "engagement", true, "2026-03-02", "2026-03-20", 82, 3.9, engagementQs},
	{"Q3 2026 eNPS", "enps", true, "2026-09-07", "2026-09-18", 69, 4.0, enpsQs},
	{"December Pulse", "pulse", true, "2026-12-01", "", 40, 3.8, pulseQs},
}

var seedComments = []string{
	"More clarity on promotion criteria would help.", "Meetings could be shorter and more focused.", "I value the flexibility the team gives me.",
	"Tooling is slow and gets in the way.", "Great teamwork, would like more cross team projects.", "Workload spikes at month end are hard to manage.",
	"Recognition from leadership is rare.", "Onboarding for new joiners could be better organised.", "Happy here, the people make the difference.",
	"Please invest more in training budgets.", "Communication between departments needs work.", "I would like clearer goals each quarter.",
}

func h64(parts ...string) uint64 {
	h := fnv.New64a()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return h.Sum64()
}

// pickScore draws a deterministic 1..5 (or 0..10 for eNPS) from a bell shape around mean.
func pickScore(h uint64, lo, hi int, mean, sd float64) int {
	r := float64(h%100000) / 100000
	var w []float64
	var total float64
	for v := lo; v <= hi; v++ {
		x := math.Exp(-math.Pow(float64(v)-mean, 2) / (2 * sd * sd))
		w = append(w, x)
		total += x
	}
	acc := 0.0
	for i, x := range w {
		acc += x / total
		if r <= acc {
			return lo + i
		}
	}
	return hi
}

type seedEmp struct {
	id     uuid.UUID
	entity uuid.UUID
	dept   *uuid.UUID
	userID *uuid.UUID
}

// Seed loads six closed surveys with realistic response rates and one live pulse that the demo
// personas have not answered yet. Everything is deterministic (fixed dates, hashed choices) and runs
// as a few bulk inserts. A survey that already exists (by title) is skipped.
func (*Module) Seed(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	rows, err := db.QueryContext(ctx, `SELECT id, entity_id, department_id, user_id FROM employees WHERE tenant_id=$1 AND status IN ('active','on_leave','notice') ORDER BY employee_number, id`, sc.TenantID)
	if err != nil {
		return err
	}
	var emps []seedEmp
	for rows.Next() {
		var e seedEmp
		if err := rows.Scan(&e.id, &e.entity, &e.dept, &e.userID); err != nil {
			rows.Close()
			return err
		}
		emps = append(emps, e)
	}
	rows.Close()
	if len(emps) < MinCohort {
		return nil
	}
	demo := map[uuid.UUID]bool{}
	for _, u := range sc.Users {
		demo[u] = true
	}
	for si, s := range seedSurveys {
		var exists bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM surveys WHERE tenant_id=$1 AND title=$2)`, sc.TenantID, s.title).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		if err := seedOne(ctx, db, sc, si, s, emps, demo); err != nil {
			return fmt.Errorf("seed survey %q: %w", s.title, err)
		}
	}
	return nil
}

func seedOne(ctx context.Context, db core.DBTX, sc core.SeedCtx, si int, s seedSurvey, emps []seedEmp, demo map[uuid.UUID]bool) error {
	status, closed := "closed", s.closed
	if s.closed == "" {
		status, closed = "live", ""
	}
	var closesAt any
	if status == "live" {
		closesAt = "2026-12-18T17:00:00Z"
	}
	var sid uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO surveys (tenant_id, title, description, kind, status, anonymous, target_type, invited_count, launched_at, closes_at, closed_at)
		VALUES ($1,$2,$3,$4,$5,$6,'all',$7,$8::date,$9,NULLIF($10,'')::date) RETURNING id`,
		sc.TenantID, s.title, "Your answers help us improve how we work.", s.kind, status, s.anonymous, len(emps), s.launched, closesAt, closed).Scan(&sid); err != nil {
		return err
	}
	qids := make([]uuid.UUID, len(s.questions))
	for i, q := range s.questions {
		lo, hi := 1, 5
		switch q.kind {
		case "enps":
			lo, hi = 0, 10
		case "text":
			lo, hi = 0, 1
		}
		req := q.kind != "text"
		if err := db.QueryRowContext(ctx, `INSERT INTO survey_questions (tenant_id, survey_id, position, kind, prompt, required, scale_min, scale_max, category)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, sc.TenantID, sid, i+1, q.kind, q.prompt, req, lo, hi, q.category).Scan(&qids[i]); err != nil {
			return err
		}
	}

	launched, _ := time.Parse("2006-01-02", s.launched)
	span := 12
	var markers, rIDs []string
	var rDept, rEntity, rEmp, rDay []string
	var aResp, aQ, aNum, aText []string
	n := 0
	for _, e := range emps {
		if status == "live" && e.userID != nil && demo[*e.userID] {
			continue // demo personas have not answered the open pulse
		}
		if int(h64(sc.TenantSlug, s.title, e.id.String(), "in")%100) >= s.rate {
			continue
		}
		n++
		// response ids come from the position in the loop, never from the employee
		rid := uuid.NewSHA1(sid, []byte(fmt.Sprintf("response-%d", n)))
		markers = append(markers, sc.Crypto.BlindIndex(sc.TenantID, "surveys.participation."+sid.String(), e.id.String()))
		rIDs = append(rIDs, rid.String())
		rEntity = append(rEntity, e.entity.String())
		if e.dept != nil {
			rDept = append(rDept, e.dept.String())
		} else {
			rDept = append(rDept, "")
		}
		if s.anonymous {
			rEmp = append(rEmp, "")
		} else {
			rEmp = append(rEmp, e.id.String())
		}
		rDay = append(rDay, launched.AddDate(0, 0, int(h64(sid.String(), rid.String(), "day")%uint64(span))).Format("2006-01-02")) // #nosec G115 -- demo seed data only, never runs outside seeding (bounded index arithmetic)
		// department level bias so breakdowns differ
		bias := 0.0
		if e.dept != nil {
			bias = (float64(h64(e.dept.String(), "bias")%7) - 3) * 0.12
		}
		for qi, q := range s.questions {
			h := h64(sid.String(), rid.String(), q.prompt)
			aResp = append(aResp, rid.String())
			aQ = append(aQ, qids[qi].String())
			switch q.kind {
			case "scale":
				aNum = append(aNum, fmt.Sprint(pickScore(h, 1, 5, s.mean+bias, 0.85)))
				aText = append(aText, "")
			case "enps":
				aNum = append(aNum, fmt.Sprint(pickScore(h, 0, 10, (s.mean-3.6)*2.5+7+bias*3, 1.9)))
				aText = append(aText, "")
			default:
				if h%100 < 45 {
					aNum = append(aNum, "")
					aText = append(aText, seedComments[int(h/100)%len(seedComments)]) // #nosec G115 -- demo seed data only, never runs outside seeding (bounded index arithmetic)
				} else { // optional text not answered: drop the row
					aResp, aQ = aResp[:len(aResp)-1], aQ[:len(aQ)-1]
				}
			}
		}
	}
	if n == 0 {
		return nil
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO survey_participation (tenant_id, survey_id, marker) SELECT $1, $2, m FROM unnest($3::text[]) AS m`, sc.TenantID, sid, pgArray(markers)); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO survey_responses (tenant_id, id, survey_id, respondent_employee_id, entity_id, department_id, submitted_on)
		SELECT $1, t.id::uuid, $2, NULLIF(t.emp,'')::uuid, t.ent::uuid, NULLIF(t.dept,'')::uuid, t.day::date
		FROM unnest($3::text[], $4::text[], $5::text[], $6::text[], $7::text[]) AS t(id, emp, ent, dept, day)`,
		sc.TenantID, sid, pgArray(rIDs), pgArray(rEmp), pgArray(rEntity), pgArray(rDept), pgArray(rDay)); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO survey_answers (tenant_id, response_id, question_id, value_num, value_text)
		SELECT $1, t.r::uuid, t.q::uuid, NULLIF(t.n,'')::smallint, NULLIF(t.x,'')
		FROM unnest($2::text[], $3::text[], $4::text[], $5::text[]) AS t(r, q, n, x)`,
		sc.TenantID, pgArray(aResp), pgArray(aQ), pgArray(aNum), pgArray(aText)); err != nil {
		return err
	}
	_ = si
	return nil
}

// pgArray renders strings as a Postgres text array literal (quotes and backslashes escaped).
func pgArray(in []string) string {
	b, _ := json.Marshal(in)
	// a JSON array of strings is a valid Postgres array once brackets become braces; escapes are compatible
	s := string(b)
	return "{" + strings.TrimSuffix(strings.TrimPrefix(s, "["), "]") + "}"
}
