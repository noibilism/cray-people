package career

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

// Daily career job (v1.1): create the quarterly check-ins of every active plan, then send the reminders. It is idempotent and safe
// to run twice: check-ins are created with ON CONFLICT DO NOTHING, and every reminder is recorded in career_reminders under a key
// that names the reminder and the person, so a rerun finds the key and sends nothing. Reminder text never carries note or goal text.

const (
	jobInterval = 24 * time.Hour
	// maxOverdueReminders is how many weekly reminders a person gets after the plan due date.
	maxOverdueReminders = 8
	// checkinReminderWindow is how long after a period ended an unconfirmed check-in still gets its period end reminder.
	checkinReminderWindow = 7
	// digestLookbackDays limits the manager digest to the current and the previous quarter.
	digestLookbackDays = 100
)

// JobResult counts what one run did.
type JobResult struct {
	CheckinsCreated int
	Reminders       int // in-app notifications sent
}

func (r *JobResult) add(o JobResult) {
	r.CheckinsCreated += o.CheckinsCreated
	r.Reminders += o.Reminders
}

var jobsOnce sync.Once

// StartJobs runs the career job for every active tenant now and then daily until ctx ends. Only the first call starts the loop.
// Set CAREER_JOBS=false to switch it off.
func StartJobs(ctx context.Context) {
	if !core.EnvBool("CAREER_JOBS", true) {
		return
	}
	jobsOnce.Do(func() {
		go func() {
			t := time.NewTicker(jobInterval)
			defer t.Stop()
			time.Sleep(20 * time.Second)
			for {
				if res, err := RunJobs(ctx, time.Now()); err != nil {
					core.Log().Error("career jobs failed", "err", err.Error())
				} else if res.CheckinsCreated > 0 || res.Reminders > 0 {
					core.Log().Info("career jobs done", "checkins", res.CheckinsCreated, "reminders", res.Reminders)
				}
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	})
}

// RunJobs runs the job for every active tenant that has the career module.
func RunJobs(ctx context.Context, now time.Time) (JobResult, error) {
	var tenants []uuid.UUID
	if err := core.WithSystemTx(ctx, func(c context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(c, `SELECT id FROM tenants WHERE status='active' AND 'career' = ANY(modules) ORDER BY id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			tenants = append(tenants, id)
		}
		return rows.Err()
	}); err != nil {
		return JobResult{}, err
	}
	var total JobResult
	for _, t := range tenants {
		res, err := RunTenantJobs(ctx, t, now)
		total.add(res)
		if err != nil {
			core.Log().Error("career jobs tenant failed", "tenant", t.String(), "err", err.Error())
		}
	}
	return total, nil
}

// RunTenantJobs runs the job for one tenant in one transaction (row level security applies). A tenant that is not active or
// has the career module switched off is skipped. Mail goes out after the transaction committed.
func RunTenantJobs(ctx context.Context, tenant uuid.UUID, now time.Time) (JobResult, error) {
	var res JobResult
	var mails []core.Message
	err := core.WithTenantTx(ctx, tenant, func(c context.Context, db core.DBTX) error {
		var on bool
		if err := db.QueryRowContext(c, `SELECT status='active' AND 'career' = ANY(modules) FROM tenants WHERE id=$1`, tenant).Scan(&on); err != nil {
			return err
		}
		if !on {
			return nil
		}
		j := &jobRun{ctx: c, db: db, tenant: tenant, now: now.UTC(), today: dayOf(now), web: strings.TrimRight(core.Svc().Cfg.WebURL, "/")}
		if err := j.createCheckins(); err != nil {
			return err
		}
		if err := j.employeeCheckinReminders(); err != nil {
			return err
		}
		if err := j.managerDigests(); err != nil {
			return err
		}
		if err := j.planDueReminders(); err != nil {
			return err
		}
		res, mails = j.res, j.mails
		return nil
	})
	if err != nil {
		return JobResult{}, err
	}
	if len(mails) > 0 {
		mc, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		for _, m := range mails {
			if merr := core.Mail().Send(mc, m); merr != nil {
				core.Log().Warn("career reminder email failed")
			}
		}
	}
	return res, nil
}

type jobRun struct {
	ctx    context.Context
	db     core.DBTX
	tenant uuid.UUID
	now    time.Time
	today  time.Time
	web    string
	res    JobResult
	mails  []core.Message
}

// createCheckins makes the check-in of the current quarter for every active plan of an employee who is still employed.
func (j *jobRun) createCheckins() error {
	label, start, end := periodOf(j.now)
	r, err := j.db.ExecContext(j.ctx, `INSERT INTO career_checkins (tenant_id, plan_id, period, period_start, period_end)
		SELECT p.tenant_id, p.id, $2, $3::date, $4::date FROM career_plans p
		JOIN employees e ON e.tenant_id=p.tenant_id AND e.id=p.employee_id AND e.status<>'terminated'
		WHERE p.tenant_id=$1 AND p.status='active' ON CONFLICT (tenant_id, plan_id, period) DO NOTHING`, j.tenant, label, start, end)
	if err != nil {
		return err
	}
	n, _ := r.RowsAffected()
	j.res.CheckinsCreated += int(n)
	return nil
}

// claim records a reminder key. It is true only for the run that inserted it, so a reminder is never sent twice.
func (j *jobRun) claim(key string) (bool, error) {
	r, err := j.db.ExecContext(j.ctx, `INSERT INTO career_reminders (tenant_id, key, sent_at) VALUES ($1,$2,$3) ON CONFLICT (tenant_id, key) DO NOTHING`, j.tenant, key, j.now)
	if err != nil {
		return false, err
	}
	n, _ := r.RowsAffected()
	return n == 1, nil
}

// send creates the in-app notification and queues the email for one person.
func (j *jobRun) send(user uuid.UUID, email, first, kind, title, body, link string) error {
	if err := core.Notify(j.ctx, user, kind, title, body, link); err != nil {
		return err
	}
	j.res.Reminders++
	if email != "" {
		j.mails = append(j.mails, core.Message{To: email, Subject: title,
			Body: fmt.Sprintf("Hello %s,\n\n%s\n\nOpen %s%s to continue.\n", first, body, j.web, link)})
	}
	return nil
}

func nice(t time.Time) string { return t.Format("2 Jan 2006") }

type person2 struct {
	empID       uuid.UUID
	user        uuid.UUID
	first, mail string
}

const personMailCols = `e.id, e.user_id, e.first_name, coalesce(nullif(e.work_email,''), u.email, '')`
const personMailJoin = ` JOIN users u ON u.tenant_id=e.tenant_id AND u.id=e.user_id AND u.status='active'`

// employeeCheckinReminders sends one reminder per stage to employees who have not confirmed: when the check-in is open, 14 days
// before the period ends, and at the period end (also for up to a week after, in case the job did not run that day).
func (j *jobRun) employeeCheckinReminders() error {
	rows, err := j.db.QueryContext(j.ctx, `SELECT c.id, c.period, c.period_start, c.period_end, `+personMailCols+`
		FROM career_checkins c
		JOIN career_plans p ON p.tenant_id=c.tenant_id AND p.id=c.plan_id AND p.status='active'
		JOIN employees e ON e.tenant_id=p.tenant_id AND e.id=p.employee_id AND e.status<>'terminated' AND e.user_id IS NOT NULL`+personMailJoin+`
		WHERE c.tenant_id=$1 AND c.employee_confirmed_at IS NULL AND c.period_start <= $2::date AND c.period_end >= ($2::date - $3::int)
		ORDER BY c.period_start, c.id`, j.tenant, j.today, checkinReminderWindow)
	if err != nil {
		return err
	}
	type item struct {
		id         uuid.UUID
		period     string
		start, end time.Time
		who        person2
	}
	var items []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.period, &it.start, &it.end, &it.who.empID, &it.who.user, &it.who.first, &it.who.mail); err != nil {
			rows.Close()
			return err
		}
		items = append(items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, it := range items {
		end := dayOf(it.end)
		var stage, body string
		switch {
		case !j.today.Before(end):
			stage = "end"
			if j.today.Equal(end) {
				body = fmt.Sprintf("The %s career check-in period ends today. Please confirm your check-in.", it.period)
			} else {
				body = fmt.Sprintf("The %s career check-in period ended on %s and your check-in is not confirmed yet. Please confirm it.", it.period, nice(end))
			}
		case !j.today.Before(end.AddDate(0, 0, -14)):
			stage = "t14"
			body = fmt.Sprintf("Your %s career check-in is not confirmed yet. The period ends on %s. Please review your development plan with your manager and confirm it.", it.period, nice(end))
		default:
			stage = "open"
			body = fmt.Sprintf("Your %s career check-in is open. Review your development plan with your manager and confirm it by %s.", it.period, nice(end))
		}
		ok, err := j.claim("checkin:" + stage + ":" + it.id.String())
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if err := j.send(it.who.user, it.who.mail, it.who.first, "career.checkin.reminder", "Career check-in for "+it.period, body, "/career"); err != nil {
			return err
		}
	}
	return nil
}

// managerDigests sends each manager one digest a week listing the direct reports who confirmed their check-in and are
// waiting for the manager.
func (j *jobRun) managerDigests() error {
	rows, err := j.db.QueryContext(j.ctx, `SELECT m.id, m.user_id, m.first_name, coalesce(nullif(m.work_email,''), mu.email, ''), e.first_name || ' ' || e.last_name
		FROM career_checkins c
		JOIN career_plans p ON p.tenant_id=c.tenant_id AND p.id=c.plan_id AND p.status='active'
		JOIN employees e ON e.tenant_id=p.tenant_id AND e.id=p.employee_id AND e.status<>'terminated'
		JOIN employees m ON m.tenant_id=e.tenant_id AND m.id=e.manager_id AND m.status<>'terminated' AND m.user_id IS NOT NULL
		JOIN users mu ON mu.tenant_id=m.tenant_id AND mu.id=m.user_id AND mu.status='active'
		WHERE c.tenant_id=$1 AND c.employee_confirmed_at IS NOT NULL AND c.manager_confirmed_at IS NULL
		AND c.period_start <= $2::date AND c.period_end >= ($2::date - $3::int)
		ORDER BY m.id, lower(e.last_name), lower(e.first_name), e.id`, j.tenant, j.today, digestLookbackDays)
	if err != nil {
		return err
	}
	type digest struct {
		who   person2
		names []string
	}
	var order []uuid.UUID
	by := map[uuid.UUID]*digest{}
	for rows.Next() {
		var m person2
		var name string
		if err := rows.Scan(&m.empID, &m.user, &m.first, &m.mail, &name); err != nil {
			rows.Close()
			return err
		}
		d := by[m.empID]
		if d == nil {
			d = &digest{who: m}
			by[m.empID] = d
			order = append(order, m.empID)
		}
		d.names = append(d.names, name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	y, w := j.now.ISOWeek()
	for _, id := range order {
		d := by[id]
		ok, err := j.claim(fmt.Sprintf("checkin:mgr:%s:%d-W%02d", id.String(), y, w))
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		list := d.names
		more := ""
		if len(list) > 5 {
			more = fmt.Sprintf(" and %d more", len(list)-5)
			list = list[:5]
		}
		noun := "people have"
		if len(d.names) == 1 {
			noun = "person has"
		}
		body := fmt.Sprintf("%d %s confirmed a career check-in and %s waiting for you to confirm: %s%s.", len(d.names), noun, map[bool]string{true: "is", false: "are"}[len(d.names) == 1], strings.Join(list, ", "), more)
		if err := j.send(d.who.user, d.who.mail, d.who.first, "career.checkin.manager_digest", "Career check-ins waiting for you", body, "/team/career"); err != nil {
			return err
		}
	}
	return nil
}

// planDueReminders reminds mapped employees who have no plan with a goal: at 30 days and 7 days before the due date, then weekly
// after it passed, at most maxOverdueReminders times.
func (j *jobRun) planDueReminders() error {
	var due *time.Time
	if err := j.db.QueryRowContext(j.ctx, `SELECT plan_due_date FROM career_settings WHERE tenant_id=$1`, j.tenant).Scan(&due); err != nil {
		if talent.IsNoRows(err) {
			return nil
		}
		return err
	}
	if due == nil {
		return nil
	}
	dueDay := dayOf(*due)
	days := int(dueDay.Sub(j.today).Hours() / 24) // days left, negative once passed
	var stage, body string
	switch {
	case days > 30:
		return nil
	case days > 7:
		stage = "d30"
		body = fmt.Sprintf("Please create your development plan with at least one goal by %s.", nice(dueDay))
	case days >= 0:
		stage = "d7"
		body = fmt.Sprintf("Your development plan with at least one goal is due on %s. It is not there yet.", nice(dueDay))
	default:
		n := (-days - 1) / 7
		if n >= maxOverdueReminders {
			return nil
		}
		stage = fmt.Sprintf("over%d", n)
		body = fmt.Sprintf("Your development plan with at least one goal was due on %s. Please create it now.", nice(dueDay))
	}
	rows, err := j.db.QueryContext(j.ctx, `SELECT `+personMailCols+` FROM employees e
		JOIN career_employee_levels el ON el.tenant_id=e.tenant_id AND el.employee_id=e.id`+personMailJoin+`
		WHERE e.tenant_id=$1 AND e.status<>'terminated' AND e.user_id IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM career_plans p JOIN career_goals g ON g.tenant_id=p.tenant_id AND g.plan_id=p.id
			WHERE p.tenant_id=e.tenant_id AND p.employee_id=e.id AND p.status<>'archived')
		ORDER BY e.id`, j.tenant)
	if err != nil {
		return err
	}
	var people []person2
	for rows.Next() {
		var p person2
		if err := rows.Scan(&p.empID, &p.user, &p.first, &p.mail); err != nil {
			rows.Close()
			return err
		}
		people = append(people, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range people {
		ok, err := j.claim(fmt.Sprintf("plan:%s:%s:%s", stage, dueDay.Format(dateFmt), p.empID.String()))
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if err := j.send(p.user, p.mail, p.first, "career.plan.due", "Development plan", body, "/career"); err != nil {
			return err
		}
	}
	return nil
}
