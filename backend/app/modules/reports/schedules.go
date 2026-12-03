package reports

import (
	"database/sql"
	"encoding/json"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// Schedules only store the definition of a recurring report and record each run; delivery by
// email is a job outside this module, so every recorded run has delivery "not_sent".

type scheduleBody struct {
	Name         string         `json:"name" validate:"omitempty,notblank,max=160"`
	ReportID     string         `json:"report_id" validate:"max=80"`
	DefinitionID string         `json:"definition_id" validate:"max=40"`
	Frequency    string         `json:"frequency" validate:"required,oneof=daily weekly monthly"`
	DayOfWeek    *int           `json:"day_of_week" validate:"omitempty,min=0,max=6"`
	DayOfMonth   *int           `json:"day_of_month" validate:"omitempty,min=1,max=28"`
	TimeOfDay    string         `json:"time_of_day" validate:"omitempty,len=5"`
	Time         string         `json:"time" validate:"omitempty,len=5"`
	Day          any            `json:"day"`
	Timezone     string         `json:"timezone" validate:"max=60"`
	Recipients   []string       `json:"recipients" validate:"max=20,dive,max=254"`
	Format       string         `json:"format" validate:"omitempty,oneof=csv xlsx"`
	Params       map[string]any `json:"params" validate:"max=20"`
	Active       *bool          `json:"active"`
}

type schedulePatch struct {
	Name       *string  `json:"name" validate:"omitempty,notblank,max=160"`
	Frequency  *string  `json:"frequency" validate:"omitempty,oneof=daily weekly monthly"`
	DayOfWeek  *int     `json:"day_of_week" validate:"omitempty,min=0,max=6"`
	DayOfMonth *int     `json:"day_of_month" validate:"omitempty,min=1,max=28"`
	TimeOfDay  *string  `json:"time_of_day" validate:"omitempty,len=5"`
	Timezone   *string  `json:"timezone" validate:"omitempty,max=60"`
	Recipients []string `json:"recipients" validate:"max=20,dive,max=254"`
	Format     *string  `json:"format" validate:"omitempty,oneof=csv xlsx"`
	Active     *bool    `json:"active"`
}

type scheduleRow struct {
	ID           uuid.UUID  `json:"id"`
	Name         string     `json:"name"`
	ReportID     string     `json:"report_id"`
	Frequency    string     `json:"frequency"`
	DayOfWeek    *int       `json:"day_of_week"`
	DayOfMonth   *int       `json:"day_of_month"`
	TimeOfDay    string     `json:"time_of_day"`
	Timezone     string     `json:"timezone"`
	Recipients   []string   `json:"recipients"`
	Format       string     `json:"format"`
	Params       any        `json:"params"`
	Active       bool       `json:"active"`
	NextRunAt    *time.Time `json:"next_run_at"`
	LastRunAt    *time.Time `json:"last_run_at"`
	LastStatus   *string    `json:"last_status"`
	CreatedAt    time.Time  `json:"created_at"`
	ReportName   string     `json:"report_name"`
	Day          any        `json:"day"`
	Time         string     `json:"time"`
	reportKey    sql.NullString
	definitionID uuid.NullUUID
	rawParams    []byte
}

const schedSelect = `SELECT s.id, s.name, s.report_key, s.definition_id, s.frequency, s.day_of_week, s.day_of_month, s.time_of_day, s.timezone, to_json(s.recipients), s.format, s.params, s.active, s.next_run_at, s.last_run_at, s.last_status, s.created_at,
	coalesce((SELECT d.name FROM report_definitions d WHERE d.tenant_id = s.tenant_id AND d.id = s.definition_id), '') FROM report_schedules s`

func scanSchedule(r interface{ Scan(...any) error }) (*scheduleRow, error) {
	var s scheduleRow
	var dow, dom sql.NullInt64
	var recipsJSON []byte
	var last sql.NullString
	var next, lastAt sql.NullTime
	if err := r.Scan(&s.ID, &s.Name, &s.reportKey, &s.definitionID, &s.Frequency, &dow, &dom, &s.TimeOfDay, &s.Timezone, &recipsJSON, &s.Format, &s.rawParams, &s.Active, &next, &lastAt, &last, &s.CreatedAt, &s.ReportName); err != nil {
		return nil, err
	}
	if dow.Valid {
		v := int(dow.Int64)
		s.DayOfWeek = &v
	}
	if dom.Valid {
		v := int(dom.Int64)
		s.DayOfMonth = &v
	}
	if next.Valid {
		s.NextRunAt = &next.Time
	}
	if lastAt.Valid {
		s.LastRunAt = &lastAt.Time
	}
	if last.Valid {
		s.LastStatus = &last.String
	}
	_ = json.Unmarshal(recipsJSON, &s.Recipients)
	if s.Recipients == nil {
		s.Recipients = []string{}
	}
	s.ReportID = s.reportKey.String
	if s.definitionID.Valid {
		s.ReportID = s.definitionID.UUID.String()
	}
	_ = json.Unmarshal(s.rawParams, &s.Params)
	if s.reportKey.Valid {
		if r, ok := lookup(s.reportKey.String); ok {
			s.ReportName = r.Title
		}
	}
	s.Time = s.TimeOfDay
	switch {
	case s.DayOfWeek != nil:
		s.Day = weekdayNames[*s.DayOfWeek]
	case s.DayOfMonth != nil:
		s.Day = *s.DayOfMonth
	}
	return &s, nil
}

// nextRun computes the next fire time strictly after from, in the schedule's time zone.
func nextRun(freq string, dow, dom *int, tod, tz string, from time.Time) (time.Time, error) {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.Time{}, core.ErrValidation(map[string]string{"timezone": "is not a known time zone"})
	}
	t, err := time.Parse("15:04", tod)
	if err != nil {
		return time.Time{}, core.ErrValidation(map[string]string{"time_of_day": "must be HH:MM"})
	}
	l := from.In(loc)
	at := func(d time.Time) time.Time {
		return time.Date(d.Year(), d.Month(), d.Day(), t.Hour(), t.Minute(), 0, 0, loc)
	}
	switch freq {
	case "daily":
		c := at(l)
		if !c.After(from) {
			c = at(l.AddDate(0, 0, 1))
		}
		return c.UTC(), nil
	case "weekly":
		if dow == nil {
			return time.Time{}, core.ErrValidation(map[string]string{"day_of_week": "is required for weekly schedules"})
		}
		c := at(l)
		for i := 0; i < 8; i++ {
			if int(c.Weekday()) == *dow && c.After(from) {
				return c.UTC(), nil
			}
			c = at(c.AddDate(0, 0, 1))
		}
	case "monthly":
		if dom == nil {
			return time.Time{}, core.ErrValidation(map[string]string{"day_of_month": "is required for monthly schedules"})
		}
		c := time.Date(l.Year(), l.Month(), *dom, t.Hour(), t.Minute(), 0, 0, loc)
		if !c.After(from) {
			c = time.Date(l.Year(), l.Month()+1, *dom, t.Hour(), t.Minute(), 0, 0, loc)
		}
		return c.UTC(), nil
	}
	return time.Time{}, core.ErrValidation(map[string]string{"frequency": "is invalid"})
}

