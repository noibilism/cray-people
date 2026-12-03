# Expenses module (`app/modules/expenses`)

Expense claims with line items and receipts, server computed flags, a two step approval chain, batch payment, policy limits per category, grade and entity, and multi-currency amounts. Money is bigint minor units plus a 3 letter currency everywhere; `FormatMoney` honours currency exponents (JPY has none).

## What exists
- Categories (seeded: travel, accommodation, meals, local transport, phone and data, software, office supplies, training, client entertainment, other) with GL account codes, editable and deactivatable.
- Policy: per claim limit, per month limit and receipt threshold, set per category, optionally per entity and grade, per currency. Defaults: receipts required above 5,000 NGN, meals 25,000 NGN per claim. Settings: submission window, `allow_finance_override`, `distinct_approvers`, `finance_skip_below` (per currency).
- Claims: draft with one or many lines, edit while draft or `info_requested`, submit, withdraw. Receipts (png, jpg, webp, pdf, 5 MB, at most 10 per claim) with a sha256 for duplicate detection.
- Flags recomputed on create, edit, submit and receipt changes: `over_limit`, `no_receipt`, `duplicate` (same employee, currency, amount and date as a live claim), `duplicate_receipt` (same file content on another live claim), `weekend`.
- State machine (`CanTransition`): draft, submitted, manager_approved, finance_approved, paid; side exits `rejected`, `info_requested` (claimant edits and resubmits), `withdrawn`. Paid, rejected and withdrawn are terminal. Every transition is a compare and set on a row locked first, so concurrent approvals produce one winner and `409` for the rest.
- Approval: the manager approves direct reports; finance approves the second step. No line manager skips step one; claims at or under `finance_skip_below` and unflagged skip step two. Finance may approve a submitted claim early when allowed (history shows `finance_override`). Nobody approves their own claim; with `distinct_approvers` finance cannot be the same person as the manager approver.
- Batch pay groups claims by entity and currency, writes a payout batch, calls the `Payer` seam (default mock), marks claims paid and emits events, all in one transaction.
- History for each claim (actor, from, to, note) plus an audit record on every mutation and on every receipt view by someone other than the owner.
- Seed: about 2,300 claims for Cray over three years (about 1,300 in the last 12 months), pending queue of 23 with 4 flagged, 9 finance approved awaiting payment, 3 info requested; Acme is scaled to a small set. Idempotent: skipped when claims exist. Runs in about a second.

## Endpoints versus the contract
All endpoints in `docs/API-CONTRACT.md` "Expenses" are implemented with the listed permissions. Additions: PATCH `/me/expenses/{id}`, receipt GET and DELETE (me), team GET detail, receipt GET and request-info, admin GET detail and receipt GET, PATCH `/admin/expenses/categories/{id}`. Every route uses a core helper with explicit `WithPerm` (`expenses:read`, `expenses:approve`, `expenses:policy`) or `Me`/`Team`. Visibility: employees see their own claims, managers their direct reports (`ScopeFor("team:access")`), admins their entity scope; anything outside answers 404. Drafts are invisible to managers and finance.

## Tables (migration 400 to 449)
`expense_categories`, `expense_settings`, `expense_policy_rules`, `expense_payout_batches`, `expense_claims`, `expense_claim_lines`, `expense_receipts`, `expense_history`. Composite tenant foreign keys, forced RLS (receipts and history sensitive), list indexes on tenant, status and date.

## Events
Emitted (in the transaction, idempotency keyed per claim): `expense.approved` (on final approval), `expense.paid`, `ledger.journal.requested` (accrual on approval, settlement on payment) until payroll's poster is wired. Consumed: none.

## Seams
`expenses.SetJournalPoster(JournalPoster)` (adapt `payroll.PostJournal`; default emits the event, no-op for the ledger) and `expenses.SetPayer(Payer)` (default labelled mock). Journals are balanced per currency (`Journal.Validate`).

## Files
Stored through `app/lib/exprec/files` under `tenants/{tenant}/expenses/{random}.{ext}`; extension allowlist, content sniffing, double extension rejection, random names, served as `attachment` with `nosniff` and `no-store`; the tenant prefix is re-checked on download.

## Tests
Table driven units (state machine, money, journal validation, files), integration tests through the real handlers: happy path with events, reject and request-info loop, finance override, own claim, IDOR, cross-tenant 404, 401/403 matrix over every route, upload abuse, idempotency replay, concurrent approve and pay, policy editor, seed shape and idempotency, query count per list endpoint plus two benchmarks. Coverage of the package is above 80%.

## Deviations
- `withdrawn` is a final status (the contract implied a return to draft).
- Batch pay response is `{batches, paid, paid_count}`.

## Known gaps
- No bank file export (payroll owns payout files); the mock payer stands in until payroll adapts its provider.
- Currency conversion is not applied: totals and stats are per currency.
- Receipt storage is local disk until core ships an object store.
- OCR and merchant lookup are out of scope.

## Needs from other modules
- Payroll: adapt `payroll.PostJournal` and the payout provider (see CORE-REQUESTS).
- People: `employees.manager_id`, grade and entity are read directly from the shared employee tables.
