# payengine

Pure Go payroll library for Happy People. No DB, no HTTP, no Goravel imports. The only third-party dependency is `github.com/go-pdf/fpdf` (pinned `v0.9.0`, pure Go) for payslip PDFs.

> **All statutory tables are MOCK.** They are structurally correct (progressive bands, caps, reliefs, tiers, effective dates) but simplified. They are not tax or legal advice and must be replaced by reviewed tables before real payroll. Every rule set carries `"mock": true` and a label containing `MOCK`; every payslip carries `Mock`, `RulesVersion` and `RulesLabel`, and the PDF shows a "MOCK RULES" banner.

## What is in the box

| File | Purpose |
| --- | --- |
| `money.go` | `Money{Minor int64, Currency string}`, checked arithmetic, rounding, allocation, decimal parse/format |
| `rules.go`, `rules/*.json` | Rules as data: `RuleSet`, `RuleBook`, `//go:embed` tables, validation, effective-date selection |
| `model.go`, `engine.go` | `PayInput` to `Payslip`; `Engine.Calculate`, `CalculateBatch` |
| `loan.go` | `BuildLoanSchedule`, `NextPeriod`, `LoanBalance` |
| `run.go` | `AggregateRun` (per currency), `CompareRuns` (variance), `CanApprove` (maker-checker) |
| `schedules.go` | PAYE, pension, NHF schedules (structured rows + CSV); `NIBSSCSV`, `ACHCSV`, `BankFile` |
| `provider.go` | `PayoutProvider`, `MockProvider`, `CrayProvider` (stub: `ErrNotConfigured`) |
| `ledger.go` | `Journal`, `Validate()`, `BuildPayrollJournal`, `BuildPayoutJournal`, `ReverseJournal` |
| `pdf.go` | `RenderPayslipPDF` (bytes out, no file IO), `MaskAccount` |

## Money rules

