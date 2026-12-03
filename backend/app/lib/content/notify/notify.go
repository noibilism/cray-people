// Package notify is the notification fan-out helper used by domain events and by content features
// (policy reminders, news, device assignments). It writes only through core.Notify, so every row is
// created by core's own code path inside the caller's tenant transaction.
package notify

import (
	"context"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// Message is one notification to deliver.
type Message struct {
	Kind  string // for example "asset.assigned"
	Title string
	Body  string
	Link  string // internal path only, for example "/devices"
}

// ToUsers delivers msg to each distinct user id and returns how many were notified.
func ToUsers(ctx context.Context, userIDs []uuid.UUID, msg Message) (int, error) {
	seen := make(map[uuid.UUID]struct{}, len(userIDs))
	n := 0
	for _, u := range userIDs {
		if u == uuid.Nil {
			continue
		}
		if _, dup := seen[u]; dup {
			continue
		}
		seen[u] = struct{}{}
		if err := core.Notify(ctx, u, msg.Kind, msg.Title, msg.Body, msg.Link); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func collect(ctx context.Context, db core.DBTX, q string, args ...any) ([]uuid.UUID, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ToEmployees delivers msg to the login accounts of the given employees.
func ToEmployees(ctx context.Context, db core.DBTX, tenant uuid.UUID, employeeIDs []uuid.UUID, msg Message) (int, error) {
	if len(employeeIDs) == 0 {
		return 0, nil
	}
	users, err := collect(ctx, db, `SELECT user_id FROM employees WHERE tenant_id=$1 AND id = ANY($2::uuid[]) AND user_id IS NOT NULL`, tenant, uuidArray(employeeIDs))
	if err != nil {
		return 0, err
	}
	return ToUsers(ctx, users, msg)
}

// UsersWithPermission lists active users holding perm through any role. When entityID is given, an
// entity scoped grant only counts for that entity; group wide grants always count.
func UsersWithPermission(ctx context.Context, db core.DBTX, tenant uuid.UUID, perm string, entityID *uuid.UUID) ([]uuid.UUID, error) {
	return collect(ctx, db, `SELECT DISTINCT u.id FROM users u
		JOIN user_roles ur ON ur.tenant_id=u.tenant_id AND ur.user_id=u.id
		JOIN role_permissions rp ON rp.tenant_id=ur.tenant_id AND rp.role_id=ur.role_id AND rp.perm=$2
		WHERE u.tenant_id=$1 AND u.status='active' AND ($3::uuid IS NULL OR ur.entity_id IS NULL OR ur.entity_id=$3::uuid)`, tenant, perm, entityID)
}

// ToPermission delivers msg to everyone who holds perm (see UsersWithPermission).
func ToPermission(ctx context.Context, db core.DBTX, tenant uuid.UUID, perm string, entityID *uuid.UUID, msg Message) (int, error) {
	users, err := UsersWithPermission(ctx, db, tenant, perm, entityID)
	if err != nil {
		return 0, err
	}
	return ToUsers(ctx, users, msg)
}

// ToEntityEmployees delivers msg to every active employee login of an entity (nil = whole tenant).
func ToEntityEmployees(ctx context.Context, db core.DBTX, tenant uuid.UUID, entityID *uuid.UUID, msg Message) (int, error) {
	users, err := collect(ctx, db, `SELECT user_id FROM employees WHERE tenant_id=$1 AND user_id IS NOT NULL AND status IN ('active','on_leave','notice','onboarding')
		AND ($2::uuid IS NULL OR entity_id=$2::uuid)`, tenant, entityID)
	if err != nil {
		return 0, err
	}
	return ToUsers(ctx, users, msg)
}

func uuidArray(ids []uuid.UUID) string {
	s := "{"
	for i, id := range ids {
		if i > 0 {
			s += ","
		}
		s += id.String()
	}
	return s + "}"
}
