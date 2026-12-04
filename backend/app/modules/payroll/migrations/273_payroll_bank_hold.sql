-- payroll: bank hold enforcement. The account a payout uses now comes from the single source of truth
-- (employee_bank_accounts through app/lib/bankacct) and never from the pay profile. Each line records which
-- account it pays, and why a line is not (yet) payable.
--
-- bank_state: ok          the effective account is used, no change pending
--             prior_in_use  a changed account is on hold; the previous effective account is used
--             on_hold       a new account exists but is on hold and there is no earlier one: not paid
--             missing       the employee has no account at all: not paid
ALTER TABLE payroll_lines
  ADD COLUMN bank_account_id    uuid,
  ADD COLUMN bank_effective_from date,
  ADD COLUMN bank_state         text NOT NULL DEFAULT 'ok' CHECK (bank_state IN ('ok','prior_in_use','on_hold','missing')),
  ADD COLUMN bank_pending_from  date,
  ADD COLUMN bank_pending_last4 text NOT NULL DEFAULT '' CHECK (char_length(bank_pending_last4) <= 4),
  ADD COLUMN bank_pending_name  text NOT NULL DEFAULT '' CHECK (char_length(bank_pending_name) <= 120);
CREATE INDEX payroll_lines_bank_state_idx ON payroll_lines (tenant_id, run_id) WHERE bank_state <> 'ok';

-- The checker's explicit acknowledgement of each bank exception of a run (per calculation version).
CREATE TABLE payroll_run_exception_acks (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  run_id           uuid NOT NULL,
  employee_id      uuid NOT NULL,
  code             text NOT NULL,
  calc_version     integer NOT NULL,
  acknowledged_by  uuid NOT NULL,
  acknowledged_at  timestamptz NOT NULL DEFAULT now(),
  note             text NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
  UNIQUE (tenant_id, run_id, employee_id, code, calc_version),
  FOREIGN KEY (tenant_id, run_id) REFERENCES payroll_runs (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, acknowledged_by) REFERENCES users (tenant_id, id) ON DELETE RESTRICT
);
SELECT enable_tenant_rls('payroll_run_exception_acks', true);

ALTER TABLE payroll_run_events DROP CONSTRAINT payroll_run_events_action_check;
ALTER TABLE payroll_run_events ADD CONSTRAINT payroll_run_events_action_check
  CHECK (action IN ('created','input_added','input_removed','calculated','submitted','approved','rejected','paid','payment_failed','reversed','exceptions_acknowledged','payment_held'));