- Integer minor units only. No float anywhere in money paths (rates are basis points, 100 bp = 1%).
- Every operation returns an error on currency mismatch (`ErrCurrencyMismatch`) or overflow (`ErrOverflow`). Multiplication and division use a 128-bit intermediate (`math/bits`), so `a*num/den` cannot silently overflow.
- Rounding (`Rounding`): `HalfUp` (default; nearest, ties away from zero), `HalfEven` (banker's), `Down` (toward zero), `Up` (away from zero). All are symmetric for negatives. Choose per engine: `Engine{Rounding: HalfEven}`.
- `Allocate` splits an amount by weights with the largest-remainder method; parts always sum exactly.
- `ParseMoney("1234.56", "NGN")` never uses floats and rejects extra decimals. `Decimal()` gives bank-file amounts, `Format()` gives `1,234.56`.

## Calculation model and assumptions

1. Rule set chosen by country and the **period end date** (latest `effective_from` on or before it). Rules currency must equal the pay currency: there is **no FX** in v1 (`ErrCurrencyMismatch`).
2. **Proration** by calendar days: `worked/days_in_period` of basic and recurring allowances (`NoProrate: true` opts an allowance out). Bonuses and one-off additions are never prorated. Join and leave dates are inclusive (`LeaveDate` is the last day worked). Statutory thresholds and caps are **not** prorated.
3. **Earnings**: basic + allowances + bonuses + one-off additions = gross. Each allowance and earning has `Taxable` and `Pensionable` flags.
4. **Contributions** (`ContributionRule`): base is `basic`, `pensionable`, `gross` or `taxable`; clamped to `[base_floor_annual, base_cap_annual] / periods_per_year` (this models tiers, wage ceilings and exemptions); `rate_bp`; optional per-period `min_amount` (Kenya SHIF). Employee ones with `deductible` reduce taxable income.
5. **Income tax** is annualised from the period's own taxable pay (`x periods_per_year`), reduced by deductible contributions, pre-tax deductions, consolidated relief (NG 2020 table) and rent relief (NG 2026 table), run through the annual bands, reduced by credits (flat, base-at-rate, or contributions-at-rate, never below zero), then divided back to the period. There is **no year-to-date true-up**, and each band's tax is rounded to the minor unit. Provincial tax and Canadian TD1 claims are out of scope.
6. **Deductions order**: statutory (contributions, PAYE), then loan installments due for the period (`YYYY-MM`), then other deductions. Unless `AllowNegativeNet` is set, loans and other deductions are **capped at the remaining net pay** and the shortfall is reported in `Warnings` (deferred, not lost: the caller should carry it forward). If statutory deductions alone exceed gross the engine returns `ErrNegativeNet`.
7. Identity enforced on every slip: `net + total_deductions == gross` and `employer_cost == gross + employer_contributions`.

### Shipped tables (all MOCK)

| Country | Version | Effective | Contents |
| --- | --- | --- | --- |
| NG | `ng-2020-mock` | 2020-01-01 | PAYE bands 7/11/15/19/21/24%, consolidated relief (higher of N200k or 1% of gross, plus 20% of gross), pension 8% employee / 10% employer on basic+pensionable allowances (overridable, minimum rates enforced), NHF 2.5% of basic, NSITF 1% and ITF 1% of gross (employer) |
| NG | `ng-2026-mock` | 2026-01-01 | NTA-2025 style bands 0/15/18/21/23/25%, no CRA, rent relief 20% capped N500k, same contributions |
| GH | `gh-2024-mock` | 2024-01-01 | PAYE bands 0/5/10/17.5/25/30/35%; SSNIT tier 1 employee 5.5%, employer 8%; tier 2 employer 5% (on basic) |
| KE | `ke-2025-mock` | 2025-01-01 | PAYE bands 10/25/30/32.5/35%, personal relief KES 2,400 per month; NSSF tier I and II 6% each side; SHIF 2.75% (min KES 300); Housing Levy 1.5% each side |
| CA | `ca-2025-mock` | 2025-01-01 | Federal bands 15/20.5/26/29/33%, basic personal amount and CPP/EI credits at 15%; CPP, CPP2, EI (employer 1.4x) with annual maximums |

### Worked example (Nigeria, 2020 table, per month)

Basic N500,000 + housing N200,000 + transport N100,000 (all taxable and pensionable) = gross N800,000.
Pension 8% = 64,000; NHF 2.5% of basic = 12,500. Annual gross 9,600,000; CRA = max(200,000; 96,000) + 1,920,000 = 2,120,000; deductions 918,000; taxable 6,562,000.
Tax = 21,000 + 33,000 + 75,000 + 95,000 + 336,000 + 24% x 3,362,000 (806,880) = 1,366,880 per year = 113,906.67 per month (11,390,667 kobo). Net = 800,000 - 113,906.67 - 76,500 = 609,593.33. Employer cost = 800,000 + 80,000 + 8,000 + 8,000 = 896,000.

## Run level

- `AggregateRun(slips)` totals per currency (never mixed), sorted by currency.
- `CompareRuns(prev, curr)` returns joiners, leavers and per-employee changes with reasons ("Basic salary changed 400,000.00 -> 450,000.00", "added Christmas bonus", "removed Advance", "proration changed", "statutory rules changed"), plus per-currency total deltas.
- `CanApprove(creator, approver)` returns `ErrSelfApproval` for same, empty or whitespace-only identities (case-insensitive). The API layer must still enforce it server-side with real user ids.
- Schedules: `BuildPAYESchedule`, `BuildPensionSchedule` (all pension-category lines: Ghana tiers, NSSF, CPP...), `BuildNHFSchedule`, and `*ScheduleCSV`.
- Bank files: `NIBSSCSV` (NG, NGN only, NUBAN 10 digits, 3 or 6 digit bank code) and `ACHCSV` (GH, KE, any single currency); `BankFile(country, ...)` picks one. Zero-net employees are skipped; any invalid bank detail fails the whole file. All text cells are CSV-injection safe (`= + - @ tab` prefixed with `'`). Amounts are plain decimals.
- `PayoutProvider{Name, Pay, GetBatch}`. `MockProvider` is idempotent per `IdempotencyKey` (same key and payload replays the stored result with `Replayed: true`; same key with a different payload is `ErrIdempotencyConflict`), deterministic (`mock_<hash>` batch refs), thread-safe, and can simulate failure: `PartialFailure` (every `FailEvery`-th item, default 4) and/or `FailRefs`. `CrayProvider` returns `ErrNotConfigured` from every call.
- Ledger: `BuildPayrollJournal` posts `Dr payroll:expense:{pay_group}` (gross + employer contributions) against `Cr payroll:payable:net|paye|pension`, `payroll:payable:statutory:{code}`, `payroll:payable:deductions` and `payroll:receivable:staff-loans`. `BuildPayoutJournal` posts `Dr payroll:payable:net` / `Cr entity:cash:{bank}` for successful items only. `Journal.Validate()` checks account names, positive amounts, and debits == credits **per currency**. Account names follow ARCHITECTURE section 11.1 (draft chart; adjust the constants in `ledger.go` when the chart is final).

## How to wire it (payroll module)

```go
eng, _ := payengine.DefaultEngine()            // or payengine.NewEngine(book) with DB-loaded rules

in := payengine.PayInput{ /* map DB rows: employee, pay structure, loans, one-off inputs */ }
slip, err := eng.Calculate(&in)                 // store lines as payroll_lines (minor units + currency)

// run lifecycle
payengine.CanApprove(run.CreatedBy, actorID)   // before approve
totals, _ := payengine.AggregateRun(slips)
variance, _ := payengine.CompareRuns(prevSlips, slips)

// outputs for GET /admin/payroll/runs/{id}/files/{bank|payslips|paye|pension|nhf|journal}
bank, _ := payengine.BankFile(entity.Country, slips, payengine.BankFileOptions{Reference: run.Ref, Narration: "Salary Jan 2026"})
pdf, _  := payengine.RenderPayslipPDF(slip, payengine.Branding{CompanyName: tenant.Name})
j, _    := payengine.BuildPayrollJournal(slips, payengine.JournalOptions{EntityID: entity.ID, RunID: run.ID, PayGroup: pg.Code})
// enqueue j in ledger_outbox with j.IdempotencyKey

// pay: provider chosen by config; Idempotency-Key header becomes batch.IdempotencyKey
var provider payengine.PayoutProvider = payengine.NewMockProvider() // or payengine.CrayProvider{}
batch, _ := payengine.PayoutBatchFromSlips(slips, run.ID, idemKey, "NGN", "Salary")
res, err := provider.Pay(ctx, batch)           // errors.Is(err, payengine.ErrNotConfigured) -> 409/not_configured
```

Notes for the module agent:

- The mock provider keeps state in memory; persist `PayoutResult` (batch ref, per-item status) in the DB and treat `Replayed` as success.
- Never log `PayInput`, `Payslip.Employee.Bank` or bank files. The PDF masks the account number; the CSV files necessarily contain it, so serve them only through `payroll:read` plus audit.
- Calculation is CPU-only: 5,000 employees take about 25 ms, so a run can be calculated synchronously.
- Map errors: `ErrInvalidInput`, `ErrCurrencyMismatch`, `ErrNoRules`, `ErrNotEmployedInPeriod` to `validation_failed`/`bad_request`; `ErrSelfApproval` to `forbidden`; `ErrIdempotencyConflict` to `conflict`; `ErrNotConfigured` to the `not_configured` payload.

## How to update tax tables

Rules are JSON in `rules/`, one `RuleSet` per file, loaded with `DisallowUnknownFields` and validated on load (ascending bands, last band unbounded, valid parties and bases, MOCK label when `mock` is true, credits referencing real contribution codes). All amounts are minor units; annual amounts are per year; rates are basis points.

1. Do **not** edit an effective table that has been used for a closed run. Add a new file (for example `ng_2027.json`) with a new `version` and a later `effective_from`. The engine picks the latest table effective on the period end date, and variance reports flag the switch ("statutory rules changed").
2. Copy the closest existing file, update `bands`, `consolidated_relief` / `rent_relief` / `credits`, and `contributions`. Annual caps and floors (`base_floor_annual`, `base_cap_annual`) are divided by `periods_per_year` at calculation time.
3. When tables are real and reviewed, set `"mock": false` and replace the label. Rule sets can also come from a DB: build `[]RuleSet` and call `NewRuleBook`, or serve JSON through `LoadRuleBook(fsys, dir)`.
4. Add a test case with hand-computed expectations for the new table in `engine_test.go` (`TestCountryTables`), and run the property tests.

## Tests

```
go vet ./app/lib/payengine/...
go test -race -cover ./app/lib/payengine/...
go test -run '^$' -bench . -benchmem ./app/lib/payengine/
go test -run '^$' -fuzz FuzzMulDiv -fuzztime 30s ./app/lib/payengine/   # also FuzzParseMoney, FuzzAllocate, FuzzEngine
```

Coverage includes hand-computed table tests for every country at several salary levels, proration, loans, rounding ties, a `math/big` oracle for `mulDiv`, randomised property tests (net + deductions == gross, journal balance per currency, no negative net without the flag, monotonic tax) and fuzz tests. The "5,000 employees under 100 ms" assertion is skipped under `-race` (the race detector slows code 5-10x); the benchmark runs without it.
