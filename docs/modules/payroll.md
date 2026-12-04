# Payroll module (`app/modules/payroll`)

Owner: backend payroll agent. Seed order 250. Calculation is done by `payengine` (not edited here); this module owns persistence, lifecycle, files, payout and the ledger seam.

## Endpoints (all with explicit `WithPerm`)
- payroll:read: GET `/admin/payroll/runs` (`entity,year,period,status,cursor,limit`), `/runs/{id}`, `/runs/{id}/lines` (`q`, cursor on name+id, default 50, audited), `/runs/{id}/variance` (`{data, summary{flagged,threshold_pct,leavers,prev_period,totals}}`), `/runs/{id}/inputs`, `/runs/{id}/files/{bank|payslips|paye|pension|nhf|journal}?format=csv|json|zip`, POST `/runs/{id}/files/{kind}/link` (returns `{url,token,expires_at,file_id}`), GET `/files/{file_id}/download?token=` (HMAC token bound to file, user and expiry, 5 min); lists of `pay-groups, structures, bonuses, deductions, loans, recurring-items, profiles`; POST POST `profiles/{employee_id}/reveal` (audited); `statutory-config?country=` (422 when the country has no rules); `settings`; `ledger-outbox`.
- payroll:run: POST runs, `calculate` (draft or calculated), `submit` (blocked by issues or zero employees), `inputs` POST/DELETE (edit on a calculated run returns it to draft), `reverse` (reason of 5+ chars), config POST/PATCH, loans, recurring items, PUT profile.
- payroll:approve: `approve` (maker-checker), `reject` (back to draft, reason).
- payroll:pay: `pay`, PATCH `settings` (payout and ledger provider), POST ledger-outbox retry.
- `/me`: `payslips`, `payslips/{id}`, `payslips/{id}/pdf`, `pay-summary?year=`. Rows are locked (no amounts, detail 403) until the run is paid and pay day has arrived.

## Design
- Run states: draft, calculated, submitted, approved, paid, reversed (reject returns to draft). `transitions` map in `common.go`; every transition locks the run with `FOR UPDATE` and applies entity scope.
- Maker-checker: the approver may not appear in the "preparers" set built from `payroll_run_events` (created, input_added, input_removed, calculated, submitted) and `payengine.CanApprove` must pass.
- Approve posts the accrual journal and deducts loans. Pay uses the `PayoutProvider` with bank validation and `payroll_payouts`; a partial failure keeps the run approved and a retry pays only unpaid lines. A not configured provider gives 409. Reverse mirrors both journals, restores loans and frees the period.
- Profiles hold the encrypted salary blob and tax ids (`core.Svc().Crypto`), masked in reads; reveal is audited. The bank account is NOT kept on the profile: it lives in people's `employee_bank_accounts` and is read through `app/lib/bankacct` (one function for people and payroll). The 3 working day hold is enforced there: the run reference day is max(pay date, today); the account used is the one effective that day (a newer change only wins once effective); no effective account means the line is flagged (`bank_state` on_hold or missing), left out of the bank file and payout, listed as a run exception and must be acknowledged by the approver. `payroll_pay_profiles.bank_*` columns are legacy: an account still found there for an employee without a bank record is adopted once (no hold, as it was already being paid) and cleared. The payout seam also refuses a held account (`payengine.ErrBankOnHold` from `PayoutBatch.Validate` and the bank file builders), so a provider cannot be given one.
- Files are generated once per `calc_version` and run status, stored under `storage/app/tenants/{tenant}/payroll/{run}/` (override with `PAYROLL_STORAGE_DIR`). Bank and payslips need approved or paid, the others calculated or later. CSV cells are neutralised against formula injection. The payslip zip is built by a pool of 8 workers.
- Benefits seam: `benefits.BenefitDeductions(ctx, db, entityID, period)` through `benefits_module.go` (`SetBenefitDeductions(nil)` restores it, `NoBenefitDeductions` disables it).
- Ledger seam (`ledger` package): `Provider` interface, `NoopLedger`, `LedgerTrack` client, outbox table `ledger_outbox` plus `payroll_run_journals`. Exported `PostJournal` is idempotent by key and hash (`ErrJournalConflict`). The worker uses SKIP LOCKED, a lease and backoff; rows go dead on `ErrRejected`. It starts from `Register` (`autoStart`) unless `APP_ENV=test` or `PAYROLL_WORKER=off`.

## Tables (migrations 250 to 270)
`payroll_settings`, `payroll_structures`, `payroll_pay_groups`, `payroll_profiles`, `payroll_bonuses`, `payroll_deductions`, `payroll_loans`, `payroll_recurring_items`, `payroll_runs`, `payroll_run_lines`, `payroll_run_inputs`, `payroll_run_events`, `payroll_payouts`, `payroll_files`, `payroll_run_journals`, `ledger_outbox`. All have composite tenant FKs and RLS.

## Events
Emits `payroll.run.approved`, `payroll.run.paid` (employees notified). Audit on every mutation and on lines, reveal and file reads.

## Seed
Idempotent (skipped when the tenant has pay groups): settings, 2 structures, a monthly pay group per entity, profiles for all employees, catalogue items, 6 loans, recurring items, 36 months of history per cray entity (3 for acme) with journals and payouts, a reversed plus replacement run (ERL 2026-03) and December in-flight states (GPAY submitted, BLOC calculated, ERL draft, MAMLAKA approved, GACCEL rejected). ACME-UK (GB) has no engine rules so no runs. About 5 s.

## Deviations and known gaps
- Seeded history has no benefit premiums; new calculations do. Employer premium share is not modelled.
- The pay-group form needs an entity. Reject returns the run to draft. Payslips download as a zip.
- Settings PATCH needs payroll:pay and reverse needs payroll:run (tighter than the contract).
- Not in contract, added: inputs GET/DELETE, file link and download, profiles, recurring-items, settings, ledger-outbox, `statutory-config?country`.
- Core requests: see CORE-REQUESTS.md (StartJobs wiring, testkit DB name, query counter, object store).

## Tests
`go test -race -cover ./app/modules/payroll/...` gives 81.4% (ledger 91.3%). Coverage: happy path per endpoint, validation, 401/403, cross tenant 404, IDOR, idempotency, concurrency (double approve, double pay), maker-checker, seed states, a 5,000 employee scale test and query counts per list (runs 1, lists 2, variance 4, constant with page size). Demo accounts are used because admin test users need MFA.
