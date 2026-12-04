package people

import (
	"context"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

type dependantOut struct {
	ID           string  `json:"id"`
	FullName     string  `json:"full_name"`
	Relationship string  `json:"relationship"`
	DateOfBirth  *string `json:"date_of_birth"`
	Gender       string  `json:"gender"`
}

const maxDependants = 20

func listDependants(ctx context.Context, db core.DBTX, tenant, emp uuid.UUID) ([]dependantOut, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, full_name, relationship, date_of_birth, coalesce(gender,'')
		FROM employee_dependants WHERE tenant_id = $1 AND employee_id = $2 ORDER BY created_at, id`, tenant, emp)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []dependantOut{}
	for rows.Next() {
		var d dependantOut
		var dob *time.Time
		if err := rows.Scan(&d.ID, &d.FullName, &d.Relationship, &dob, &d.Gender); err != nil {
			return nil, err
		}
		if dob != nil {
			s := dateStr(*dob)
			d.DateOfBirth = &s
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

type dependantReq struct {
	FullName     string `json:"full_name" validate:"required,notblank,max=160"`
	Relationship string `json:"relationship" validate:"required,oneof=spouse child parent sibling other"`
	DateOfBirth  string `json:"date_of_birth" validate:"max=10"`
	Gender       string `json:"gender" validate:"omitempty,oneof=male female other prefer_not_to_say"`
}

// AdminAddDependant handles POST /admin/people/{id}/dependants.
func AdminAddDependant(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req dependantReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	e, err := getEmployeeScoped(ctx, db, p.TenantID, id, scope)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	var dob any
	if req.DateOfBirth != "" {
		d, err := parseDate("date_of_birth", req.DateOfBirth)
		if err != nil {
			return core.Fail(ctx, err)
		}
		if d.After(today()) || d.Year() < 1900 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"date_of_birth": "is not a plausible date of birth"}))
		}
		dob = d
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM employee_dependants WHERE tenant_id = $1 AND employee_id = $2`, p.TenantID, id).Scan(&n); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if n >= maxDependants {
		return core.Fail(ctx, core.ErrConflict("A person can have at most 20 dependants on record"))
	}
	var depID uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO employee_dependants (tenant_id, employee_id, full_name, relationship, date_of_birth, gender, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, p.TenantID, id, cleanText(req.FullName, 160), req.Relationship, dob, nilIfEmpty(req.Gender), p.UserID).Scan(&depID); err != nil {
		return core.Fail(ctx, internal(err))
	}
	if err := recordAudit(ctx, "people.dependant.add", e, nil, map[string]any{"dependant_id": depID.String(), "relationship": req.Relationship}, true, nil); err != nil {
		return core.Fail(ctx, internal(err))
	}
	all, err := listDependants(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.Created(ctx, all)
}

// AdminRemoveDependant handles DELETE /admin/people/{id}/dependants/{depId}.
func AdminRemoveDependant(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	depID, err := routeUUID(ctx, "depId", "Dependant")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, scope, err := adminCtx(ctx, "people:write")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	e, err := getEmployeeScoped(ctx, db, p.TenantID, id, scope)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	res, err := db.ExecContext(ctx, `DELETE FROM employee_dependants WHERE tenant_id = $1 AND employee_id = $2 AND id = $3`, p.TenantID, id, depID)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return core.Fail(ctx, core.ErrNotFound("Dependant"))
	}
	if err := recordAudit(ctx, "people.dependant.remove", e, map[string]any{"dependant_id": depID.String()}, nil, true, nil); err != nil {
		return core.Fail(ctx, internal(err))
	}
	return core.NoContent(ctx)
}