func cleanRecipients(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, e := range in {
		a, err := mail.ParseAddress(strings.TrimSpace(e))
		if err != nil || a.Address != strings.TrimSpace(e) {
			return nil, core.ErrValidation(map[string]string{"recipients": "contains an invalid email address"})
		}
		l := strings.ToLower(a.Address)
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out, nil
}

func loadSchedule(ctx contractshttp.Context, id uuid.UUID) (*scheduleRow, error) {
	p := core.PrincipalFrom(ctx)
	s, err := scanSchedule(core.DBFor(ctx).QueryRowContext(ctx, schedSelect+` WHERE s.tenant_id = $1 AND s.id = $2 AND s.owner_user_id = $3`, p.TenantID, id, p.UserID))
	if err == sql.ErrNoRows {
		return nil, core.ErrNotFound("Schedule")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return s, nil
}

// SchedulesList handles GET /admin/reports/schedules (the caller's own schedules).
func SchedulesList(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	rows, err := core.DBFor(ctx).QueryContext(ctx, schedSelect+` WHERE s.tenant_id = $1 AND s.owner_user_id = $2 ORDER BY s.created_at DESC, s.id DESC LIMIT 100`, p.TenantID, p.UserID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []*scheduleRow{}
	for rows.Next() {
		s, err := scanSchedule(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, s)
	}
	return core.PageReply(ctx, out, core.PageInfo{Limit: len(out)})
}

// ScheduleGet handles GET /admin/reports/schedules/{id}.
func ScheduleGet(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	s, err := loadSchedule(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, s)
}

// ScheduleCreate handles POST /admin/reports/schedules.
func ScheduleCreate(ctx contractshttp.Context) contractshttp.Response {
	var req scheduleBody
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	rb := runBody{ReportID: req.ReportID, DefinitionID: req.DefinitionID}
	t, err := rb.target()
	if err != nil || t.Inline != nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"report_id": "give a report key or a saved report id"}))
	}
	raw, err := rawParams(req.Params)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pr, err := resolveTarget(ctx, db, p, p.TenantID, t, raw)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if req.TimeOfDay == "" {
		req.TimeOfDay = req.Time
	}
	if req.TimeOfDay == "" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"time": "is required (HH:MM)"}))
	}
	if err := applyDay(req.Frequency, req.Day, &req.DayOfWeek, &req.DayOfMonth); err != nil {
		return core.Fail(ctx, err)
	}
	if strings.TrimSpace(req.Name) == "" {
		req.Name = pr.name + " (" + req.Frequency + ")"
	}
	if req.Timezone == "" {
		req.Timezone = "UTC"
	}
	if req.Format == "" {
		req.Format = "csv"
	}
	recips, err := cleanRecipients(req.Recipients)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if req.Frequency != "weekly" {
		req.DayOfWeek = nil
	}
	if req.Frequency != "monthly" {
		req.DayOfMonth = nil
	}
	next, err := nextRun(req.Frequency, req.DayOfWeek, req.DayOfMonth, req.TimeOfDay, req.Timezone, nowFn())
	if err != nil {
		return core.Fail(ctx, err)
	}
	active := req.Active == nil || *req.Active
	pj, _ := json.Marshal(raw)
	var key *string
	if pr.defID == nil {
		key = &pr.key
	}
	id := core.NewID()
	_, err = db.ExecContext(ctx, `INSERT INTO report_schedules (id, tenant_id, owner_user_id, report_key, definition_id, name, frequency, day_of_week, day_of_month, time_of_day, timezone, recipients, format, params, active, next_run_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,ARRAY(SELECT jsonb_array_elements_text($12::jsonb)),$13,$14::jsonb,$15,$16)`,
		id, p.TenantID, p.UserID, key, pr.defID, strings.TrimSpace(req.Name), req.Frequency, req.DayOfWeek, req.DayOfMonth, req.TimeOfDay, req.Timezone, jsonStrings(recips), req.Format, string(pj), active, next)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "reports.schedule.create", ObjectType: "report_schedule", ObjectID: id.String(), Sensitive: pr.sensitive,
		After: map[string]any{"name": req.Name, "report": pr.key, "frequency": req.Frequency, "recipients": len(recips)}})
	s, err := loadSchedule(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, s)
}

