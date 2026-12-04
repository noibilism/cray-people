package recruitment

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// NewHire is what the people module needs to create an employee from an accepted offer.
// Salary is deliberately absent: compensation is set up in people or payroll, not copied from the ATS.
type NewHire struct {
	ApplicationID  uuid.UUID
	VacancyID      uuid.UUID
	FirstName      string
	LastName       string
	Email          string
	Phone          string
	Location       string
	EntityID       uuid.UUID
	JobTitle       string
	Department     string
	EmploymentType string
	StartDate      string // YYYY-MM-DD
}

// EmployeeCreator creates the employee record for a hire inside the caller's transaction.
// The people module satisfies it with a thin adapter over people.CreateEmployee.
type EmployeeCreator interface {
	CreateEmployee(ctx context.Context, db core.DBTX, p *core.Principal, h NewHire) (uuid.UUID, error)
}

// EmployeeCreatorFunc adapts a function to EmployeeCreator.
type EmployeeCreatorFunc func(ctx context.Context, db core.DBTX, p *core.Principal, h NewHire) (uuid.UUID, error)

// CreateEmployee implements EmployeeCreator.
func (f EmployeeCreatorFunc) CreateEmployee(ctx context.Context, db core.DBTX, p *core.Principal, h NewHire) (uuid.UUID, error) {
	return f(ctx, db, p, h)
}

var (
	creatorMu sync.RWMutex
	creator   EmployeeCreator
	subOnce   sync.Once
)

// SetEmployeeCreator installs the people integration. Without one, hiring emits
// offer.accepted and the people module (or any subscriber) creates the employee.
func SetEmployeeCreator(c EmployeeCreator) {
	creatorMu.Lock()
	creator = c
	creatorMu.Unlock()
}

func currentCreator() EmployeeCreator {
	creatorMu.RLock()
	defer creatorMu.RUnlock()
	return creator
}

// subscribeEvents links employees created by other modules back to their application.
// employee.hired with source "recruitment" and an application_id sets applications.employee_id.
func subscribeEvents() {
	subOnce.Do(func() {
		core.Subscribe(EventEmployeeHired, func(ctx context.Context, db core.DBTX, tenant uuid.UUID, e core.DomainEvent) error {
			app, err := uuid.Parse(fmt.Sprint(e.Payload["application_id"]))
			if err != nil {
				return nil
			}
			emp, err := uuid.Parse(fmt.Sprint(e.Payload["employee_id"]))
			if err != nil {
				if e.ObjectID == uuid.Nil {
					return nil
				}
				emp = e.ObjectID
			}
			_, err = db.ExecContext(ctx, `UPDATE applications SET employee_id=$3, updated_at=now() WHERE tenant_id=$1 AND id=$2 AND employee_id IS NULL`, tenant, app, emp)
			return err
		})
	})
}

type hireReq struct {
	StartDate string `json:"start_date" validate:"required,max=10"`
	Entity    string `json:"entity" validate:"required,max=60"`
	JobTitle  string `json:"job_title" validate:"max=160"`
}

// resolveEntity accepts an entity id or code and applies the caller's scope.
func resolveEntity(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope core.Scope, ref string) (uuid.UUID, error) {
	ref = strings.TrimSpace(ref)
	var id uuid.UUID
	var err error
	if u, perr := uuid.Parse(ref); perr == nil {
		err = db.QueryRowContext(ctx, `SELECT id FROM entities WHERE tenant_id=$1 AND id=$2`, tenant, u).Scan(&id)
	} else {
		err = db.QueryRowContext(ctx, `SELECT id FROM entities WHERE tenant_id=$1 AND lower(code)=lower($2)`, tenant, ref).Scan(&id)
	}
	if err == sql.ErrNoRows || (err == nil && !entityInScope(scope, &id)) {
		return uuid.Nil, core.ErrValidation(map[string]string{"entity": "is not a valid entity"})
	}
	return id, err
}

