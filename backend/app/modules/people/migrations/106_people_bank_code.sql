-- People: the bank code of an account (needed for payment files). Payroll no longer keeps its own copy of the
-- account: this table is the single source of truth (see app/lib/bankacct).

ALTER TABLE employee_bank_accounts ADD COLUMN bank_code text NOT NULL DEFAULT '' CHECK (char_length(bank_code) <= 12);
