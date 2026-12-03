package recruitment

import (
	"context"
	"database/sql"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// TargetTimeToHireDays is the benchmark shown beside time to hire.
const TargetTimeToHireDays = 45

type funnelStage struct {
	Stage string `json:"stage"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type funnelOut struct {
	Stages           []funnelStage `json:"stages"`
	Applications     int           `json:"applications"`
	Days             int           `json:"days"`
	TimeToHireDays   *float64      `json:"time_to_hire_days"`
	TargetDays       int           `json:"target_days"`
	SlowestStage     *string       `json:"slowest_stage"`
	OfferAcceptance  *float64      `json:"offer_acceptance_pct"`
	ActiveCandidates int           `json:"active_candidates"`
	OffersOut        int           `json:"offers_out"`
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

// cumulativeFunnel turns "highest stage reached" counts into reached-or-beyond counts per stage.
// stages must be the non-rejected stages in pipeline order; byPos maps position to applications whose
// furthest stage had that position; total is every application in the window.
func cumulativeFunnel(stages []stage, byPos map[int]int, total int) []funnelStage {
	out := make([]funnelStage, len(stages))
	for i, s := range stages {
		n := 0
		if i == 0 {
			n = total
		} else {
			for pos, c := range byPos {
				if pos >= s.Position {
					n += c
				}
			}
		}
		out[i] = funnelStage{Stage: s.Key, Name: s.Name, Count: n}
	}
	return out
}

// AdminFunnel handles GET /admin/recruitment/funnel?vacancy=&days=.
func AdminFunnel(ctx contractshttp.Context) contractshttp.Response {
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	days := 90
	if s := ctx.Request().Query("days"); s != "" {
		n := 0
		for _, ch := range s {
			if ch < '0' || ch > '9' || n > 10000 {
				return core.Fail(ctx, core.ErrValidation(map[string]string{"days": "must be a number from 1 to 730"}))
			}
			n = n*10 + int(ch-'0')
		}
		if n < 1 || n > 730 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"days": "must be a number from 1 to 730"}))
		}
		days = n
	}
	var vac *uuid.UUID
	if s := ctx.Request().Query("vacancy"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"vacancy": "must be an id"}))
		}
		vac = &id
	}
	out, err := computeFunnel(ctx, dbFor(ctx), core.TenantID(ctx), scope, vac, days)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}

func computeFunnel(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope core.Scope, vac *uuid.UUID, days int) (*funnelOut, error) {
	ss, err := loadStages(ctx, db, tenant)
	if err != nil {
		return nil, err
	}
	var path []stage
	for _, s := range ss {
		if s.Active && s.Kind != KindRejected {
			path = append(path, s)
		}
	}
	since := time.Now().UTC().AddDate(0, 0, -days)
	q := &qb{}
	base := ` FROM applications a JOIN vacancies v ON v.tenant_id=a.tenant_id AND v.id=a.vacancy_id WHERE a.tenant_id=` + q.add(tenant) +
		` AND a.applied_at >= ` + q.add(since) + ` AND ` + q.vacancyScope(scope, "v.entity_id")
	if vac != nil {
		base += ` AND a.vacancy_id=` + q.add(*vac)
	}
	out := &funnelOut{Days: days, TargetDays: TargetTimeToHireDays}

	// furthest non rejected stage reached per application, as counts by stage position
	rows, err := db.QueryContext(ctx, `SELECT coalesce(r.maxpos, -1), count(*) FROM (SELECT a.id `+base+`) b
		LEFT JOIN (SELECT h.application_id, max(st.position) AS maxpos FROM application_stage_history h
			JOIN recruitment_stages st ON st.tenant_id=h.tenant_id AND st.key=h.to_stage AND st.kind <> 'rejected'
			WHERE h.tenant_id=$1 GROUP BY h.application_id) r ON r.application_id=b.id GROUP BY 1`, q.args...)
	if err != nil {
		return nil, err
	}
	byPos := map[int]int{}
	for rows.Next() {
		var pos, n int
		if err := rows.Scan(&pos, &n); err != nil {
			rows.Close()
			return nil, err
		}
		byPos[pos] += n
		out.Applications += n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out.Stages = cumulativeFunnel(path, byPos, out.Applications)

	// time to hire, active candidates
	var tth sql.NullFloat64
	if err := db.QueryRowContext(ctx, `SELECT avg(extract(epoch FROM (a.hired_at - a.applied_at))/86400)::float8 `+base+` AND a.hired_at IS NOT NULL`, q.args...).Scan(&tth); err != nil {
		return nil, err
	}
	if tth.Valid {
		v := round1(tth.Float64)
		out.TimeToHireDays = &v
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) `+base+` AND a.stage_key IN (SELECT key FROM recruitment_stages WHERE tenant_id=a.tenant_id AND kind IN ('initial','active','offer'))`, q.args...).Scan(&out.ActiveCandidates); err != nil {
		return nil, err
	}

	// offers: acceptance rate and outstanding
	oq := &qb{}
	obase := ` FROM offers o JOIN applications a ON a.tenant_id=o.tenant_id AND a.id=o.application_id JOIN vacancies v ON v.tenant_id=a.tenant_id AND v.id=a.vacancy_id
		WHERE o.tenant_id=` + oq.add(tenant) + ` AND o.created_at >= ` + oq.add(since) + ` AND ` + oq.vacancyScope(scope, "v.entity_id")
	if vac != nil {
		obase += ` AND a.vacancy_id=` + oq.add(*vac)
	}
	var accepted, closed int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE o.status='accepted'),
			count(*) FILTER (WHERE o.status IN ('accepted','declined') OR (o.status='sent' AND o.expires_at <= now()) OR o.status='expired'),
			count(*) FILTER (WHERE o.status='sent' AND o.expires_at > now()) `+obase, oq.args...).Scan(&accepted, &closed, &out.OffersOut); err != nil {
		return nil, err
	}
	if closed > 0 {
		v := round1(float64(accepted) / float64(closed) * 100)
		out.OfferAcceptance = &v
	}

	// slowest stage: longest average dwell among stages a candidate moved out of
	var slow sql.NullString
	err = db.QueryRowContext(ctx, `SELECT d.to_stage FROM (
			SELECT h.to_stage, h.created_at, lead(h.created_at) OVER (PARTITION BY h.application_id ORDER BY h.created_at, h.id) AS next_at
			FROM application_stage_history h WHERE h.tenant_id=$1 AND h.application_id IN (SELECT a.id `+base+`)) d
		JOIN recruitment_stages st ON st.tenant_id=$1 AND st.key=d.to_stage AND st.kind IN ('initial','active','offer')
		WHERE d.next_at IS NOT NULL GROUP BY d.to_stage ORDER BY avg(extract(epoch FROM (d.next_at - d.created_at))) DESC, d.to_stage LIMIT 1`, q.args...).Scan(&slow)
	if err != nil && err != sql.ErrNoRows {
		return nil, err
	}
	if slow.Valid {
		out.SlowestStage = &slow.String
	}
	return out, nil
}

type compareRow struct {
	ID             uuid.UUID `json:"id"`
	Name           string    `json:"name"`
	Stage          string    `json:"stage"`
	VacancyTitle   string    `json:"vacancy_title"`
	Score          *float64  `json:"score"`
	Recommendation *string   `json:"recommendation"`
	Scorecards     int       `json:"scorecards"`
	Ratings        []ratingF `json:"ratings"`
}

type ratingF struct {
	Criterion string  `json:"criterion"`
	Score     float64 `json:"score"`
}

// AdminCompare handles GET /admin/recruitment/compare?ids=a,b,c (2 to 4 applications).
func AdminCompare(ctx contractshttp.Context) contractshttp.Response {
	raw := strings.Split(ctx.Request().Query("ids"), ",")
	ids := []uuid.UUID{}
	seen := map[uuid.UUID]bool{}
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		id, err := uuid.Parse(s)
		if err != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"ids": "must be a comma separated list of ids"}))
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) < 2 || len(ids) > 4 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"ids": "choose between 2 and 4 candidates"}))
	}
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := dbFor(ctx)
	tenant := core.TenantID(ctx)
	q := &qb{}
	idStrs := make([]string, len(ids))
	for i, id := range ids {
		idStrs[i] = id.String()
	}
	rows, err := db.QueryContext(ctx, `SELECT `+appCols+appFrom+` WHERE a.tenant_id=`+q.add(tenant)+` AND a.id = ANY(`+q.add("{"+strings.Join(idStrs, ",")+"}")+`::uuid[]) AND `+q.vacancyScope(scope, "v.entity_id"), q.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	apps := map[uuid.UUID]applicationOut{}
	for rows.Next() {
		a, err := scanApplication(rows)
		if err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		apps[a.ID] = a
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if len(apps) != len(ids) {
		return core.Fail(ctx, core.ErrNotFound("Application"))
	}
	cards, err := loadScorecards(ctx, db, tenant, ids)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	out := make([]compareRow, 0, len(ids))
	for _, id := range ids {
		a := apps[id]
		row := compareRow{ID: id, Name: a.CandidateName, Stage: a.Stage, VacancyTitle: a.VacancyTitle, Score: a.Score, Ratings: []ratingF{}}
		sums := map[string]float64{}
		counts := map[string]int{}
		recSum := 0
		for _, c := range cards {
			if c.appID != id {
				continue
			}
			row.Scorecards++
			recSum += recommendations[c.Recommendation]
			for _, r := range c.Ratings {
				sums[r.Criterion] += float64(r.Score)
				counts[r.Criterion]++
			}
		}
		crit := make([]string, 0, len(sums))
		for k := range sums {
			crit = append(crit, k)
		}
		sort.Strings(crit)
		for _, k := range crit {
			row.Ratings = append(row.Ratings, ratingF{Criterion: k, Score: round1(sums[k] / float64(counts[k]))})
		}
		if row.Scorecards > 0 {
			avg := int(math.Round(float64(recSum) / float64(row.Scorecards)))
			for k, v := range recommendations {
				if v == avg {
					kk := k
					row.Recommendation = &kk
				}
			}
		}
		out = append(out, row)
	}
	return core.OK(ctx, out)
}
