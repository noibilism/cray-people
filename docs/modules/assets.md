# Assets module (`app/modules/assets`)

Device inventory, assignment ledger, employee acknowledgement, issue reports, leaver recovery, CSV import and stocktakes. Migration `700_assets_inventory.sql`. Seed order: module seeder (deterministic, idempotent, batch inserts).

## Endpoints versus contract
All routes are listed under "Assets" in `API-CONTRACT.md`. Admin routes need `assets:manage` (entity scoped administrators only see and change devices, and hand devices to people, inside their scope via `core.Scope`). Employee routes (`/me/devices*`) are limited to the caller's own employee record and never return cost data. Every mutation writes an audit entry; assign, return, retire, repair, restore, lost and create take `Idempotency-Key`. Lists are cursor paged (limit max 100), `?page=N` additionally returns `page.total`.

## Tables
`assets`, `asset_assignments` (ledger, one open row per asset by partial unique index), `asset_history`, `asset_issues`, `asset_stocktakes`, `asset_stocktake_items`. All carry `tenant_id`, composite foreign keys, forced RLS (`enable_tenant_rls`), CHECKs on status and money (`bigint` minor units plus `char(3)` currency).

## State machine
`in_stock -> assigned | repair | retired | lost`, `assigned -> in_stock | repair | lost`, `repair -> in_stock | retired | lost`, `lost -> in_stock` (restore), `retired` is final. Enforced in the service under a row lock; illegal moves are 409. Concurrent assignment of one device: exactly one wins, the other gets 409.

## Events
Emits `asset.assigned` and `asset.returned` (`asset_id`, `employee_id`, `asset_tag`). Consumes `employee.terminated`: opens a recovery case when the leaver still holds devices and notifies `assets:manage`.

## Exported API
`assets.DevicesForEmployee(ctx, db, employeeID)`, `assets.OpenDeviceCount(...)` (used by content widgets and lifecycle).

## Seeds
Several hundred devices over laptops, phones, monitors and accessories across entities, all five statuses, two unreturned leaver cases, one finished and one running stocktake.

## Deviations from the frontend contract
See "Backend reconciliation, assets and content" in `FRONTEND-PAGES-DONE.md` (status `repair`, device status `ack_pending|acknowledged`, cursor list plus `summary`).

## Known gaps
- No depreciation or finance export. Purchase cost is stored and shown to `assets:manage` only.
- Issue reports are not linked to an external service desk.

## Needs from other modules
- lifecycle already reads `asset.assigned|returned`; nothing further required.
- Core: a per request query counter (see `CORE-REQUESTS.md`).
