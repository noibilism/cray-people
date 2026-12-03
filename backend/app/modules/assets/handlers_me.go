package assets

import (
	"context"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/content/notify"
)

// DeviceOut is what an employee sees of a device assigned to them (no purchase or cost data).
type DeviceOut struct {
	ID             uuid.UUID  `json:"id"`
	AssetTag       string     `json:"asset_tag"`
	Name           string     `json:"name"`
	Type           string     `json:"type"`
	Make           string     `json:"make"`
	Model          string     `json:"model"`
	Serial         *string    `json:"serial"`
	Condition      string     `json:"condition"`
	Status         string     `json:"status"`
	WarrantyEnd    *string    `json:"warranty_end"`
	IssuedAt       time.Time  `json:"issued_at"`
	Acknowledged   bool       `json:"acknowledged"`
	AcknowledgedAt *time.Time `json:"acknowledged_at"`
	OpenIssues     int        `json:"open_issues"`
}

// MyDevices handles GET /me/devices.
func MyDevices(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	db := core.DBFor(ctx)
	emp, err := EmployeeIDForUser(ctx, db, p.TenantID, p.UserID)
	if err != nil {
		// a login without an employee record simply has no devices
		return core.OK(ctx, []DeviceOut{})
	}
	out, err := DevicesForEmployee(ctx, db, p.TenantID, emp)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, out)
}

// DevicesForEmployee lists the devices an employee currently holds (also used by other modules).
func DevicesForEmployee(ctx context.Context, db core.DBTX, tenant, employeeID uuid.UUID) ([]DeviceOut, error) {
	rows, err := db.QueryContext(ctx, `SELECT a.id, a.asset_tag, a.type, a.make, a.model, a.serial, a.condition, to_char(a.warranty_end,'YYYY-MM-DD'),
		s.assigned_at, s.acknowledged_at,
		(SELECT count(*) FROM asset_issues i WHERE i.tenant_id=a.tenant_id AND i.asset_id=a.id AND i.status='open')
		FROM asset_assignments s JOIN assets a ON a.tenant_id=s.tenant_id AND a.id=s.asset_id
		WHERE s.tenant_id=$1 AND s.employee_id=$2 AND s.returned_at IS NULL ORDER BY s.assigned_at DESC, a.id`, tenant, employeeID)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	out := []DeviceOut{}
	for rows.Next() {
		var d DeviceOut
		if err := rows.Scan(&d.ID, &d.AssetTag, &d.Type, &d.Make, &d.Model, &d.Serial, &d.Condition, &d.WarrantyEnd, &d.IssuedAt, &d.AcknowledgedAt, &d.OpenIssues); err != nil {
			return nil, core.ErrInternal(err)
		}
		d.Name = deviceName(d.Make, d.Model, d.Type)
		d.Acknowledged = d.AcknowledgedAt != nil
		d.Status = "ack_pending"
		if d.Acknowledged {
			d.Status = "acknowledged"
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func deviceName(make_, model, typ string) string {
	switch {
	case make_ != "" && model != "":
		return make_ + " " + model
	case model != "":
		return model
	case make_ != "":
		return make_
	}
	return typ
}

// MyDeviceAcknowledge handles POST /me/devices/{id}/acknowledge (idempotent).
func MyDeviceAcknowledge(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeID(ctx, "Device")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	emp, err := EmployeeIDForUser(ctx, db, p.TenantID, p.UserID)
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("Device"))
	}
	already, err := Acknowledge(ctx, db, p.TenantID, p.UserID, emp, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	devs, err := DevicesForEmployee(ctx, db, p.TenantID, emp)
	if err != nil {
		return core.Fail(ctx, err)
	}
	for _, d := range devs {
		if d.ID == id {
			return core.JSON(ctx, 200, map[string]any{"data": d, "already_acknowledged": already})
		}
	}
	return core.Fail(ctx, core.ErrNotFound("Device"))
}

type issueReq struct {
	Kind        string `json:"kind" validate:"required,oneof=fault damaged lost stolen"`
	Description string `json:"description" validate:"required,notblank,max=1000"`
}

// MyDeviceReportIssue handles POST /me/devices/{id}/report-issue.
func MyDeviceReportIssue(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	id, err := routeID(ctx, "Device")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req issueReq
	if err := bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	emp, err := EmployeeIDForUser(ctx, db, p.TenantID, p.UserID)
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("Device"))
	}
	x, err := ReportIssue(ctx, db, p.TenantID, p.UserID, emp, id, req.Kind, req.Description)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var entity uuid.UUID
	if err := db.QueryRowContext(ctx, `SELECT entity_id FROM assets WHERE tenant_id=$1 AND id=$2`, p.TenantID, id).Scan(&entity); err == nil {
		_, _ = notify.ToPermission(ctx, db, p.TenantID, "assets:manage", &entity, notify.Message{
			Kind: "asset.issue", Title: "Device issue reported: " + x.AssetTag, Body: p.Name + " reported a " + req.Kind + " issue.", Link: "/admin/assets"})
	}
	return core.Created(ctx, x)
}
