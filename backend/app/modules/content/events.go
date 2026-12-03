package content

import (
	"context"
	"sync"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/content/notify"
)

var subscribeOnce sync.Once

// subscribe wires the notification fan-out. Handlers run inside the emitting transaction, are idempotent per
// event (one notification per delivery) and only write through core.Notify.
//
// leave.approved and expense.approved are intentionally NOT handled here: their owning modules notify the
// requester themselves, and a second notification would be a duplicate.
func subscribe() {
	subscribeOnce.Do(func() {
		core.Subscribe("asset.assigned", toEmployee("asset.assigned", "A device was assigned to you", "Please confirm you received it.", "/devices", "asset_tag"))
		core.Subscribe("asset.returned", toEmployee("asset.returned", "Device return recorded", "Thank you for returning your equipment.", "/devices", "asset_tag"))
		core.Subscribe("course.assigned", toEmployee("course.assigned", "A new course was assigned to you", "Open Learning to start.", "/learning", ""))
		core.Subscribe("expense.paid", toEmployee("expense.paid", "Your expense claim was paid", "The payout is on its way.", "/expenses", ""))
		core.Subscribe("payroll.run.paid", payrollPaid)
	})
}

func payloadUUID(e core.DomainEvent, key string) (uuid.UUID, bool) {
	switch v := e.Payload[key].(type) {
	case string:
		id, err := uuid.Parse(v)
		return id, err == nil
	case uuid.UUID:
		return v, true
	}
	return uuid.Nil, false
}

func toEmployee(kind, title, body, link, detailKey string) core.EventHandler {
	return func(ctx context.Context, db core.DBTX, tenant uuid.UUID, e core.DomainEvent) error {
		emp, ok := payloadUUID(e, "employee_id")
		if !ok {
			return nil
		}
		t := title
		if s, ok := e.Payload[detailKey].(string); ok && s != "" {
			t += ": " + truncate(s, 60)
		}
		_, err := notify.ToEmployees(ctx, db, tenant, []uuid.UUID{emp}, notify.Message{Kind: kind, Title: t, Body: body, Link: link})
		return err
	}
}

func payrollPaid(ctx context.Context, db core.DBTX, tenant uuid.UUID, e core.DomainEvent) error {
	ent, ok := payloadUUID(e, "entity_id")
	var entity *uuid.UUID
	if ok {
		entity = &ent
	} else if e.EntityID != nil {
		entity = e.EntityID
	}
	if entity == nil {
		return nil
	}
	_, err := notify.ToEntityEmployees(ctx, db, tenant, entity, notify.Message{Kind: "payroll.run.paid", Title: "Your payslip is ready", Body: "Salary has been paid for this period.", Link: "/payslips"})
	return err
}
