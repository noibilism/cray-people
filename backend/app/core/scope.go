package core

import (
	"fmt"
	"sort"

	"github.com/google/uuid"
)

// ScopeKind is how widely a principal may see employee-owned rows.
type ScopeKind string

const (
	ScopeSelf   ScopeKind = "self"    // only own rows
	ScopeReport ScopeKind = "reports" // own rows and direct reports
	ScopeEntity ScopeKind = "entity"  // rows of specific entities
	ScopeGroup  ScopeKind = "group"   // every row of the tenant
)

// Scope is passed to repository functions; repos enforce it in SQL, never in handlers.
type Scope struct {
	Kind     ScopeKind
	UserID   uuid.UUID
	Entities []uuid.UUID // for ScopeEntity
}

// SelfScope scopes to the principal's own rows.
func SelfScope(p *Principal) Scope { return Scope{Kind: ScopeSelf, UserID: p.UserID} }

// ReportsScope scopes to the principal and the people who report to them directly.
func ReportsScope(p *Principal) Scope { return Scope{Kind: ScopeReport, UserID: p.UserID} }

// ScopeFor derives the scope an admin permission grants: group when any role
// grants it tenant wide, otherwise the union of entities it is limited to.
// With no grant it returns ok=false: the caller must deny.
func (p *Principal) ScopeFor(perm string) (Scope, bool) {
	g := p.grants[perm]
	if g == nil {
		return Scope{}, false
	}
	if g.Group {
		return Scope{Kind: ScopeGroup, UserID: p.UserID}, true
	}
	ents := make([]uuid.UUID, 0, len(g.Entities))
	for e := range g.Entities {
		ents = append(ents, e)
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].String() < ents[j].String() })
	return Scope{Kind: ScopeEntity, UserID: p.UserID, Entities: ents}, true
}

// SQL returns a WHERE fragment (without "WHERE"/"AND") and its arguments.
//
//	userCol   column holding the owning users.id (for example "t.user_id")
//	entityCol column holding the entity id ("" if the table has none)
//	argStart  the next free placeholder number ($n)
//
// ScopeGroup yields "TRUE". It never concatenates values into SQL.
func (s Scope) SQL(userCol, entityCol string, argStart int) (string, []any) {
	switch s.Kind {
	case ScopeGroup:
		return "TRUE", nil
	case ScopeSelf:
		return fmt.Sprintf("%s = $%d", userCol, argStart), []any{s.UserID}
	case ScopeReport:
		return fmt.Sprintf("(%s = $%d OR %s IN (SELECT id FROM users WHERE manager_user_id = $%d))", userCol, argStart, userCol, argStart), []any{s.UserID}
	case ScopeEntity:
		if entityCol == "" || len(s.Entities) == 0 {
			return "FALSE", nil
		}
		ids := make([]string, len(s.Entities))
		for i, e := range s.Entities {
			ids[i] = e.String()
		}
		return fmt.Sprintf("%s = ANY($%d::uuid[])", entityCol, argStart), []any{"{" + joinComma(ids) + "}"}
	}
	return "FALSE", nil // fail closed
}

// Allows reports whether the scope can see a row owned by userID in entityID.
// It is for in-memory checks after a fetch; prefer SQL for lists.
func (s Scope) Allows(userID uuid.UUID, entityID *uuid.UUID, isDirectReport bool) bool {
	switch s.Kind {
	case ScopeGroup:
		return true
	case ScopeSelf:
		return userID == s.UserID
	case ScopeReport:
		return userID == s.UserID || isDirectReport
	case ScopeEntity:
		if entityID == nil {
			return false
		}
		for _, e := range s.Entities {
			if e == *entityID {
				return true
			}
		}
	}
	return false
}

func joinComma(s []string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += ","
		}
		out += v
	}
	return out
}
