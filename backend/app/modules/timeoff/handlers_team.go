package timeoff

import (
	"strings"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

// TeamRequests handles GET /team/leave/requests: leave of the caller's direct reports (default: pending).
func TeamRequests(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	me, err := employeeByUser(ctx, core.DBFor(ctx), p.TenantID, p.UserID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if me == nil {
		return core.PageReply(ctx, []*requestOut{}, core.PageInfo{Limit: pq.Limit})
	}
	f := &reqFilter{}
	f.b.and("r.tenant_id = %s", p.TenantID)
	f.b.and("e.manager_id = %s", me.ID)
	if ctx.Request().Query("status") == "" {
		f.b.and("r.status = %s", "pending")
		f.ascending = true
	} else if err := addCommonFilters(ctx, &f.b); err != nil {
		return core.Fail(ctx, err)
	}
	items, info, err := listRequests(ctx, core.DBFor(ctx), p.TenantID, f, pq)
	if err != nil {
		return core.Fail(ctx, asApp(err))
	}
	return core.PageReply(ctx, items, info)
}

type approveReq struct {
	Note   string `json:"note" validate:"max=500"`
	Reason string `json:"reason" validate:"max=500"` // the web app sends {reason} for approve and reject alike
}

type rejectReq struct {
	Reason string `json:"reason" validate:"required,notblank,max=500"`
}

// TeamApprove handles POST /team/leave/requests/{id}/approve.
func TeamApprove(ctx contractshttp.Context) contractshttp.Response { return decide(ctx, true, false) }

// TeamReject handles POST /team/leave/requests/{id}/reject.
func TeamReject(ctx contractshttp.Context) contractshttp.Response { return decide(ctx, false, false) }

// AdminApprove handles POST /admin/leave/requests/{id}/approve (HR override).
func AdminApprove(ctx contractshttp.Context) contractshttp.Response { return decide(ctx, true, true) }

// AdminReject handles POST /admin/leave/requests/{id}/reject (HR override).
func AdminReject(ctx contractshttp.Context) contractshttp.Response { return decide(ctx, false, true) }

// decide is the shared approve and reject path. Manager mode is limited to the caller's direct reports;
// admin mode to the entities of the caller's timeoff:manage grant. Nobody decides their own request.
func decide(ctx contractshttp.Context, approve, admin bool) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Leave request"))
	}
	var note string
	if approve {
		var req approveReq
		if ctx.Request().Origin().ContentLength != 0 {
			if err := core.Bind(ctx, &req); err != nil {
				return core.Fail(ctx, err)
			}
		}
		note = strings.TrimSpace(req.Note)
		if note == "" {
			note = strings.TrimSpace(req.Reason)
		}
	} else {
		var req rejectReq
		if err := core.Bind(ctx, &req); err != nil {
			return core.Fail(ctx, err)
		}
		note = strings.TrimSpace(req.Reason)
	}
	db := core.DBFor(ctx)
	me, err := employeeByUser(ctx, db, p.TenantID, p.UserID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	l, err := lockRequest(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if l == nil {
		return core.Fail(ctx, core.ErrNotFound("Leave request"))
	}
	role := "manager"
	if admin {
		role = "admin"
		sc, okp := p.ScopeFor("timeoff:manage")
		if !okp || !sc.Allows(p.UserID, entityPtr(l.EntityID), false) {
			return core.Fail(ctx, core.ErrNotFound("Leave request"))
		}
	} else if me == nil || l.ManagerID == nil || *l.ManagerID != me.ID {
		return core.Fail(ctx, core.ErrNotFound("Leave request"))
	}
	if (me != nil && l.EmployeeID == me.ID) || (l.EmpUserID != nil && *l.EmpUserID == p.UserID) {
		return core.Fail(ctx, core.ErrForbidden("You cannot decide your own leave request"))
	}
	before := l.Status
	if approve {
		err = decideApprove(ctx, db, p.TenantID, l, p.UserID, role, note, today())
	} else {
		err = decideReject(ctx, db, p.TenantID, l, p.UserID, role, note)
	}
	if err != nil {
		return core.Fail(ctx, asApp(err))
	}
	action, status := "timeoff.request.reject", "rejected"
	if approve {
		action, status = "timeoff.request.approve", "approved"
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: action, ObjectType: "leave_request", ObjectID: id.String(), EntityID: entityPtr(l.EntityID),
		Before: map[string]any{"status": before}, After: map[string]any{"status": status, "decided_as": role, "note": note}})
	if approve {
		eid := l.EntityID
		actor := p.UserID
		if err := core.Emit(ctx, db, p.TenantID, core.DomainEvent{Name: "leave.approved", EntityID: &eid, ObjectType: "leave_request", ObjectID: id, ActorID: &actor,
			Payload:        map[string]any{"employee_id": l.EmployeeID.String(), "request_id": id.String(), "from": fmtDate(l.Start), "to": fmtDate(l.End), "days": l.Days.Float()},
			IdempotencyKey: "leave.approved:" + id.String()}); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	if l.EmpUserID != nil {
		title := "Your leave request was " + status
		body := l.TypeName + " " + fmtDate(l.Start) + " to " + fmtDate(l.End)
		if note != "" {
			body += ". " + note
		}
		_ = core.Notify(ctx, *l.EmpUserID, "leave."+status, title, body, "/time-off")
	}
	o, err := requestByID(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, o)
}

var _ = uuid.Nil
