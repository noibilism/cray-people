package surveys

import (
	"sort"
	"strconv"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

type group struct {
	key  string
	id   *uuid.UUID
	name string
	n    int
}

// AdminResults handles GET /admin/surveys/{id}/results?by=department|entity&dept_level=n.
// Department groups are named by their full path ("Finance / Settlements"). dept_level=n rolls the groups up to the
// first n levels of the hierarchy (1 = top level departments), which also makes small cohorts big enough to show.
//
// Privacy rules enforced here, on every survey (anonymous or not):
//   - fewer than min_cohort responses in total: no figures at all, only the suppression flag;
//   - a breakdown group below min_cohort is suppressed (name only), and complementary suppression hides
//     the next smallest group when the hidden groups together would still be below min_cohort, so the
//     total minus the visible groups cannot reveal a small group;
//   - free text comments are shown only above the threshold, sorted alphabetically, never per group.
//
// The payload never contains respondent, employee or user identifiers.
func AdminResults(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Survey")
	if err != nil {
		return core.Fail(ctx, err)
	}
	by := ctx.Request().Query("by", "department")
	if by != "department" && by != "entity" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"by": "must be department or entity"}))
	}
	level := 0
	if v := ctx.Request().Query("dept_level"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 0 || n > core.MaxDepartmentDepth {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"dept_level": "must be 0 (full path) to 8"}))
		}
		level = n
	}
	s, err := loadSurvey(ctx, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if s.Status == "draft" {
		return core.Fail(ctx, core.ErrConflict("A draft survey has no results"))
	}
	qs, err := loadQuestions(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	base := map[string]any{
		"survey": s.json(), "responses": s.Responses, "invited": s.Invited, "response_rate": ResponseRate(s.Responses, s.Invited),
		"min_cohort": s.MinCohort, "by": by,
	}
	if s.Responses < s.MinCohort {
		base["suppressed"] = true
		base["message"] = "Results are hidden until enough people have responded to protect anonymity"
		base["questions"] = []any{}
		base["breakdown"] = []any{}
		base["enps"] = nil
		return core.OK(ctx, base)
	}
	base["suppressed"] = false

	db := core.DBFor(ctx)
	tenant := core.TenantID(ctx)

	// per question aggregates
	type agg struct {
		n        int
		sum      float64
		dist     map[int]int
		choice   map[string]int
		comments []string
	}
	aggs := map[uuid.UUID]*agg{}
	for _, q := range qs {
		aggs[q.ID] = &agg{dist: map[int]int{}, choice: map[string]int{}}
	}
	rows, err := db.QueryContext(ctx, `SELECT a.question_id, a.value_num, a.value_text FROM survey_answers a
		JOIN survey_responses r ON r.tenant_id=a.tenant_id AND r.id=a.response_id WHERE a.tenant_id=$1 AND r.survey_id=$2`, tenant, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	qkind := map[uuid.UUID]string{}
	for _, q := range qs {
		qkind[q.ID] = q.Kind
	}
	for rows.Next() {
		var qid uuid.UUID
		var num *int
		var txt *string
		if err := rows.Scan(&qid, &num, &txt); err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		a := aggs[qid]
		if a == nil {
			continue
		}
		switch qkind[qid] {
		case "scale", "enps":
			if num != nil {
				a.n++
				a.sum += float64(*num)
				a.dist[*num]++
			}
		case "choice":
			if txt != nil {
				a.n++
				a.choice[*txt]++
			}
		case "text":
			if txt != nil && *txt != "" {
				a.n++
				a.comments = append(a.comments, *txt)
			}
		}
	}
	rows.Close()

	var enpsScores []int
	questions := make([]map[string]any, 0, len(qs))
	for _, q := range qs {
		a := aggs[q.ID]
		m := questionJSON(q, true)
		m["responses"] = a.n
		switch q.Kind {
		case "scale", "enps":
			if a.n > 0 {
				m["average"] = Round2(a.sum / float64(a.n))
			} else {
				m["average"] = nil
			}
			dist := map[string]int{}
			for v := q.Min; v <= q.Max; v++ {
				dist[itoa(v)] = a.dist[v]
			}
			m["distribution"] = dist
			if q.Kind == "enps" && len(enpsScores) == 0 {
				for v, c := range a.dist {
					for i := 0; i < c; i++ {
						enpsScores = append(enpsScores, v)
					}
				}
			}
		case "choice":
			counts := map[string]int{}
			for _, o := range q.Options {
				counts[o] = a.choice[o]
			}
			m["counts"] = counts
		case "text":
			if a.n >= s.MinCohort {
				m["comments"] = SortedStrings(a.comments)
			} else {
				m["comments"] = []string{}
				m["comments_hidden"] = true
			}
		}
		questions = append(questions, m)
	}
	base["questions"] = questions
	if len(enpsScores) > 0 {
		e := ENPSFromScores(enpsScores)
		base["enps"] = e
	} else {
		base["enps"] = nil
	}

	// breakdown by cohort attribute
	col, join, nameCol := "r.department_id", "LEFT JOIN department_paths g ON g.tenant_id=r.tenant_id AND g.id=r.department_id", "g.path"
	if by == "department" && level > 0 {
		// roll each response's department up to its ancestor at the chosen level (or itself when it sits higher)
		col = "(dp.ids)[LEAST(" + strconv.Itoa(level) + ", dp.depth)]"
		join = `LEFT JOIN department_paths dp ON dp.tenant_id=r.tenant_id AND dp.id=r.department_id
			LEFT JOIN department_paths g ON g.tenant_id=r.tenant_id AND g.id=(dp.ids)[LEAST(` + strconv.Itoa(level) + `, dp.depth)]`
	}
	if by == "entity" {
		col, join, nameCol = "r.entity_id", "LEFT JOIN entities g ON g.tenant_id=r.tenant_id AND g.id=r.entity_id", "g.name"
	}
	// col, join and nameCol are fixed strings chosen above, never taken from input.
	grows, err := db.QueryContext(ctx, `SELECT `+col+`, coalesce(`+nameCol+`,'Unassigned'), q.id, count(a.value_num)::int, coalesce(sum(a.value_num),0)::float8, count(DISTINCT r.id)::int,
		count(*) FILTER (WHERE q.kind='enps' AND a.value_num >= 9)::int, count(*) FILTER (WHERE q.kind='enps' AND a.value_num BETWEEN 7 AND 8)::int, count(*) FILTER (WHERE q.kind='enps' AND a.value_num <= 6)::int
		FROM survey_responses r `+join+`
		JOIN survey_answers a ON a.tenant_id=r.tenant_id AND a.response_id=r.id
		JOIN survey_questions q ON q.tenant_id=a.tenant_id AND q.id=a.question_id AND q.kind IN ('scale','enps')
		WHERE r.tenant_id=$1 AND r.survey_id=$2 GROUP BY 1,2,3`, tenant, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	type gdata struct {
		group
		scores     map[uuid.UUID]float64
		sum        float64
		cnt        int
		p, pa, d   int
		respondent int
	}
	groups := map[string]*gdata{}
	for grows.Next() {
		var gid *uuid.UUID
		var name string
		var qid uuid.UUID
		var cnt, rcount, p, pa, d int
		var sum float64
		if err := grows.Scan(&gid, &name, &qid, &cnt, &sum, &rcount, &p, &pa, &d); err != nil {
			grows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		key := "none"
		if gid != nil {
			key = gid.String()
		}
		g := groups[key]
		if g == nil {
			g = &gdata{group: group{key: key, id: gid, name: name}, scores: map[uuid.UUID]float64{}}
			groups[key] = g
		}
		if cnt > 0 {
			g.scores[qid] = Round2(sum / float64(cnt))
			g.sum += sum
			g.cnt += cnt
		}
		if rcount > g.respondent {
			g.respondent = rcount
		}
		g.p += p
		g.pa += pa
		g.d += d
	}
	grows.Close()
	// Responses per group come from the responses table so that groups whose answers are all text still count.
	crow, err := db.QueryContext(ctx, `SELECT `+col+`, count(*)::int FROM survey_responses r `+join+` WHERE r.tenant_id=$1 AND r.survey_id=$2 GROUP BY 1`, tenant, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	counts := map[string]int{}
	for crow.Next() {
		var gid *uuid.UUID
		var n int
		if err := crow.Scan(&gid, &n); err != nil {
			crow.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		key := "none"
		if gid != nil {
			key = gid.String()
		}
		counts[key] = n
		if groups[key] == nil {
			groups[key] = &gdata{group: group{key: key, id: gid, name: "Unassigned"}, scores: map[uuid.UUID]float64{}}
		}
	}
	crow.Close()
	list := make([]*gdata, 0, len(groups))
	for k, g := range groups {
		g.n = counts[k]
		list = append(list, g)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].name != list[j].name {
			return list[i].name < list[j].name
		}
		return list[i].key < list[j].key
	})
	cs := make([]int, len(list))
	for i, g := range list {
		cs[i] = g.n
	}
	hide := SuppressGroups(cs, s.MinCohort)
	out := make([]map[string]any, 0, len(list))
	for i, g := range list {
		if hide[i] {
			// a suppressed group reveals nothing: not its size, not its scores
			out = append(out, map[string]any{"id": g.id, "name": g.name, "suppressed": true})
			continue
		}
		m := map[string]any{"id": g.id, "name": g.name, "suppressed": false, "responses": g.n}
		if g.cnt > 0 {
			m["average"] = Round2(g.sum / float64(g.cnt))
		} else {
			m["average"] = nil
		}
		qs2 := map[string]float64{}
		for qid, v := range g.scores {
			qs2[qid.String()] = v
		}
		m["scores"] = qs2
		if g.p+g.pa+g.d > 0 {
			m["enps"] = NewENPS(g.p, g.pa, g.d).Score
		} else {
			m["enps"] = nil
		}
		out = append(out, m)
	}
	base["breakdown"] = out
	return core.OK(ctx, base)
}

// AdminENPS handles GET /admin/surveys/enps: the eNPS of the last 8 surveys that asked an eNPS question,
// oldest first, so the UI can draw the trend. Surveys under the minimum cohort report no score.
func AdminENPS(ctx contractshttp.Context) contractshttp.Response {
	db := core.DBFor(ctx)
	rows, err := db.QueryContext(ctx, `SELECT * FROM (
		SELECT s.id, s.title, s.kind, s.min_cohort, coalesce(s.closed_at, s.launched_at) AS at, count(DISTINCT r.id)::int AS n,
		  count(*) FILTER (WHERE a.value_num >= 9)::int, count(*) FILTER (WHERE a.value_num BETWEEN 7 AND 8)::int, count(*) FILTER (WHERE a.value_num <= 6)::int
		FROM surveys s JOIN survey_questions q ON q.tenant_id=s.tenant_id AND q.survey_id=s.id AND q.kind='enps'
		JOIN survey_responses r ON r.tenant_id=s.tenant_id AND r.survey_id=s.id
		JOIN survey_answers a ON a.tenant_id=r.tenant_id AND a.response_id=r.id AND a.question_id=q.id
		WHERE s.tenant_id=$1 AND s.status IN ('live','closed')
		GROUP BY s.id ORDER BY coalesce(s.closed_at, s.launched_at) DESC, s.id DESC LIMIT 8) t ORDER BY at ASC, id ASC`, core.TenantID(ctx))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	trend := []map[string]any{}
	var latest any
	for rows.Next() {
		var id uuid.UUID
		var title, kind string
		var min, n, p, pa, d int
		var at any
		if err := rows.Scan(&id, &title, &kind, &min, &at, &n, &p, &pa, &d); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		m := map[string]any{"survey_id": id, "title": title, "kind": kind, "date": at, "responses": n}
		if n >= min {
			e := NewENPS(p, pa, d)
			m["score"], m["promoters"], m["passives"], m["detractors"] = e.Score, p, pa, d
			latest = e.Score
		} else {
			m["score"], m["suppressed"] = nil, true
		}
		trend = append(trend, m)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, map[string]any{"current": latest, "trend": trend})
}
