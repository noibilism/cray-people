# Surveys module (`app/modules/surveys`)

Pulse, engagement and eNPS surveys with scale, eNPS, choice and free text questions, targeting (everyone, entities, departments), an anonymous mode that never stores who answered, one response per person, launch and close, results with a minimum cohort of 5 suppressed per breakdown, the eNPS score and its trend.

## Endpoints versus the contract
Everything in `docs/API-CONTRACT.md` section "Surveys" is implemented; that section was rewritten from the code and is authoritative. Additions: `GET /admin/surveys/{id}` (definition and questions), `PATCH /admin/surveys/{id}` (drafts), `?by=department|entity` on results, `?status=&kind=` filters on the list.

Guards: `GET /me/surveys`, `GET /surveys/{id}` and `POST /surveys/{id}/respond` need a signed in user with an employee record; a survey that does not target you, or is not live, is a 404 (existence is not leaked). `/admin/surveys*` use `core.WithPerm(core.Admin(r), "surveys:manage")`.

## Anonymity design
- Answers live in `survey_answers`, attached to a `survey_responses` row that holds **no respondent for an anonymous survey** (a trigger refuses an insert or update that sets one, so the guarantee holds even for direct SQL). Responses carry only a day precision `submitted_on` (no timestamp that could be matched to a login) and the entity and department the person belonged to at the time (for breakdowns).
- Single response enforcement uses `survey_participation (survey_id, marker)`: the marker is a keyed HMAC (`Crypto.BlindIndex`, tenant key, label `surveys.participation.<survey id>`) of the employee id. The table has no answer, no timestamp and no employee column; the marker differs per survey, so two surveys cannot be joined through it, and it cannot be reversed without the tenant key. The marker insert is the first statement of the response transaction; a second response hits the primary key and is a 409 (tested with 8 concurrent requests: exactly one wins).
- No audit record is written for an anonymous submission (timing could otherwise be matched to a person). Named surveys are audited without the answers.
- Admin payloads never contain `respondent`, `employee_id`, `user_id` or `email` (tested on every admin endpoint). The anonymity flag, targeting and cohort size freeze once the survey leaves draft (trigger plus API).

## Results privacy
- Fewer than `min_cohort` (5, never lower, enforced by a CHECK) responses in total: no figures at all, only `suppressed: true` and the count.
- A breakdown group below the cohort is suppressed and shows only its name. Complementary suppression: when the hidden groups together would still be below the cohort (so total minus the visible groups would reveal a small group), the next smallest group is hidden too; if that still cannot reach the cohort the whole breakdown is hidden. Pure function `SuppressGroups`, unit and integration tested.
- Free text answers appear only when at least `min_cohort` people wrote one, sorted alphabetically so submission order cannot leak, and never per group.
- eNPS: promoters 9 to 10, passives 7 to 8, detractors 0 to 6, score `round((promoters - detractors) * 100 / responses)`. The trend (`GET /admin/surveys/enps`) covers the last 8 surveys that asked an eNPS question, oldest first, and reports no score for a survey below the cohort.

## State machine
`draft` to `live` to `closed`. Launch needs at least one question and an audience of at least the cohort size, freezes `invited_count`, and notifies the people targeted. Close is final. A draft can be edited fully; a live survey only title and description. Responses are refused after `closes_at` or when closed (409).

## Tables (migration 650)
`surveys`, `survey_questions`, `survey_participation` (sensitive RLS), `survey_responses` (sensitive RLS), `survey_answers` (sensitive RLS). Composite tenant foreign keys, forced RLS, list indexes.

## Events
None emitted or consumed.

## Seeds (order 650)
Six closed surveys with response rates 58 to 82 percent (two engagement, two eNPS, two pulses, one of them named) dated from March 2025 to September 2026, plus the live anonymous "December Pulse" that the demo personas have not answered (closes 2026-12-18). Answers are bell shaped around a mean that rises over time with a small department bias so the breakdowns differ. Markers and responses are generated in Go and inserted in bulk; response ids come from a position counter, never from the employee. Idempotent per title. Runs in well under a second.

## Deviations and known gaps
- Respond accepts `{answers:[{question_id|question, value}]}`; `question` is the 1 based position (what the e2e suite sends).
- Question types: `scale` (1 to 5 by default, configurable), `enps` (0 to 10), `choice` (single answer), `text`. No multi select or matrix.
- Survey reminders and automatic closing at `closes_at` are not scheduled (no job hook in core): responses are refused after the deadline and the list shows the status as stored until an admin closes it.
- `X-DB-Query-Count` is not emitted by core, so the query count test logs and skips.

## Tests
`go test -race -cover ./app/modules/surveys/`: unit tests for answer parsing, the state machine, targeting, suppression, eNPS and helpers; integration tests for the lifecycle, validation and mass assignment, 401, 403, cross tenant 404, targeting, single response and its concurrency, idempotency replay, anonymity (no identity in any table row, the marker is not an id, the trigger blocks identity, no audit row, no identity keys in any admin payload), cohort suppression per breakdown including complementary suppression and free text, eNPS maths and trend, expiry, seeds.
