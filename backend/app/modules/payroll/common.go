package payroll

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/payengine"
)

// Run statuses (server-side state machine).
const (
	StatusDraft      = "draft"
	StatusCalculated = "calculated"
	StatusSubmitted  = "submitted"
	StatusApproved   = "approved"
	StatusPaid       = "paid"
	StatusReversed   = "reversed"
)

// transitions lists every allowed status change. Anything else is a 409.
//
//	draft -> calculated                     calculate
//	calculated -> calculated | draft | submitted   recalculate | input edited (stale) | submit
//	submitted -> approved | draft           approve | reject
//	approved -> paid | reversed             pay | reverse
//	paid -> reversed                        reverse
var transitions = map[string][]string{
	StatusDraft:      {StatusCalculated},
	StatusCalculated: {StatusCalculated, StatusDraft, StatusSubmitted},
	StatusSubmitted:  {StatusApproved, StatusDraft},
	StatusApproved:   {StatusPaid, StatusReversed},
	StatusPaid:       {StatusReversed},
	StatusReversed:   {},
}

// ValidTransition reports whether a run may move from one status to another.
func ValidTransition(from, to string) bool {
	for _, t := range transitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

var periodRe = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)

// ValidPeriod reports whether s is a YYYY-MM period.
func ValidPeriod(s string) bool { return periodRe.MatchString(s) }

// periodBounds returns the first and last calendar day of a YYYY-MM period (UTC dates).
func periodBounds(period string) (start, end time.Time, err error) {
	if !ValidPeriod(period) {
		return start, end, fmt.Errorf("period %q must be YYYY-MM", period)
	}
	y, _ := strconv.Atoi(period[:4])
	m, _ := strconv.Atoi(period[5:])
	start = time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
	end = start.AddDate(0, 1, -1)
	return start, end, nil
}

// payDateFor places the pay day inside the period month (clamped to the month length).
func payDateFor(period string, payDay int) (time.Time, error) {
	start, end, err := periodBounds(period)
	if err != nil {
		return time.Time{}, err
	}
	d := payDay
	if d < 1 {
		d = 1
	}
	if d > end.Day() {
		d = end.Day()
	}
	return time.Date(start.Year(), start.Month(), d, 0, 0, 0, 0, time.UTC), nil
}

func notFound(what string) error { return core.ErrNotFound(what) }

func pathID(ctx contractshttp.Context, name, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Request().Route(name))
	if err != nil {
		return uuid.Nil, notFound(what)
	}
	return id, nil
}

func actor(ctx contractshttp.Context) *core.Principal { return core.PrincipalFrom(ctx) }

// scopeSQL builds the entity scope fragment for a permission. ok=false means deny.
func scopeSQL(ctx context.Context, perm, entityCol string, argStart int) (string, []any, bool) {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return "FALSE", nil, false
	}
	sc, ok := p.ScopeFor(perm)
	if !ok {
		return "FALSE", nil, false
	}
	w, a := sc.SQL("", entityCol, argStart)
	return w, a, true
}

// scopeAllowsEntity reports whether the principal's grant of perm covers the entity.
func scopeAllowsEntity(ctx context.Context, perm string, entityID uuid.UUID) bool {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return false
	}
	sc, ok := p.ScopeFor(perm)
	if !ok {
		return false
	}
	if sc.Kind == core.ScopeGroup {
		return true
	}
	if sc.Kind == core.ScopeEntity {
		for _, e := range sc.Entities {
			if e == entityID {
				return true
			}
		}
	}
	return false
}

func internal(err error) error { return core.ErrInternal(err) }

func validation(field, msg string) error {
	return core.ErrValidation(map[string]string{field: msg})
}

// engineErr maps payengine errors to API errors (README "Notes for the module agent").
func engineErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, payengine.ErrSelfApproval):
		return core.ErrForbidden("a payroll run cannot be approved by the people who prepared it (maker-checker)")
	case errors.Is(err, payengine.ErrIdempotencyConflict):
		return core.ErrConflict("idempotency key was already used for a different payout")
	case errors.Is(err, payengine.ErrBankOnHold):
		return core.ErrConflict("a bank account on hold cannot be paid yet").WithDetail("code", "bank_on_hold")
	case errors.Is(err, payengine.ErrInvalidInput), errors.Is(err, payengine.ErrCurrencyMismatch), errors.Is(err, payengine.ErrNoRules), errors.Is(err, payengine.ErrNotEmployedInPeriod):
		return core.ErrValidation(map[string]string{"run": core.Truncate(err.Error(), 300)})
	}
	return internal(err)
}

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// like builds an escaped ILIKE pattern.
func like(s string) string { return "%" + core.EscapeLike(strings.TrimSpace(s)) + "%" }

func yearRange(y string) (string, string, bool) {
	if len(y) != 4 {
		return "", "", false
	}
	if _, err := strconv.Atoi(y); err != nil {
		return "", "", false
	}
	return y + "-01", y + "-12", true
}

func moneyOut(m payengine.Money) int64 { return m.Minor }

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func shortID(id uuid.UUID) string { return strings.ReplaceAll(id.String(), "-", "")[:8] }

// dbFor returns the request's database handle. It is a variable so query-count tests can wrap it.
var dbFor = func(ctx context.Context) core.DBTX { return core.DBFor(ctx) }
