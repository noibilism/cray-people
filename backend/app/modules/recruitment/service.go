package recruitment

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

const (
	permRead  = "recruit:read"
	permWrite = "recruit:write"
)

// opt is a tri-state JSON field: absent, null (clear) or a value.
type opt[T any] struct {
	Set  bool
	Null bool
	V    T
}

func (o *opt[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if strings.TrimSpace(string(b)) == "null" {
		o.Null = true
		return nil
	}
	return json.Unmarshal(b, &o.V)
}

// adminScope derives the entity scope the caller's recruit:read grant allows.
func adminScope(ctx contractshttp.Context) (core.Scope, error) {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return core.Scope{}, core.ErrUnauthenticated("Sign in to continue")
	}
	s, ok := p.ScopeFor(permRead)
	if !ok {
		return core.Scope{}, core.ErrForbidden("You do not have permission to do that")
	}
	return s, nil
}

// vacancyScope is a SQL fragment limiting vacancies to the scope: group wide vacancies
// (no entity) are visible to everyone with the permission.
func (q *qb) vacancyScope(s core.Scope, entityCol string) string {
	if s.Kind == core.ScopeGroup {
		return "TRUE"
	}
	frag, a := s.SQL("", entityCol, len(q.args)+1)
	q.args = append(q.args, a...)
	return "(" + entityCol + " IS NULL OR " + frag + ")"
}

func routeUUID(ctx contractshttp.Context, name, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Request().Route(name))
	if err != nil {
		return uuid.Nil, core.ErrNotFound(what)
	}
	return id, nil
}

func parseDate(s string) (time.Time, error) { return time.Parse("2006-01-02", s) }

func audit(ctx context.Context, action, objType string, id uuid.UUID, entity *uuid.UUID, before, after, meta map[string]any) {
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: action, ObjectType: objType, ObjectID: id.String(), EntityID: entity, Before: before, After: after, Meta: meta})
}

// entityInScope reports whether an entity id is visible to the scope.
func entityInScope(s core.Scope, id *uuid.UUID) bool {
	if s.Kind == core.ScopeGroup || id == nil {
		return true
	}
	for _, e := range s.Entities {
		if e == *id {
			return true
		}
	}
	return false
}

// dbFor is the request transaction. Tests wrap it to count the module's queries.
var dbFor = func(ctx context.Context) core.DBTX { return core.DBFor(ctx) }
