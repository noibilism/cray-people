-- People: extended profile (encrypted identity fields), bank accounts, documents.
-- All three hold personal or sensitive data, so RLS uses the sensitive flag (platform and support realms read nothing).

CREATE TABLE employee_profiles (
  tenant_id                      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id                    uuid NOT NULL,
  legal_name                     text,
  date_of_birth_enc              text,
  national_id_enc                text,
  national_id_last4              text,
  tax_id_enc                     text,
  tax_id_last4                   text,
  pension_pin_enc                text,
  pension_pin_last4              text,
  address                        text,
  emergency_contact_name         text,
  emergency_contact_phone        text,
  emergency_contact_relationship text,
  created_at                     timestamptz NOT NULL DEFAULT now(),
  updated_at                     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, employee_id),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  CHECK (national_id_last4 IS NULL OR length(national_id_last4) <= 4),
  CHECK (tax_id_last4 IS NULL OR length(tax_id_last4) <= 4),
  CHECK (pension_pin_last4 IS NULL OR length(pension_pin_last4) <= 4)
);
SELECT enable_tenant_rls('employee_profiles', true);

CREATE TABLE employee_bank_accounts (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id           uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id         uuid NOT NULL,
  bank_name           text NOT NULL,
  account_name        text NOT NULL,
  account_number_enc  text NOT NULL,
  account_last4       text NOT NULL CHECK (length(account_last4) BETWEEN 1 AND 4),
  currency            char(3) NOT NULL,
  status              text NOT NULL DEFAULT 'active' CHECK (status IN ('active','superseded')),
  source              text NOT NULL DEFAULT 'hr' CHECK (source IN ('hr','self_request','import','seed')),
  created_by          uuid,
  superseded_at       timestamptz,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, created_by)  REFERENCES users (tenant_id, id) ON DELETE SET NULL (created_by)
);
CREATE UNIQUE INDEX employee_bank_active_uq ON employee_bank_accounts (tenant_id, employee_id) WHERE status = 'active';
CREATE INDEX employee_bank_emp_idx ON employee_bank_accounts (tenant_id, employee_id, created_at DESC);
SELECT enable_tenant_rls('employee_bank_accounts', true);

CREATE TABLE employee_documents (
  id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id       uuid NOT NULL,
  doc_type          text NOT NULL CHECK (doc_type IN ('government_id','certificate','contract','tax','bank_letter','visa','medical','other')),
  name              text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  original_filename text NOT NULL,
  content_type      text NOT NULL,
  size_bytes        bigint NOT NULL CHECK (size_bytes > 0 AND size_bytes <= 10485760),
  storage_key       text NOT NULL,
  sha256            text NOT NULL,
  status            text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','verified','rejected')),
  expires_at        date,
  rejection_reason  text,
  uploaded_by       uuid,
  verified_by       uuid,
  verified_at       timestamptz,
  deleted_at        timestamptz,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, storage_key),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, uploaded_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (uploaded_by),
  FOREIGN KEY (tenant_id, verified_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (verified_by)
);
CREATE INDEX employee_documents_emp_idx ON employee_documents (tenant_id, employee_id, created_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX employee_documents_expiry_idx ON employee_documents (tenant_id, expires_at) WHERE deleted_at IS NULL AND expires_at IS NOT NULL;
CREATE INDEX employee_documents_status_idx ON employee_documents (tenant_id, status) WHERE deleted_at IS NULL;
SELECT enable_tenant_rls('employee_documents', true);

-- Blob storage behind the BlobStore interface (default implementation). Kept apart from the metadata so list queries stay light.
CREATE TABLE employee_document_blobs (
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  document_id uuid NOT NULL,
  data        bytea NOT NULL,
  PRIMARY KEY (tenant_id, document_id),
  FOREIGN KEY (tenant_id, document_id) REFERENCES employee_documents (tenant_id, id) ON DELETE CASCADE
);
SELECT enable_tenant_rls('employee_document_blobs', true);
