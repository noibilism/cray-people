# Lifecycle module (`app/modules/lifecycle`)

Onboarding and offboarding: templates, one case per employee with a task checklist, asset recovery, exit interview, final pay flag and the 90 day retention job. It never writes people, assets or payroll tables: it reacts to events and calls the exported read functions of `integrations`.

## Endpoints versus the contract
All endpoints in `docs/API-CONTRACT.md` section "Onboarding and offboarding" are implemented (written from the code, authoritative). Additions: `GET /admin/offboarding` (the list the frontend was missing), `POST /admin/offboarding/{id}/final-pay|exit-interview|handover`, `POST /me/onboarding/tasks/{taskId}/complete` (the page assumed it), and the manager routes `/team/onboarding*`. Admin routes need `lifecycle:manage`; `/me` any signed in user; `/team` the manager grant.

## Tables (migrations 950 and 960)
- `lifecycle_templates`, `lifecycle_template_tasks` (950): per kind (onboarding, offboarding); one default per kind (partial unique index). Tasks carry `key`, `owner_role` (hr, it, manager, employee, finance), `task_type` (manual, provisioning, document, asset), optional `provider`, `due_offset_days` (from the start date or last day) and `depends_on` keys. The built in "Standard onboarding" (10 tasks) and "Standard offboarding" (7 tasks) are created per tenant on first use or by the seed.
- `lifecycle_cases` (960, sensitive RLS: platform and impersonation realms are denied): kind, employee, status (active, completed, cancelled), anchor date, reason, `access_status` (scheduled, revoking, revoked), handover JSON, final pay (status flagged, ready, paid, currency, minor units, notes), exit interview (status, time, notes), `retention_until` (last day plus 90 days), `purged_at`. One active case per employee and kind (partial unique index).
- `lifecycle_tasks` (960): a snapshot of the template per case, so later template edits do not rewrite history. `auto` marks tasks completed by an event.
- `lifecycle_asset_holdings` (960): devices per employee kept from `asset.assigned` and `asset.returned` events (the assets module owns the asset records; no cross module reads).

## Behaviour
- `employee.hired`: opens the onboarding case from the default template (due dates from the start date) and emits `provisioning.requested` (joiner). Replays are no ops.
- `employee.terminated` (people's terminate flow) and `POST /admin/offboarding`: open the offboarding case (the second finds it and answers 409 on the endpoint). Starting also emits `offboarding.started` and `provisioning.requested` (leaver). `employee.terminated` cancels an open onboarding case.
- Task completion: `lifecycle:manage` on the admin route, plus `assets:manage` or `integrations:manage` for IT tasks and one of `payroll:run|approve|pay` for finance tasks; the employee completes their own tasks on `/me`, the line manager manager owned tasks of a direct report on `/team`. Dependencies must be done first (409 with the waiting task names). A denied completion is audited.
- Auto completion (`syncCase`, run after any relevant event): asset tasks complete when a device is held (onboarding) or all recorded devices are back (offboarding; with no recorded device IT ticks it by hand); provisioning tasks complete when the matching joiner activate actions (per provider, or all) or the leaver suspend actions are done; a case closes itself and emits `lifecycle.case.completed` when every task is done.
- Revoke access: sets `access_status=revoked` at once, emits `provisioning.requested` (leaver, `immediate`) so the integrations worker suspends within one tick, and emits `offboarding.access_revoked`. The suspend and delete plan stays (17:00 on the last day, delete after 90 days) when nobody presses the button.
- Final pay: `flagged|ready|paid`, amount in minor units (needs `payroll:run`), emits `offboarding.final_pay.flagged` for payroll. Exit interview: scheduled, done (with notes) or declined; finishing ticks the checklist.
- Retention: `RunRetention` (every 6 hours from `StartJobs`) erases exit and final pay notes and the handover list 90 days after the last day, marks the case archived, audits it and emits `offboarding.retention.purged`. Idempotent.
- Handlers check that the employee exists before writing (a foreign key violation would poison the emitter's transaction) and ignore malformed payloads.

## Seeds (SeedOrder 950)
Per tenant: both default templates. Cray: 6 onboarding cases at different stages (the 5 people with status onboarding plus Tunde Bello, whose checklist drives the employee screen), 2 offboarding cases (one scheduled in 12 days with a device still out, a handover, a flagged final pay and a booked exit interview; one three days past the last day with access revoked, devices back, the interview done and final pay ready). The leaver plans are created through the real planner. Idempotent.

## Tests
`go test -race -cover ./app/modules/lifecycle/` (81.8 percent): templates CRUD, validation (cycles, unknown dependencies, duplicate keys, provider rules), 401 and 403 across every admin route for employee, manager and finance principals plus `/me` reachability, hire to case with dated tasks, owner role rules and dependency blocking, case completion, employee and manager routes (own tasks only, 404 for other people's cases), asset and provisioning events completing tasks, the full offboarding flow (start, plan, handover, exit interview, final pay, devices, revoke, worker, close, retention), final pay permission split, terminate and onboarding cancellation, bad payloads and unknown employees, badges, seeds, query count helper, a latency ratio check and benchmarks for the list and detail endpoints.

## Deviations and known gaps
- `POST /admin/offboarding` does not change the employee's status (people owns it). The person is put on notice when people terminates them, or when people subscribes to `offboarding.started` (see `docs/CORE-REQUESTS.md`).
- Revoke access marks the case and brings the suspend actions forward but does not lock the login by itself: that needs a core session revoke call (requested).
- Devices appear only after the assets module emits `asset.assigned` with `name` and `tag`; until then the panel is empty.
- Leaver tasks for people with no integration accounts have no provisioning actions: the "Remove app access" task stays open until IT completes it.
- Time zones: "today" for status labels is UTC.
