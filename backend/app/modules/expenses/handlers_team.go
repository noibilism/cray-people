package expenses

import (
	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

func teamSurface(ctx contractshttp.Context) (surface, error) {
	emp, err := meEmployee(ctx)
	if err != nil {
		return surface{}, err
	}
	if emp == nil {
		return surface{}, core.ErrForbidden("Your account is not linked to an employee record")
	}
	return surface{kind: "team", emp: emp}, nil
}

// TeamList handles GET /team/expenses (direct reports' non-draft claims).
func TeamList(ctx contractshttp.Context) contractshttp.Response {
	s, err := teamSurface(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	f, err := parseFilter(ctx, nil, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return listClaims(ctx, s, f)
}

// TeamGet handles GET /team/expenses/{id}.
func TeamGet(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	s, err := teamSurface(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	d, err := detailFor(ctx, s, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, d)
}

// TeamReceiptGet handles GET /team/expenses/{id}/receipts/{rid}.
func TeamReceiptGet(ctx contractshttp.Context) contractshttp.Response {
	s, err := teamSurface(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return receiptFile(ctx, s)
}

// decide runs one approval action for a surface after the visibility check and row lock.
func decide(ctx contractshttp.Context, s surface, role roleKind, fn func(db core.DBTX, tenant uuid.UUID, a actor, l *locked) error) contractshttp.Response {
	id, err := routeID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	if _, ok, err := loadVisible(ctx, db, p.TenantID, s, id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	} else if !ok {
		return core.Fail(ctx, core.ErrNotFound("Expense claim"))
	}
	l, err := lockClaim(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := fn(db, p.TenantID, actorOf(ctx), l); err != nil {
		return core.Fail(ctx, err)
	}
	d, err := detailFor(ctx, s, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, d)
}

// TeamApprove handles POST /team/expenses/{id}/approve.
func TeamApprove(ctx contractshttp.Context) contractshttp.Response {
	s, err := teamSurface(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return decide(ctx, s, roleManager, func(db core.DBTX, t uuid.UUID, a actor, l *locked) error {
		return managerApprove(ctx, db, t, a, l)
	})
}

// TeamReject handles POST /team/expenses/{id}/reject {reason}.
func TeamReject(ctx contractshttp.Context) contractshttp.Response {
	var req reasonReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	s, err := teamSurface(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return decide(ctx, s, roleManager, func(db core.DBTX, t uuid.UUID, a actor, l *locked) error {
		return rejectClaim(ctx, db, t, a, l, roleManager, req.Reason)
	})
}

// TeamRequestInfo handles POST /team/expenses/{id}/request-info {message}.
func TeamRequestInfo(ctx contractshttp.Context) contractshttp.Response {
	var req messageReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	s, err := teamSurface(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return decide(ctx, s, roleManager, func(db core.DBTX, t uuid.UUID, a actor, l *locked) error {
		return requestInfo(ctx, db, t, a, l, roleManager, req.Message)
	})
}
