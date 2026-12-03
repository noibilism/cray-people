# Recruitment module (`app/modules/recruitment`)

Applicant tracking: vacancies, a public careers API, configurable stages, notes, interviews, scorecards, offers, comparison and funnel analytics, hire hand-off to people, and PII retention.

## What exists
- Vacancies: `draft`, `open`, `closed`; publish needs a description and a closing date that is not in the past; optional salary band shown publicly only when `salary_visible`. Entity scoped admins only see their entity's vacancies.
- Public API (no auth, tenant by slug): list and detail of open vacancies (never drafts, closed or hidden bands), and apply. Apply is strict multipart with one CV (pdf, doc, docx, 5 MB, sniffed), a honeypot (`website`, `company_url`, `url`, `homepage`), per IP (30 per hour) and per email (5 per hour, hashed key) limits. Success, duplicates and honeypot hits return the same 201 `{status:"received"}` so nobody can probe who has applied. The CV is stored at `tenants/{tenant}/recruitment/{random}.{ext}` and served to admins as `attachment` with `nosniff`.
- Stages: default Applied, Screening, Interview, Offer, Hired, Rejected; names and order are configurable (`GET/PATCH /admin/recruitment/stages`), kinds fixed. Every move writes `application_stage_history` with actor and reason. Rejecting requires a reason.
- Notes, interviews (schedule, reschedule, cancel, complete), scorecards (one per interviewer per application, author only edits, ratings per criterion plus a recommendation), compare view (side by side with average score and recommendation).
- Offers: `draft`, `sent`, `accepted`, `declined`, `withdrawn`, `expired`; salary encrypted at rest (`salary_enc`), one live offer per application (partial unique index), expiry computed on read and swept by the job. Accepting moves the application to Hired.
- Hire: `POST .../hire` creates the employee through `SetEmployeeCreator` when wired; either way it emits `offer.accepted` (idempotent). A subscriber on `employee.hired` with `application_id` links `applications.employee_id`.
- Funnel: cumulative reached counts per stage from history, conversion rates, time to hire against a 45 day target.
- Retention and anonymisation: candidates carry `retention_until` (default 365 days, env `RECRUITMENT_RETENTION_DAYS`, 30 to 3650); `StartJobs` anonymises expired candidates (name, email, phone, CV and notes removed, counts kept), admins can anonymise or extend by hand; both are audited.
- Seed: 14 open vacancies (plus drafts and closed) and about 214 applications for Cray, funnel 214, 96, 41, 12, 9; Acme gets 4 vacancies and 12 applications. Idempotent, well under 20 s.

## Endpoints versus the contract
All endpoints in `docs/API-CONTRACT.md` "Recruitment (ATS)" are implemented under `recruit:read` (public ones with `core.Public`). Additions are listed there: vacancy detail, stages, CV download, scorecard and interview edits, offer actions, candidate anonymise and retention, retention run (group scope only). Foreign ids and other tenants answer 404; every mutation is audited; lists are paginated (limit max 100).

## Tables (migration 450 to 499)
`recruitment_stages`, `vacancies`, `candidates` (unique on lower email per tenant), `applications` (unique vacancy and candidate), `application_stage_history`, `application_notes`, `interviews`, `scorecards`, `offers`. Composite tenant keys, forced RLS, sensitive RLS on candidates, applications, notes, scorecards and offers.

## Events
Emitted: `offer.accepted` (application_id, candidate_id, vacancy_id, entity_id, salary_minor, currency, start_date, employee_created, employee_id when created). Consumed: `employee.hired` (links the employee by `application_id`).

## Deviations
- Mutating routes use `recruit:read` because no write permission exists yet (CORE-REQUESTS item 1).
- Offers are created as `sent` unless `draft:true`; hire `entity` accepts an id or a code; funnel stages add `name`.

## Known gaps
- No candidate self service portal, email delivery of offers or calendar integration (notifications go to the in-app feed).
- Job board syndication and CV parsing are out of scope.
- Files on local disk (`STORAGE_DIR`) until core ships an object store.
- Hire creates the employee only after main wires `SetEmployeeCreator` and `StartJobs`.

## Needs from other modules
- Core: `recruit:write`, `StartJobs` wiring, adapter to `people.CreateEmployee` (see CORE-REQUESTS).
- People: link subscription described above, plus onboarding when `employee.hired` fires.