// SchedulePatch handles PATCH /admin/reports/schedules/{id}.
func SchedulePatch(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req schedulePatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	cur, err := loadSchedule(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if req.Name != nil {
		cur.Name = strings.TrimSpace(*req.Name)
	}
	if req.Frequency != nil {
		cur.Frequency = *req.Frequency
	}
	if req.DayOfWeek != nil {
		cur.DayOfWeek = req.DayOfWeek
	}
	if req.DayOfMonth != nil {
		cur.DayOfMonth = req.DayOfMonth
	}
	if req.TimeOfDay != nil {
		cur.TimeOfDay = *req.TimeOfDay
	}
	if req.Timezone != nil {
		cur.Timezone = *req.Timezone
	}
	if req.Format != nil {
		cur.Format = *req.Format
	}
	if req.Active != nil {
		cur.Active = *req.Active
	}
	if req.Recipients != nil {
		r, err := cleanRecipients(req.Recipients)
		if err != nil {
			return core.Fail(ctx, err)
		}
		cur.Recipients = r
	}
	if cur.Frequency != "weekly" {
		cur.DayOfWeek = nil
	}
	if cur.Frequency != "monthly" {
		cur.DayOfMonth = nil
	}
	next, err := nextRun(cur.Frequency, cur.DayOfWeek, cur.DayOfMonth, cur.TimeOfDay, cur.Timezone, nowFn())
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	_, err = core.DBFor(ctx).ExecContext(ctx, `UPDATE report_schedules SET name=$3, frequency=$4, day_of_week=$5, day_of_month=$6, time_of_day=$7, timezone=$8, recipients=ARRAY(SELECT jsonb_array_elements_text($9::jsonb)), format=$10, active=$11, next_run_at=$12, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, p.TenantID, id, cur.Name, cur.Frequency, cur.DayOfWeek, cur.DayOfMonth, cur.TimeOfDay, cur.Timezone, jsonStrings(cur.Recipients), cur.Format, cur.Active, next)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "reports.schedule.update", ObjectType: "report_schedule", ObjectID: id.String(), After: map[string]any{"name": cur.Name, "active": cur.Active, "frequency": cur.Frequency}})
	s, err := loadSchedule(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, s)
}

// ScheduleDelete handles DELETE /admin/reports/schedules/{id}.
func ScheduleDelete(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	cur, err := loadSchedule(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	if _, err := core.DBFor(ctx).ExecContext(ctx, `DELETE FROM report_schedules WHERE tenant_id=$1 AND id=$2`, p.TenantID, id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "reports.schedule.delete", ObjectType: "report_schedule", ObjectID: id.String(), Before: map[string]any{"name": cur.Name}})
	return core.NoContent(ctx)
}

// ScheduleRunNow handles POST /admin/reports/schedules/{id}/run: executes the schedule once as
// the caller and records the run. Nothing is emailed.
func ScheduleRunNow(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	s, err := loadSchedule(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	t := target{Key: s.reportKey.String}
	if s.definitionID.Valid {
		u := s.definitionID.UUID
		t = target{DefinitionID: &u}
	}
	var raw map[string]string
	_ = json.Unmarshal(s.rawParams, &raw)
	pr, err := resolveTarget(ctx, db, p, p.TenantID, t, raw)
	if err != nil {
		return core.Fail(ctx, err)
	}
	rec, _, _, err := storeRun(ctx, db, p, p.TenantID, pr, s.Format, "schedule", &s.ID)
	if err != nil {
		return core.Fail(ctx, err)
	}
	next, _ := nextRun(s.Frequency, s.DayOfWeek, s.DayOfMonth, s.TimeOfDay, s.Timezone, nowFn())
	if _, err := db.ExecContext(ctx, `INSERT INTO report_schedule_runs (tenant_id, schedule_id, run_id, status, recipients) VALUES ($1,$2,$3,'recorded',ARRAY(SELECT jsonb_array_elements_text($4::jsonb)))`, p.TenantID, s.ID, rec.ID, jsonStrings(s.Recipients)); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := db.ExecContext(ctx, `UPDATE report_schedules SET last_run_at=now(), last_status='recorded', next_run_at=CASE WHEN active THEN $3::timestamptz END WHERE tenant_id=$1 AND id=$2`, p.TenantID, s.ID, next); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "reports.schedule.run", ObjectType: "report_schedule", ObjectID: s.ID.String(), Sensitive: pr.sensitive,
		After: map[string]any{"run_id": rec.ID.String(), "rows": rec.RowCount, "delivery": "not_sent"}})
	return core.Created(ctx, runView(rec, p.Name, nil))
}

// ScheduleRuns handles GET /admin/reports/schedules/{id}/runs.
func ScheduleRuns(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	if _, err := loadSchedule(ctx, id); err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT id, run_id, status, delivery, to_json(recipients), error, ran_at FROM report_schedule_runs WHERE tenant_id=$1 AND schedule_id=$2 ORDER BY ran_at DESC, id DESC LIMIT 100`, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var rid uuid.UUID
		var run uuid.NullUUID
		var st, del, e string
		var rec []byte
		var at time.Time
		if err := rows.Scan(&rid, &run, &st, &del, &rec, &e, &at); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		m := map[string]any{"id": rid, "status": st, "delivery": del, "recipients": jsonList(rec), "error": e, "ran_at": at, "run_id": nil}
		if run.Valid {
			m["run_id"] = run.UUID
		}
		out = append(out, m)
	}
	return core.PageReply(ctx, out, core.PageInfo{Limit: len(out)})
}

func jsonStrings(in []string) string {
	if in == nil {
		in = []string{}
	}
	b, _ := json.Marshal(in)
	return string(b)
}

func jsonList(b []byte) []string {
	out := []string{}
	_ = json.Unmarshal(b, &out)
	return out
}

var weekdayNames = []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}

// applyDay reads the loosely typed "day" field the web client sends: a weekday name or number for
// weekly schedules, a day of the month for monthly ones.
func applyDay(freq string, day any, dow, dom **int) error {
	if day == nil || day == "" {
		return nil
	}
	var n int
	switch t := day.(type) {
	case float64:
		n = int(t)
	case string:
		l := strings.ToLower(strings.TrimSpace(t))
		found := false
		for i, w := range weekdayNames {
			if l == w || len(l) >= 3 && strings.HasPrefix(w, l) {
				n, found = i, true
			}
		}
		if !found {
			v, err := strconv.Atoi(l)
			if err != nil {
				return core.ErrValidation(map[string]string{"day": "is invalid"})
			}
			n = v
		}
	default:
		return core.ErrValidation(map[string]string{"day": "is invalid"})
	}
	switch freq {
	case "weekly":
		if n < 0 || n > 6 {
			return core.ErrValidation(map[string]string{"day": "must be a weekday"})
		}
		*dow = &n
	case "monthly":
		if n < 1 || n > 28 {
			return core.ErrValidation(map[string]string{"day": "must be between 1 and 28"})
		}
		*dom = &n
	}
	return nil
}
