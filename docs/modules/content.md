# Content module (`app/modules/content`)

Intranet: news, social feed (posts, kudos, questions, polls, reactions, comments, reports and moderation), calendar widgets, policies and documents with versions and acknowledgements, signed file downloads, global search, and the notification fan-out for domain events. Migrations `900` (news), `901_content_intranet.sql`, `902_content_policies.sql`. Shared helpers live in `app/lib/content` (`sqlb`, `searchreg`, `upload`, `notify`, `clean`).

## Endpoints versus contract
All routes are under "Content (intranet)" in `API-CONTRACT.md`. Employee routes require authentication only and are filtered by audience (entities and departments). Social writes need an employee record (users without one get 403). Admin routes need `content:manage`. Idempotency-Key on post creation, acknowledge, admin create. Rate limits on posting, reacting, commenting, voting, reporting and search.

## Tables
`news`, `news_categories`, `news_audience`, `feed_posts`, `feed_poll_options`, `feed_poll_votes`, `feed_reactions`, `feed_comments`, `feed_reports`, `calendar_events`, `policies`, `policy_files`, `policy_versions`, `policy_audience`, `policy_acknowledgements`. Tenant scoped with composite FKs and forced RLS.

## Behaviour notes
- Policies: text edits go to a draft version; `publish:true` publishes it and supersedes the old one, which makes earlier acknowledgements stale (people must sign again). Delete only while never published. Reminders: `POST /admin/policies/{id}/remind` and a six hourly sweep, never twice within an hour.
- Files: PDF, DOCX, XLSX, 10 MB, sniffed content type, extension allowlist, random storage name under `tenants/{tenant_id}/policies/`. Downloads use a 5 minute signed link bound to the caller (`/files/policies/{id}?exp&sig`), `nosniff`, attachment disposition. Storage defaults to `STORAGE_DIR` (./storage) and is swappable with `content.SetStorage`.
- Widgets: celebrations (work anniversaries; birthdays only if the people schema stores a date of birth and consent), new joiners, upcoming holidays, tasks (policies to sign, devices to acknowledge).
- Search: `searchreg` providers for people, policies, courses and news. Built in fallbacks cover people, policies and news. Courses stay empty until learning registers a provider.
- Jobs: `Register` starts the reminder loop unless `APP_ENV=test` or `CONTENT_JOBS=false`; `content.StartJobs(ctx)` is idempotent.

## Events
Consumes `asset.assigned|returned`, `course.assigned`, `expense.paid`, `payroll.run.paid` (employee notifications). Emits `policy.published`. Deliberately ignores `leave.approved` and `expense.approved` (the owning modules notify).

## Exported API
`content.PendingAcknowledgements(ctx, db, employeeID)`, `content.RunReminderSweep`, `content.StartJobs`, `content.SetStorage`.

## Seeds
7 categories, 30 news posts (draft, archived, audience targeted), 25 policies with up to 3 versions and 72 to 100 percent acknowledgement, 45 feed posts (3 polls, kudos, questions, one removed, reports), reactions and comments, holiday calendars for NG, KE, GH and CA, and a small second tenant.

## Known gaps
- No rich text sanitising beyond plain text; bodies are stored and returned as text.
- Birthdays are hidden until people adds `date_of_birth` and `birthday_visible`.
- Search relies on providers from people and learning (not yet registered).

## Needs from other modules
- people: register `searchreg` provider `people` (directory safe fields only) and add `date_of_birth` plus `birthday_visible` if birthdays are wanted.
- learning: register `searchreg` provider `courses`.
