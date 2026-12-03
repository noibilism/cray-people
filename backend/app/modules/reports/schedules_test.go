package reports_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func TestSchedulesStoreRunAndRecord(t *testing.T) {
	fin := who(t, "cray", "ngozi.amadi")
	owner := who(t, "cray", "owner")

	// the web client sends day and time; recipients are de-duplicated and lower-cased
	c := send(t, "POST", fin, "/admin/reports/schedules", map[string]any{"report_id": "expense-summary", "frequency": "weekly", "day": "monday", "time": "07:30",
		"recipients": []string{"Ngozi.Amadi@cray.test", "ngozi.amadi@cray.test", "cfo@cray.test"}, "format": "xlsx"})
	require.Equal(t, 201, c.Status, string(c.Body))
	s := c.Data()
	id := s["id"].(string)
	require.Equal(t, []any{"ngozi.amadi@cray.test", "cfo@cray.test"}, s["recipients"])
	require.Equal(t, "monday", s["day"])
	require.Equal(t, "07:30", s["time"])
	require.Equal(t, "Expense summary", s["report_name"])
	next, err := time.Parse(time.RFC3339, s["next_run_at"].(string))
	require.NoError(t, err)
	require.True(t, next.After(time.Now()))
	require.Equal(t, time.Monday, next.Weekday())

	// monthly and daily variants
	m := send(t, "POST", fin, "/admin/reports/schedules", map[string]any{"report_id": "payroll-runs", "frequency": "monthly", "day": 5, "time": "06:00", "timezone": "Africa/Lagos", "name": "Monthly payroll pack"})
	require.Equal(t, 201, m.Status, string(m.Body))
	require.EqualValues(t, 5, m.Data()["day"])
	d := send(t, "POST", fin, "/admin/reports/schedules", map[string]any{"report_id": "expense-history", "frequency": "daily", "time_of_day": "23:59"})
	require.Equal(t, 201, d.Status, string(d.Body))

	list := get(t, fin, "/admin/reports/schedules")
	require.Equal(t, 200, list.Status)
	require.Contains(t, keys(list.List(), "id"), id)
	require.Equal(t, 200, get(t, fin, "/admin/reports/schedules/"+id).Status)

	// run now records the run, never emails
	run := send(t, "POST", fin, "/admin/reports/schedules/"+id+"/run", nil)
	require.Equal(t, 201, run.Status, string(run.Body))
	require.Equal(t, "schedule", run.Data()["source"])
	runs := get(t, fin, "/admin/reports/schedules/"+id+"/runs")
	require.Equal(t, 200, runs.Status)
	require.Len(t, runs.List(), 1)
	require.Equal(t, "recorded", obj(runs.List()[0])["status"])
	require.Equal(t, "not_sent", obj(runs.List()[0])["delivery"])
	require.Equal(t, run.Data()["id"], obj(runs.List()[0])["run_id"])
	after := get(t, fin, "/admin/reports/schedules/"+id).Data()
	require.Equal(t, "recorded", after["last_status"])
	require.NotNil(t, after["last_run_at"])
	require.Equal(t, 200, get(t, fin, "/admin/reports/runs/"+run.Data()["id"].(string)).Status)

	// update and pause
	p := send(t, "PATCH", fin, "/admin/reports/schedules/"+id, map[string]any{"frequency": "monthly", "day_of_month": 3, "active": false, "recipients": []string{}})
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Equal(t, false, p.Data()["active"])
	require.EqualValues(t, 3, p.Data()["day"])
	require.Empty(t, p.Data()["recipients"])

	// owner-only
	require.Equal(t, 404, get(t, owner, "/admin/reports/schedules/"+id).Status)
	require.Equal(t, 404, send(t, "PATCH", owner, "/admin/reports/schedules/"+id, map[string]any{"active": true}).Status)
	require.Equal(t, 404, send(t, "DELETE", owner, "/admin/reports/schedules/"+id, nil).Status)
	require.Equal(t, 404, send(t, "POST", owner, "/admin/reports/schedules/"+id+"/run", nil).Status)
	require.Equal(t, 404, get(t, owner, "/admin/reports/schedules/"+id+"/runs").Status)
	require.NotContains(t, string(get(t, owner, "/admin/reports/schedules").Body), id)

	require.Equal(t, 204, send(t, "DELETE", fin, "/admin/reports/schedules/"+id, nil).Status)
	require.Equal(t, 404, get(t, fin, "/admin/reports/schedules/"+id).Status)
	require.Equal(t, 204, send(t, "DELETE", fin, "/admin/reports/schedules/"+m.Data()["id"].(string), nil).Status)
	require.Equal(t, 204, send(t, "DELETE", fin, "/admin/reports/schedules/"+d.Data()["id"].(string), nil).Status)

	// audit trail
	acts := auditActions(t, owner, "reports.schedule.")
	require.NotEmpty(t, acts)
}

func TestScheduleValidation(t *testing.T) {
	fin := who(t, "cray", "ngozi.amadi")
	hr := who(t, "cray", "amina.okafor")
	base := func() map[string]any {
		return map[string]any{"report_id": "expense-summary", "frequency": "daily", "time": "08:00"}
	}
	with := func(k string, v any) map[string]any { b := base(); b[k] = v; return b }
	for name, body := range map[string]map[string]any{
		"no frequency":   {"report_id": "expense-summary", "time": "08:00"},
		"bad frequency":  with("frequency", "hourly"),
		"bad time":       with("time", "25:99"),
		"no time":        {"report_id": "expense-summary", "frequency": "daily"},
		"weekly no day":  with("frequency", "weekly"),
		"weekly bad day": {"report_id": "expense-summary", "frequency": "weekly", "time": "08:00", "day": "someday"},
		"monthly day 31": {"report_id": "expense-summary", "frequency": "monthly", "time": "08:00", "day": 31},
		"bad timezone":   with("timezone", "Mars/Base"),
		"bad recipient":  with("recipients", []string{"not an email"}),
		"too many": with("recipients", func() []string {
			r := make([]string, 25)
			for i := range r {
				r[i] = "a@b.test"
			}
			return r
		}()),
		"both targets":  with("definition_id", "00000000-0000-0000-0000-000000000001"),
		"bad format":    with("format", "pdf"),
		"unknown field": with("owner", "me"),
		"bad param":     with("params", map[string]any{"from": "yesterday"}),
	} {
		r := send(t, "POST", fin, "/admin/reports/schedules", body)
		require.Contains(t, []int{400, 422}, r.Status, "%s: %d %s", name, r.Status, string(r.Body))
	}
	// a report the caller cannot run cannot be scheduled
	require.Equal(t, 404, send(t, "POST", hr, "/admin/reports/schedules", map[string]any{"report_id": "payroll-runs", "frequency": "daily", "time": "08:00"}).Status)
	require.Equal(t, 404, send(t, "POST", fin, "/admin/reports/schedules", map[string]any{"report_id": "nope", "frequency": "daily", "time": "08:00"}).Status)
	_ = testkit.Unique
}
