package assets

// api.go lists the read functions other modules may call (docs/CROSS-MODULE.md rule 2):
//
//	DevicesForEmployee(ctx, db, tenantID, employeeID) ([]DeviceOut, error)   devices an employee currently holds
//	OpenDeviceCount(ctx, db, tenantID, employeeID) (int, error)              how many devices an employee holds
//
// Writes to assets happen only through the HTTP API of this module or the asset.* events.

import (
	"context"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// OpenDeviceCount returns the number of devices an employee currently holds.
func OpenDeviceCount(ctx context.Context, db core.DBTX, tenant, employeeID uuid.UUID) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT count(*) FROM assets WHERE tenant_id=$1 AND assigned_employee_id=$2`, tenant, employeeID).Scan(&n)
	return n, err
}
