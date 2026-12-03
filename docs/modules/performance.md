# Performance module (`app/modules/performance`)

Review cycles with self, manager and calibration phases, goals and OKRs with alignment, reviews with a rating scale, a calibration grid with an append-only audit of rating changes, feedback with visibility rules, 1:1 meetings with notes private to the two people, completion statistics, and manager scope enforcement. Shared helpers (current employee, UUID params, PDF) live in `app/lib/talent`.

## Endpoints versus the contract
Everything in `docs/API-CONTRACT.md` section "Performance" is implemented; that section was rewritten from the code and is authoritative. Additions beyond the original contract: `GET /me/goals`, `GET /me/one-on-ones`, `GET /one-on-ones/{id}`, `POST /one-on-ones/{id}/notes`, `GET /team/goals`, `GET /team/feedback`, `GET|PATCH /admin/performance/cycles/{id}`, `POST /admin/performance/cycles/{id}/phase`, `GET /admin/performance/calibration/{id}/history`, and `?cycle=` plus a `history` array on `GET /me/performance`.

Guards: `/me/*` need a signed in user with an employee record (`core.Me`); `/team/*` need `team:access` and the join `employees.manager_id = caller` on every row; `/admin/performance/*` use `core.WithPerm(core.Admin(r), "performance:manage")` and honour entity scoped grants (rows outside the scope are 404). The 1:1 detail routes are signed in routes that authorise inside the handler: only the manager and the employee of that meeting can read or add notes, anyone else gets 404.

## Design
- **Cycles.** `draft` to `open` to `closed`; `phase` moves forward only (`self`, `manager`, `calibration`). Several cycles may be open at once (the QA suite opens its own while the seeded one is open). Opening creates a review row for every active, on leave or notice employee and notifies them. Closing turns every review that has a manager rating into `completed` with `final_rating` set. A draft can change every field, an open cycle only its deadlines, a closed cycle nothing. Default deadlines sit at 40, 75 and 100 percent of the period.
- **Reviews.** `pending`, `self_submitted`, `manager_submitted`, `calibrated`, `completed`. The self review can be submitted once (a second call or a concurrent call is 409, row locked). The manager review needs the manager phase or later, only for direct reports. Ratings run 1 to `rating_scale` (3 to 10, default 5). The employee sees the final rating only after the cycle is closed.
- **Calibration.** The grid buckets ratings into `exceeds`, `meets`, `needs_improvement` (integer maths, representative values 4, 3, 2 on a five point scale) and compares the distribution with the 17/66/17 target. `POST /admin/performance/calibration/{id}/rating` accepts a bucket key or a number, locks the row, writes a `perf_rating_changes` row (who, when, from, to, reason) and an audit event, and is a no-op when nothing changes. `perf_rating_changes` is append only (trigger refuses UPDATE and DELETE). The grid returns up to 500 rows (max 1000), an exception to the page size 100 rule because the grid is a single screen of the whole population.
- **Goals and OKRs.** `objective` and `key_result` kinds, numeric target and progress, statuses `not_started`, `on_track`, `at_risk`, `off_track`, `done`, `cancelled`. A goal can be aligned to one of your own goals or to a goal of someone in your management chain (anything else is 422); alignment loops are detected with a recursive CTE; an objective's progress rolls up from its key results. Only the owner can change a goal (anyone else gets 404).
- **Feedback.** Any employee can give feedback to another (not to themselves, rate limited to 40 per hour). Visibility is `recipient` (only the recipient and the author) or `manager` (also the recipient's manager). The recipient is notified.
- **1:1s.** Meetings between a manager and a direct report; notes are encrypted with the tenant key (label `performance.one_on_one`) and readable only by the two parties. HR cannot read them either.
- **Completion.** Self review, manager review and goals percentages plus per department figures for a cycle, scoped to the caller's entities.

## Tables (migration 500)
`perf_cycles`, `perf_reviews` (unique per cycle and employee, `version` for optimistic checks), `perf_rating_changes` (append only), `perf_goals`, `perf_feedback`, `perf_one_on_ones`, `perf_one_on_one_notes`. All use `enable_tenant_rls(..., sensitive)` (hidden from the support and platform realms), composite tenant foreign keys, and list indexes on tenant plus the sort columns.

## Events
Emits none. Consumes none (reviews are created when a cycle opens; people who join later are not added to a running cycle, see gaps).

## Seeds (order 500)
Three cycles: "2025 Annual Review" and "2026 Mid-Year Review" (closed, every review completed with realistic ratings, 8/24/46/17/5 percent for 5 to 1) and "2026 Annual Review" (open, manager phase, about 70 percent self reviews and 45 percent manager reviews done). Reviews for every employee, goals and key results with alignment, feedback, rating changes, and 1:1s with encrypted notes. Tunde Bello's review is `pending` and Kwame Mensah's is `self_submitted` so the demo flows work. Deterministic (hashes of the employee number), set based, well under a second, idempotent (skipped when the live cycle already exists).

## Deviations and known gaps
- People hired while a cycle is open are not added to it automatically.
- Calibration is allowed in the manager and calibration phases (not only the last one) so HR can adjust while reviews come in.
- The calibration grid is not paginated by cursor (see above).
- `X-DB-Query-Count` is not emitted by core, so the query count assertions in the tests log a note and skip (see `docs/CORE-REQUESTS.md`).
- There are no reminders for overdue reviews (needs a scheduler, see `docs/CORE-REQUESTS.md`).

## Tests
`go test -race -cover ./app/modules/performance/`: unit tests for bucketing, state helpers and goal maths; integration tests through the real HTTP stack for the cycle lifecycle and validation, seeded cycles, the self, manager and calibration flow (including a concurrency test on the self review), goals, alignment, loops and IDOR, feedback visibility, 1:1 privacy and encryption, the permission matrix (401, 403, cross tenant 404), and query budgets where core reports them.