// AdminApplicationHire handles POST /admin/recruitment/applications/{id}/hire {start_date, entity}.
// The candidate must be in an offer stage. Repeating the call on a hired application returns it unchanged.
func AdminApplicationHire(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Application")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req hireReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	start, perr := parseDate(req.StartDate)
	if perr != nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"start_date": "must be a date like 2026-12-31"}))
	}
	if start.Before(timeNow().AddDate(0, 0, -30)) || start.After(timeNow().AddDate(1, 0, 0)) {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"start_date": "must be within the next 12 months"}))
	}
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	a, ok, err := loadApplication(ctx, db, p.TenantID, id, scope, true)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Application"))
	}
	if a.StageKind == KindHired {
		d, err := applicationDetailFor(ctx, id)
		if err != nil {
			return core.Fail(ctx, err)
		}
		return core.OK(ctx, d)
	}
	if a.Anonymised {
		return core.Fail(ctx, core.ErrConflict("This candidate's data has been anonymised."))
	}
	if a.StageKind != KindOffer {
		return core.Fail(ctx, core.ErrConflict("Move the candidate to the offer stage before hiring.").WithDetail("stage", a.Stage))
	}
	entity, err := resolveEntity(ctx, db, p.TenantID, scope, req.Entity)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var vac struct {
		Title, Dept, DeptRef, Type, Status string
	}
	if err := db.QueryRowContext(ctx, `SELECT title, department, coalesce(department_id::text, department), employment_type, status FROM vacancies WHERE tenant_id=$1 AND id=$2`, p.TenantID, a.VacancyID).Scan(&vac.Title, &vac.Dept, &vac.DeptRef, &vac.Type, &vac.Status); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if vac.Status == VacDraft {
		return core.Fail(ctx, core.ErrConflict("A draft vacancy cannot be hired into."))
	}
	title := strings.TrimSpace(req.JobTitle)
	if title == "" {
		title = vac.Title
	}
	// the latest offer decides whether the hire is allowed
	offer, err := latestOffer(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if offer != nil {
		switch offer.Status {
		case OfferDeclined, OfferExpired, OfferWithdrawn:
			return core.Fail(ctx, core.ErrConflict("The latest offer was "+offer.Status+". Make a new offer before hiring.").WithDetail("offer_status", offer.Status))
		case OfferDraft:
			return core.Fail(ctx, core.ErrConflict("The offer is still a draft. Send it before hiring.").WithDetail("offer_status", offer.Status))
		case OfferSent:
			res, err := db.ExecContext(ctx, `UPDATE offers SET status='accepted', responded_at=now(), updated_at=now(), version=version+1
				WHERE tenant_id=$1 AND id=$2 AND status='sent' AND expires_at > now()`, p.TenantID, offer.ID)
			if err != nil {
				return core.Fail(ctx, core.ErrInternal(err))
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return core.Fail(ctx, core.ErrConflict("The offer changed while you were working on it. Reload and try again."))
			}
		}
	}
	ss, err := loadStages(ctx, db, p.TenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	hired, ok := firstOfKind(ss, KindHired)
	if !ok {
		return core.Fail(ctx, core.ErrConflict("The pipeline has no hired stage."))
	}
	res, err := db.ExecContext(ctx, `UPDATE applications SET stage_key=$3, hired_at=now(), stage_changed_at=clock_timestamp(), updated_at=clock_timestamp(), version=version+1
		WHERE tenant_id=$1 AND id=$2 AND stage_key=$4`, p.TenantID, id, hired.Key, a.Stage)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrConflict("The application changed while you were working on it. Reload and try again."))
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO application_stage_history (tenant_id, application_id, from_stage, to_stage, actor_user_id, actor_name, note, created_at) VALUES ($1,$2,$3,$4,$5,$6,'Hired', clock_timestamp())`,
		p.TenantID, id, a.Stage, hired.Key, p.UserID, p.Name); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	payload := map[string]any{
		"application_id": id.String(), "vacancy_id": a.VacancyID.String(), "candidate_id": a.CandidateID.String(),
		"first_name": a.FirstName, "last_name": a.LastName, "email": a.Email, "phone": a.Phone, "location": a.Location,
		"entity_id": entity.String(), "start_date": req.StartDate, "job_title": title, "department": vac.Dept, "employment_type": vac.Type,
	}
	if offer != nil {
		payload["offer_id"] = offer.ID.String()
	}
	if c := currentCreator(); c != nil {
		empID, err := c.CreateEmployee(ctx, db, p, NewHire{ApplicationID: id, VacancyID: a.VacancyID, FirstName: a.FirstName, LastName: a.LastName, Email: a.Email,
			Phone: a.Phone, Location: a.Location, EntityID: entity, JobTitle: title, Department: vac.DeptRef, EmploymentType: vac.Type, StartDate: req.StartDate})
		if err != nil {
			return core.Fail(ctx, err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE applications SET employee_id=$3 WHERE tenant_id=$1 AND id=$2`, p.TenantID, id, empID); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		payload["employee_id"] = empID.String()
		payload["employee_created"] = true
	} else {
		payload["employee_created"] = false
	}
	actor := p.UserID
	if err := core.Emit(ctx, db, p.TenantID, core.DomainEvent{Name: EventOfferAccepted, EntityID: &entity, ObjectType: "application", ObjectID: id, ActorID: &actor,
		Payload: payload, IdempotencyKey: "offer.accepted:" + id.String()}); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	audit(ctx, "recruitment.application.hire", "application", id, &entity, map[string]any{"stage": a.Stage}, map[string]any{"stage": hired.Key},
		map[string]any{"vacancy_id": a.VacancyID.String(), "start_date": req.StartDate, "employee_created": payload["employee_created"]})
	d, err := applicationDetailFor(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, d)
}

var _ = time.Now
