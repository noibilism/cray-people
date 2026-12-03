package expenses

import (
	"context"
	"database/sql"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// empRef is the slice of the employees table (a permitted read-only join) the module needs.
type empRef struct {
	ID        uuid.UUID
	EntityID  uuid.UUID
	GradeID   *uuid.UUID
	DeptID    *uuid.UUID
	ManagerID *uuid.UUID
	UserID    *uuid.UUID
	Name      string
	Currency  string
	Status    string
}

func scanEmp(row interface{ Scan(...any) error }) (*empRef, error) {
	var e empRef
	var gr, dp, mg, us uuid.NullUUID
	if err := row.Scan(&e.ID, &e.EntityID, &gr, &dp, &mg, &us, &e.Name, &e.Currency, &e.Status); err != nil {
		return nil, err
	}
	if gr.Valid {
		v := gr.UUID
		e.GradeID = &v
	}
	if dp.Valid {
		v := dp.UUID
		e.DeptID = &v
	}
	if mg.Valid {
		v := mg.UUID
		e.ManagerID = &v
	}
	if us.Valid {
		v := us.UUID
		e.UserID = &v
	}
	return &e, nil
}

const empCols = `e.id, e.entity_id, e.grade_id, e.department_id, e.manager_id, e.user_id, e.first_name || ' ' || e.last_name, e.pay_currency, e.status`

// employeeOfUser finds the employee record linked to a login user.
func employeeOfUser(ctx context.Context, db core.DBTX, tenant, user uuid.UUID) (*empRef, error) {
	e, err := scanEmp(db.QueryRowContext(ctx, `SELECT `+empCols+` FROM employees e WHERE e.tenant_id=$1 AND e.user_id=$2`, tenant, user))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return e, err
}

// employeeByID loads an employee of the tenant.
func employeeByID(ctx context.Context, db core.DBTX, tenant, id uuid.UUID) (*empRef, error) {
	e, err := scanEmp(db.QueryRowContext(ctx, `SELECT `+empCols+` FROM employees e WHERE e.tenant_id=$1 AND e.id=$2`, tenant, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return e, err
}

// tenantDefaultCurrency returns the tenant default currency (NGN when unset).
func tenantDefaultCurrency(ctx context.Context, db core.DBTX, tenant uuid.UUID) string {
	var c sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT default_currency FROM tenants WHERE id=$1`, tenant).Scan(&c); err != nil || !c.Valid || c.String == "" {
		return "NGN"
	}
	return c.String
}
