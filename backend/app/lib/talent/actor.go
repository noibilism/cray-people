// Package talent holds small helpers shared by the performance, learning and
// surveys modules: resolving the caller's employee record, manager checks, UUID
// parameters, cursor handling and a dependency-free PDF writer.
package talent

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// Emp is the slice of the employees table the talent modules need.
type Emp struct {
	ID           uuid.UUID
	UserID       uuid.UUID
	EntityID     uuid.UUID
	DepartmentID *uuid.UUID
	ManagerID    *uuid.UUID
	Name         string
}

// CurrentEmployee resolves the authenticated user to an employee record of the
// same tenant. Accounts with no employee profile (for example a bare admin
// login) get 403.
func CurrentEmployee(ctx context.Context) (*Emp, error) {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return nil, core.ErrUnauthenticated("Sign in required")
	}
	return EmployeeByUser(ctx, core.DBFor(ctx), p.TenantID, p.UserID)
}

// EmployeeByUser looks an employee up by login user id.
func EmployeeByUser(ctx context.Context, db core.DBTX, tenantID, userID uuid.UUID) (*Emp, error) {
	e := &Emp{UserID: userID}
	err := db.QueryRowContext(ctx, `SELECT id, entity_id, department_id, manager_id, first_name || ' ' || last_name
		FROM employees WHERE tenant_id=$1 AND user_id=$2`, tenantID, userID).
		Scan(&e.ID, &e.EntityID, &e.DepartmentID, &e.ManagerID, &e.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, core.ErrForbidden("No employee profile is linked to this account")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return e, nil
}

// EmployeeByRef resolves an id that may be an employee id or a login user id
// (the directory and people pickers use either) inside the tenant.
func EmployeeByRef(ctx context.Context, db core.DBTX, tenantID uuid.UUID, ref string) (*Emp, error) {
	id, err := uuid.Parse(strings.TrimSpace(ref))
	if err != nil {
		return nil, core.ErrNotFound("Person")
	}
	e := &Emp{}
	var uid uuid.NullUUID
	err = db.QueryRowContext(ctx, `SELECT id, user_id, entity_id, department_id, manager_id, first_name || ' ' || last_name
		FROM employees WHERE tenant_id=$1 AND (id=$2 OR user_id=$2) ORDER BY (id=$2) DESC LIMIT 1`, tenantID, id).
		Scan(&e.ID, &uid, &e.EntityID, &e.DepartmentID, &e.ManagerID, &e.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, core.ErrNotFound("Person")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	if uid.Valid {
		e.UserID = uid.UUID
	}
	return e, nil
}

// IsDirectReport reports whether emp's current manager is mgr.
func IsDirectReport(ctx context.Context, db core.DBTX, tenantID, mgr, emp uuid.UUID) (bool, error) {
	var ok bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE tenant_id=$1 AND id=$2 AND manager_id=$3)`, tenantID, emp, mgr).Scan(&ok)
	return ok, err
}

// ParamUUID reads a UUID route parameter; an invalid id is a 404 so ids cannot be probed.
func ParamUUID(ctx contractshttp.Context, name, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Request().Route(name))
	if err != nil {
		return uuid.Nil, core.ErrNotFound(what)
	}
	return id, nil
}

// QueryUUID reads an optional UUID query parameter (nil when absent, 422 when malformed).
func QueryUUID(ctx contractshttp.Context, name string) (*uuid.UUID, error) {
	s := strings.TrimSpace(ctx.Request().Query(name))
	if s == "" {
		return nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil, core.ErrValidation(map[string]string{name: "must be a valid id"})
	}
	return &id, nil
}

// PageLimit returns the requested limit with a module specific default when the
// client did not send one (core defaults to 25; some UIs do not paginate).
func PageLimit(ctx contractshttp.Context, pq core.PageQuery, def int) int {
	if ctx.Request().Query("limit") == "" {
		return def
	}
	return pq.Limit
}

// IsNoRows reports sql.ErrNoRows.
func IsNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// Like escapes a user search term for ILIKE with an explicit ESCAPE '\' clause.
func Like(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(strings.TrimSpace(q)) + "%"
}

// Internal wraps an unexpected error as a 500 (logged by core, never sent to the client).
func Internal(err error) error {
	if err == nil {
		return nil
	}
	var ae *core.AppError
	if errors.As(err, &ae) {
		return err
	}
	return core.ErrInternal(err)
}
