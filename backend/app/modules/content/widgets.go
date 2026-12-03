package content

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/modules/assets"
)

type celebration struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Kind  string    `json:"kind"` // birthday | anniversary
	Label string    `json:"label"`
	Date  string    `json:"date"`
}

type joiner struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Title    string    `json:"title"`
	Location string    `json:"location"`
	Start    string    `json:"start_date"`
}

type holiday struct {
	ID      uuid.UUID `json:"id"`
	Title   string    `json:"title"`
	Date    string    `json:"date"`
	Country *string   `json:"country"`
}

type widgetTask struct {
	ID    string  `json:"id"`
	Title string  `json:"title"`
	Due   *string `json:"due"`
	Href  string  `json:"href"`
}

// mmdd lists MM-DD keys for today and the next n-1 days.
func mmdd(from time.Time, n int) []string {
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, from.AddDate(0, 0, i).Format("01-02"))
	}
	return out
}

func textArray(v []string) string {
	q := make([]string, len(v))
	for i, s := range v {
		q[i] = `"` + s + `"`
	}
	return "{" + strings.Join(q, ",") + "}"
}

// birthdaysAvailable reports whether the people schema stores a date of birth together with the
// employee's consent to share it. Without both columns no birthday is ever shown.
func birthdaysAvailable(ctx context.Context, db core.DBTX) bool {
	var n int
	err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name='employees' AND table_schema = current_schema() AND column_name IN ('date_of_birth','birthday_visible')`).Scan(&n)
	return err == nil && n == 2
}

func celebrations(ctx context.Context, db core.DBTX, tenant uuid.UUID, today time.Time) ([]celebration, error) {
	keys := textArray(mmdd(today, 7))
	out := []celebration{}
	rows, err := db.QueryContext(ctx, `SELECT id, first_name || ' ' || last_name, start_date, extract(year FROM age($3::date, start_date))::int
		FROM employees WHERE tenant_id=$1 AND status IN ('active','on_leave','notice') AND to_char(start_date,'MM-DD') = ANY($2::text[]) AND start_date < $3::date - interval '300 days'
		ORDER BY to_char(start_date,'MM-DD'), last_name, id LIMIT 12`, tenant, keys, today.Format("2006-01-02"))
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	for rows.Next() {
		var c celebration
		var d time.Time
		var yrs int
		if err := rows.Scan(&c.ID, &c.Name, &d, &yrs); err != nil {
			rows.Close()
			return nil, core.ErrInternal(err)
		}
		c.Kind, c.Date = "anniversary", d.Format("01-02")
		c.Label = "work anniversary"
		if yrs >= 1 {
			c.Label = itoa(yrs) + "-year work anniversary"
		}
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, core.ErrInternal(err)
	}
	if birthdaysAvailable(ctx, db) {
		rows, err := db.QueryContext(ctx, `SELECT id, first_name || ' ' || last_name, to_char(date_of_birth,'MM-DD')
			FROM employees WHERE tenant_id=$1 AND status IN ('active','on_leave','notice') AND birthday_visible AND to_char(date_of_birth,'MM-DD') = ANY($2::text[])
			ORDER BY to_char(date_of_birth,'MM-DD'), last_name, id LIMIT 12`, tenant, keys)
		if err != nil {
			return nil, core.ErrInternal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var c celebration
			if err := rows.Scan(&c.ID, &c.Name, &c.Date); err != nil {
				return nil, core.ErrInternal(err)
			}
			c.Kind, c.Label = "birthday", "birthday"
			out = append(out, c)
		}
		if err := rows.Err(); err != nil {
			return nil, core.ErrInternal(err)
		}
	}
	return out, nil
}

func itoa(n int) string { return strconv.Itoa(n) }

// Widgets handles GET /feed/widgets. Only public employee fields are used: name, title, location,
// start date (and birthdays only for employees who opted in, when the schema stores them).
func Widgets(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	v, err := loadViewer(ctx, db, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	today := time.Now().UTC()
	cel, err := celebrations(ctx, db, p.TenantID, today)
	if err != nil {
		return core.Fail(ctx, err)
	}

	joiners := []joiner{}
	rows, err := db.QueryContext(ctx, `SELECT e.id, e.first_name || ' ' || e.last_name, e.job_title, coalesce(l.name, ''), to_char(e.start_date,'YYYY-MM-DD')
		FROM employees e LEFT JOIN locations l ON l.tenant_id=e.tenant_id AND l.id=e.location_id
		WHERE e.tenant_id=$1 AND e.status IN ('onboarding','active') AND e.start_date >= $2::date - interval '30 days' AND e.start_date <= $2::date + interval '14 days'
		ORDER BY e.start_date DESC, e.id LIMIT 8`, p.TenantID, today.Format("2006-01-02"))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for rows.Next() {
		var j joiner
		if err := rows.Scan(&j.ID, &j.Name, &j.Title, &j.Location, &j.Start); err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		joiners = append(joiners, j)
	}
	rows.Close()

	country := ""
	if v.EmployeeID != nil {
		_ = db.QueryRowContext(ctx, `SELECT country FROM employees WHERE tenant_id=$1 AND id=$2`, p.TenantID, *v.EmployeeID).Scan(&country)
	}
	hols := []holiday{}
	hrows, err := db.QueryContext(ctx, `SELECT id, title, to_char(event_date,'YYYY-MM-DD'), country FROM calendar_events
		WHERE tenant_id=$1 AND kind='holiday' AND event_date >= $2::date AND event_date <= $2::date + interval '90 days' AND (country IS NULL OR $3::text = '' OR country = $3::text)
		ORDER BY event_date, title LIMIT 6`, p.TenantID, today.Format("2006-01-02"), country)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for hrows.Next() {
		var h holiday
		if err := hrows.Scan(&h.ID, &h.Title, &h.Date, &h.Country); err != nil {
			hrows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		hols = append(hols, h)
	}
	hrows.Close()

	tasks := []widgetTask{}
	if v.EmployeeID != nil {
		pend, err := pendingPolicies(ctx, db, v, 5)
		if err != nil {
			return core.Fail(ctx, err)
		}
		for _, pp := range pend {
			due := pp.DueDate
			tasks = append(tasks, widgetTask{ID: "policy:" + pp.ID.String(), Title: "Acknowledge " + pp.Title, Due: due, Href: "/policies?doc=" + pp.ID.String()})
		}
		devs, err := assets.DevicesForEmployee(ctx, db, p.TenantID, *v.EmployeeID)
		if err != nil {
			return core.Fail(ctx, err)
		}
		for _, d := range devs {
			if !d.Acknowledged && len(tasks) < 10 {
				tasks = append(tasks, widgetTask{ID: "device:" + d.ID.String(), Title: "Confirm you received " + d.Name, Href: "/devices"})
			}
		}
	}
	return core.OK(ctx, map[string]any{
		"celebrations":      cel,
		"new_joiners":       joiners,
		"upcoming_holidays": hols,
		"tasks":             tasks,
	})
}
