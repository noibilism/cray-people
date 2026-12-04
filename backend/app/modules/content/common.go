package content

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/content/clean"
)

const minute = time.Minute

// bindOptional decodes a JSON body when one was sent; an empty body leaves dst untouched.
func bindOptional(ctx contractshttp.Context, dst any) error {
	r := ctx.Request().Origin()
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return nil
	}
	return bind(ctx, dst)
}

// bind decodes strictly (unknown fields are a 422) and rejects NUL bytes and invalid UTF-8 in any text field.
func bind(ctx contractshttp.Context, dst any) error {
	if err := core.Bind(ctx, dst); err != nil {
		return err
	}
	return clean.Struct(dst)
}

func routeUUID(ctx contractshttp.Context, name, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Request().Route(name))
	if err != nil {
		return uuid.Nil, core.ErrNotFound(what)
	}
	return id, nil
}

// viewer is the employee behind the signed-in login. Audience rules and every social action use it.
type viewer struct {
	TenantID     uuid.UUID
	UserID       uuid.UUID
	EmployeeID   *uuid.UUID
	EntityID     *uuid.UUID
	DepartmentID *uuid.UUID
	Name         string
}

func loadViewer(ctx context.Context, db core.DBTX, p *core.Principal) (viewer, error) {
	v := viewer{TenantID: p.TenantID, UserID: p.UserID, EntityID: p.EntityID, Name: p.Name}
	var id, ent uuid.UUID
	var dept *uuid.UUID
	err := db.QueryRowContext(ctx, `SELECT id, entity_id, department_id FROM employees WHERE tenant_id=$1 AND user_id=$2`, p.TenantID, p.UserID).Scan(&id, &ent, &dept)
	if errors.Is(err, sql.ErrNoRows) {
		return v, nil
	}
	if err != nil {
		return v, core.ErrInternal(err)
	}
	v.EmployeeID, v.EntityID, v.DepartmentID = &id, &ent, dept
	return v, nil
}

// needEmployee returns the viewer's employee id or a 403: writes in the social features act as an employee.
func (v viewer) needEmployee() (uuid.UUID, error) {
	if v.EmployeeID == nil {
		return uuid.Nil, core.ErrForbidden("Your account is not linked to an employee record")
	}
	return *v.EmployeeID, nil
}

// audienceSQL returns the SQL boolean that tells whether the row aliased `alias` (with columns tenant_id and id)
// is visible to a viewer with entity $entPh and department $deptPh. table and key are static identifiers.
func audienceSQL(table, key, alias, entPh, deptPh string) string {
	base := `FROM ` + table + ` au WHERE au.tenant_id=` + alias + `.tenant_id AND au.` + key + `=` + alias + `.id`
	return `(NOT EXISTS (SELECT 1 ` + base + `) OR EXISTS (SELECT 1 ` + base + ` AND (au.entity_id=` + entPh + `::uuid OR au.department_id IN (SELECT department_ancestors(` + deptPh + `::uuid)))))`
}

// audienceUsers returns the login ids of the employees an item is addressed to.
func audienceUsers(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, table, key string) ([]uuid.UUID, error) {
	rows, err := db.QueryContext(ctx, `SELECT e.user_id FROM employees e WHERE e.tenant_id=$1 AND e.user_id IS NOT NULL AND e.status IN ('active','on_leave','notice','onboarding')
		AND (NOT EXISTS (SELECT 1 FROM `+table+` a WHERE a.tenant_id=$1 AND a.`+key+`=$2)
		  OR EXISTS (SELECT 1 FROM `+table+` a WHERE a.tenant_id=$1 AND a.`+key+`=$2 AND (a.entity_id=e.entity_id OR a.department_id IN (SELECT department_ancestors(e.department_id)))))`, tenant, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var u uuid.UUID
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func uuidSet(ids []string) ([]uuid.UUID, error) {
	seen := map[uuid.UUID]bool{}
	out := make([]uuid.UUID, 0, len(ids))
	for _, s := range ids {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, err
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

func uuidArrayLit(ids []uuid.UUID) string {
	var sb strings.Builder
	sb.WriteByte('{')
	for i, id := range ids {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(id.String())
	}
	sb.WriteByte('}')
	return sb.String()
}

// Audience is the entity and department targeting of an item (empty = everyone).
type Audience struct {
	EntityIDs     []string `json:"entity_ids" validate:"max=50,dive,uuid"`
	DepartmentIDs []string `json:"department_ids" validate:"max=50,dive,uuid"`
}

// setAudience replaces the audience rows of an item. table and key are static identifiers.
func setAudience(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, table, key string, a Audience) error {
	ents, err := uuidSet(a.EntityIDs)
	if err != nil {
		return core.ErrValidation(map[string]string{"audience.entity_ids": "must be entity ids"})
	}
	depts, err := uuidSet(a.DepartmentIDs)
	if err != nil {
		return core.ErrValidation(map[string]string{"audience.department_ids": "must be department ids"})
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM `+table+` WHERE tenant_id=$1 AND `+key+`=$2`, tenant, id); err != nil {
		return core.ErrInternal(err)
	}
	if len(ents) > 0 {
		if _, err := db.ExecContext(ctx, `INSERT INTO `+table+` (tenant_id, `+key+`, entity_id) SELECT $1, $2, x FROM unnest($3::uuid[]) AS x`, tenant, id, uuidArrayLit(ents)); err != nil {
			if core.IsFKViolation(err) {
				return core.ErrValidation(map[string]string{"audience.entity_ids": "contains an unknown entity"})
			}
			return core.ErrInternal(err)
		}
	}
	if len(depts) > 0 {
		if _, err := db.ExecContext(ctx, `INSERT INTO `+table+` (tenant_id, `+key+`, department_id) SELECT $1, $2, x FROM unnest($3::uuid[]) AS x`, tenant, id, uuidArrayLit(depts)); err != nil {
			if core.IsFKViolation(err) {
				return core.ErrValidation(map[string]string{"audience.department_ids": "contains an unknown department"})
			}
			return core.ErrInternal(err)
		}
	}
	return nil
}

// audiencesFor loads the audience of many items in one query.
func audiencesFor(ctx context.Context, db core.DBTX, tenant uuid.UUID, ids []uuid.UUID, table, key string) (map[uuid.UUID]Audience, error) {
	out := map[uuid.UUID]Audience{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT `+key+`, entity_id, department_id FROM `+table+` WHERE tenant_id=$1 AND `+key+` = ANY($2::uuid[])`, tenant, uuidArrayLit(ids))
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var e, d *uuid.UUID
		if err := rows.Scan(&id, &e, &d); err != nil {
			return nil, core.ErrInternal(err)
		}
		a := out[id]
		if e != nil {
			a.EntityIDs = append(a.EntityIDs, e.String())
		}
		if d != nil {
			a.DepartmentIDs = append(a.DepartmentIDs, d.String())
		}
		out[id] = a
	}
	if err := rows.Err(); err != nil {
		return nil, core.ErrInternal(err)
	}
	for _, id := range ids {
		a := out[id]
		if a.EntityIDs == nil {
			a.EntityIDs = []string{}
		}
		if a.DepartmentIDs == nil {
			a.DepartmentIDs = []string{}
		}
		out[id] = a
	}
	return out, nil
}

func readMinutes(body string) int {
	words := len(strings.Fields(body))
	m := (words + 199) / 200
	if m < 1 {
		return 1
	}
	if m > 120 {
		return 120
	}
	return m
}

type authorOut struct {
	ID    *uuid.UUID `json:"id"`
	Name  string     `json:"name"`
	Title *string    `json:"title"`
}
