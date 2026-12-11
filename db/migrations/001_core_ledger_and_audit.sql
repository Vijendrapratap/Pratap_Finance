-- +goose Up
-- +goose StatementBegin

CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- 1. Domain Enums
CREATE TYPE entity_type_enum AS ENUM ('OPC', 'PVT_LTD', 'LLP', 'SOLE_PROP');
CREATE TYPE rbac_role_enum AS ENUM ('FOUNDER_ADMIN', 'OPS_MANAGER', 'INTERNAL_ACCOUNTANT', 'CA_AUDITOR_READONLY');
CREATE TYPE party_type_enum AS ENUM ('CUSTOMER', 'VENDOR', 'BOTH');
CREATE TYPE account_type_enum AS ENUM ('ASSET', 'LIABILITY', 'EQUITY', 'INCOME', 'EXPENSE');
CREATE TYPE normal_balance_enum AS ENUM ('DEBIT', 'CREDIT');
CREATE TYPE voucher_type_enum AS ENUM (
    'JOURNAL', 'SALES', 'PURCHASE', 'RECEIPT', 'PAYMENT',
    'CONTRA', 'CREDIT_NOTE', 'DEBIT_NOTE', 'REVERSAL', 'OPENING_BALANCE'
);
CREATE TYPE voucher_status_enum AS ENUM ('DRAFT', 'POSTED', 'REVERSED');

-- 2. Session Context Helpers
CREATE OR REPLACE FUNCTION app_current_tenant_id() RETURNS UUID AS $$
    SELECT NULLIF(current_setting('app.current_tenant_id', true), '')::uuid;
$$ LANGUAGE sql STABLE;

CREATE OR REPLACE FUNCTION app_current_actor_id() RETURNS UUID AS $$
    SELECT NULLIF(current_setting('app.current_actor_id', true), '')::uuid;
$$ LANGUAGE sql STABLE;

CREATE OR REPLACE FUNCTION app_current_actor_role() RETURNS TEXT AS $$
    SELECT COALESCE(NULLIF(current_setting('app.current_actor_role', true), ''), 'SYSTEM');
$$ LANGUAGE sql STABLE;

-- 3. Core Tables
CREATE TABLE tenants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    legal_name TEXT NOT NULL,
    entity_type entity_type_enum NOT NULL,
    cin TEXT,
    gstin TEXT,
    state_code CHAR(2),
    pan_enc BYTEA,
    pan_hash CHAR(64),
    tan_enc BYTEA,
    brand_logo_url TEXT,
    signature_url TEXT,
    brand_accent_hex CHAR(7) NOT NULL DEFAULT '#B59449',
    active_lut_arn TEXT,
    lut_valid_from DATE,
    lut_valid_to DATE,
    base_currency CHAR(3) NOT NULL DEFAULT 'INR',
    fy_start_month SMALLINT NOT NULL DEFAULT 4 CHECK (fy_start_month BETWEEN 1 AND 12),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_tenants_pan_hash ON tenants (pan_hash) WHERE pan_hash IS NOT NULL;

CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email TEXT NOT NULL UNIQUE,
    full_name TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    totp_secret_enc BYTEA,
    totp_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE tenant_memberships (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    role rbac_role_enum NOT NULL,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, user_id)
);

CREATE TABLE refresh_tokens (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    token_hash CHAR(64) NOT NULL UNIQUE,
    family_id UUID NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    replaced_by_token_hash CHAR(64),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_refresh_tokens_family ON refresh_tokens (tenant_id, family_id);

CREATE TABLE idempotency_keys (
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    idempotency_key TEXT NOT NULL,
    request_method TEXT NOT NULL,
    request_path TEXT NOT NULL,
    request_hash CHAR(64) NOT NULL,
    response_status INT,
    response_headers JSONB,
    response_body BYTEA,
    locked_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ,
    PRIMARY KEY (tenant_id, idempotency_key)
);

CREATE TABLE parties (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    party_type party_type_enum NOT NULL DEFAULT 'BOTH',
    legal_name TEXT NOT NULL,
    display_name TEXT,
    is_foreign BOOLEAN NOT NULL DEFAULT FALSE,
    country_code CHAR(2) NOT NULL DEFAULT 'IN',
    currency CHAR(3) NOT NULL DEFAULT 'INR',
    gstin TEXT,
    state_code CHAR(2),
    pan_enc BYTEA,
    pan_hash CHAR(64),
    pan_entity_type CHAR(1),
    is_msme BOOLEAN NOT NULL DEFAULT FALSE,
    udyam_number TEXT,
    msme_credit_days SMALLINT NOT NULL DEFAULT 45 CHECK (msme_credit_days IN (15, 45)),
    tax_id_foreign TEXT,
    payment_terms_days SMALLINT NOT NULL DEFAULT 30 CHECK (payment_terms_days >= 0),
    email TEXT,
    phone TEXT,
    address_jsonb JSONB NOT NULL DEFAULT '{}'::jsonb,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id)
);

CREATE INDEX idx_parties_tenant_name ON parties (tenant_id, legal_name);
CREATE INDEX idx_parties_pan_hash ON parties (tenant_id, pan_hash) WHERE pan_hash IS NOT NULL;
CREATE INDEX idx_parties_gstin ON parties (tenant_id, gstin) WHERE gstin IS NOT NULL;

CREATE TABLE accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    code TEXT NOT NULL,
    name TEXT NOT NULL,
    account_type account_type_enum NOT NULL,
    normal_balance normal_balance_enum NOT NULL,
    schedule_iii_group TEXT NOT NULL,
    parent_account_id UUID REFERENCES accounts(id) ON DELETE RESTRICT,
    is_system BOOLEAN NOT NULL DEFAULT FALSE,
    currency CHAR(3) NOT NULL DEFAULT 'INR',
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, code),
    UNIQUE (tenant_id, id)
);

CREATE INDEX idx_accounts_tenant_type ON accounts (tenant_id, account_type);

CREATE TABLE vouchers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    voucher_number TEXT NOT NULL,
    voucher_type voucher_type_enum NOT NULL,
    voucher_date DATE NOT NULL,
    financial_year TEXT NOT NULL CHECK (financial_year ~ '^\d{4}-\d{2}$'),
    narration TEXT NOT NULL,
    reference_type TEXT,
    reference_id UUID,
    reversed_voucher_id UUID REFERENCES vouchers(id) ON DELETE RESTRICT,
    status voucher_status_enum NOT NULL DEFAULT 'DRAFT',
    posted_at TIMESTAMPTZ,
    posted_by UUID REFERENCES users(id) ON DELETE RESTRICT,
    created_by UUID REFERENCES users(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, financial_year, voucher_number),
    UNIQUE (tenant_id, id)
);

CREATE UNIQUE INDEX idx_vouchers_reversed_once
    ON vouchers (tenant_id, reversed_voucher_id)
    WHERE reversed_voucher_id IS NOT NULL;
CREATE INDEX idx_vouchers_tenant_date ON vouchers (tenant_id, voucher_date);
CREATE INDEX idx_vouchers_tenant_status ON vouchers (tenant_id, status);

CREATE TABLE ledger_entries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    voucher_id UUID NOT NULL,
    line_no INT NOT NULL CHECK (line_no > 0),
    account_id UUID NOT NULL,
    party_id UUID,
    debit_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (debit_inr >= 0),
    credit_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (credit_inr >= 0),
    currency CHAR(3) NOT NULL DEFAULT 'INR',
    foreign_amount NUMERIC(19,4) NOT NULL DEFAULT 0,
    fx_rate NUMERIC(19,6) NOT NULL DEFAULT 1 CHECK (fx_rate > 0),
    narration TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, voucher_id) REFERENCES vouchers(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, account_id) REFERENCES accounts(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, party_id) REFERENCES parties(tenant_id, id) ON DELETE RESTRICT,
    UNIQUE (voucher_id, line_no),
    CHECK (
        (debit_inr > 0 AND credit_inr = 0)
        OR (credit_inr > 0 AND debit_inr = 0)
    )
);

CREATE INDEX idx_ledger_entries_tenant_voucher ON ledger_entries (tenant_id, voucher_id);
CREATE INDEX idx_ledger_entries_tenant_account ON ledger_entries (tenant_id, account_id);
CREATE INDEX idx_ledger_entries_tenant_party ON ledger_entries (tenant_id, party_id) WHERE party_id IS NOT NULL;

-- 4. MCA Rule 3(1) Tamper-Evident Audit Trail
CREATE TABLE audit_chain_heads (
    tenant_id UUID PRIMARY KEY REFERENCES tenants(id) ON DELETE RESTRICT,
    last_seq BIGINT NOT NULL DEFAULT 0,
    last_hash CHAR(64) NOT NULL
);

CREATE TABLE audit_logs (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id UUID NOT NULL,
    chain_seq BIGINT NOT NULL,
    actor_user_id UUID,
    actor_role TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('INSERT', 'UPDATE', 'DELETE')),
    table_name TEXT NOT NULL,
    record_id TEXT NOT NULL,
    old_data JSONB,
    new_data JSONB,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    prev_hash CHAR(64) NOT NULL,
    row_hash CHAR(64) NOT NULL,
    UNIQUE (tenant_id, chain_seq)
);

CREATE INDEX idx_audit_logs_tenant_time ON audit_logs (tenant_id, occurred_at);
CREATE INDEX idx_audit_logs_table_record ON audit_logs (tenant_id, table_name, record_id);

-- 5. Double-Entry & Immutability Triggers
CREATE OR REPLACE FUNCTION fn_assert_voucher_balanced() RETURNS TRIGGER AS $$
DECLARE
    v_voucher_id UUID;
    v_voucher vouchers%ROWTYPE;
    v_count INT;
    v_sum_debit NUMERIC(19,4);
    v_sum_credit NUMERIC(19,4);
    v_bad_refs INT;
BEGIN
    IF TG_TABLE_NAME = 'vouchers' THEN
        v_voucher_id := NEW.id;
    ELSE
        v_voucher_id := COALESCE(NEW.voucher_id, OLD.voucher_id);
    END IF;

    SELECT * INTO v_voucher FROM vouchers WHERE id = v_voucher_id;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;

    IF v_voucher.status IN ('POSTED', 'REVERSED') THEN
        SELECT
            COUNT(*),
            COALESCE(SUM(debit_inr), 0),
            COALESCE(SUM(credit_inr), 0)
        INTO v_count, v_sum_debit, v_sum_credit
        FROM ledger_entries
        WHERE voucher_id = v_voucher.id;

        IF v_count < 2 THEN
            RAISE EXCEPTION 'ledger invariant violation: voucher % must have at least 2 entries, found %', v_voucher.id, v_count;
        END IF;

        IF v_sum_debit <> v_sum_credit OR v_sum_debit <= 0 THEN
            RAISE EXCEPTION 'ledger invariant violation: voucher % unbalanced (debit=%, credit=%)', v_voucher.id, v_sum_debit, v_sum_credit;
        END IF;

        -- Verify tenant integrity across entries, accounts, and parties
        SELECT COUNT(*) INTO v_bad_refs
        FROM ledger_entries le
        LEFT JOIN accounts a ON a.id = le.account_id
        LEFT JOIN parties p ON p.id = le.party_id
        WHERE le.voucher_id = v_voucher.id
          AND (
              le.tenant_id <> v_voucher.tenant_id
              OR a.id IS NULL
              OR a.tenant_id <> v_voucher.tenant_id
              OR (le.party_id IS NOT NULL AND (p.id IS NULL OR p.tenant_id <> v_voucher.tenant_id))
          );

        IF v_bad_refs > 0 THEN
            RAISE EXCEPTION 'tenant integrity violation on voucher %', v_voucher.id;
        END IF;
    END IF;

    RETURN NULL;
END;
$$ LANGUAGE plpgsql;

CREATE CONSTRAINT TRIGGER trg_vouchers_balanced
    AFTER INSERT OR UPDATE OF status ON vouchers
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW
    EXECUTE FUNCTION fn_assert_voucher_balanced();

CREATE CONSTRAINT TRIGGER trg_ledger_entries_balanced
    AFTER INSERT OR UPDATE OR DELETE ON ledger_entries
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW
    EXECUTE FUNCTION fn_assert_voucher_balanced();

CREATE OR REPLACE FUNCTION fn_block_posted_voucher_mutation() RETURNS TRIGGER AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF OLD.status IN ('POSTED', 'REVERSED') THEN
            RAISE EXCEPTION 'immutable ledger violation: cannot delete % voucher %', OLD.status, OLD.id;
        END IF;
        RETURN OLD;
    END IF;

    IF OLD.status = 'REVERSED' THEN
        RAISE EXCEPTION 'immutable ledger violation: reversed voucher % cannot be modified', OLD.id;
    END IF;

    IF OLD.status = 'POSTED' THEN
        IF NEW.status = 'REVERSED'
           AND NEW.tenant_id = OLD.tenant_id
           AND NEW.voucher_number = OLD.voucher_number
           AND NEW.voucher_type = OLD.voucher_type
           AND NEW.voucher_date = OLD.voucher_date
           AND NEW.financial_year = OLD.financial_year
           AND NEW.narration = OLD.narration
           AND NEW.posted_at IS NOT DISTINCT FROM OLD.posted_at
           AND NEW.posted_by IS NOT DISTINCT FROM OLD.posted_by THEN
            RETURN NEW;
        END IF;
        RAISE EXCEPTION 'immutable ledger violation: posted voucher % cannot be updated (use a reversal voucher)', OLD.id;
    END IF;

    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_vouchers_immutable
    BEFORE UPDATE OR DELETE ON vouchers
    FOR EACH ROW
    EXECUTE FUNCTION fn_block_posted_voucher_mutation();

CREATE OR REPLACE FUNCTION fn_block_posted_entry_mutation() RETURNS TRIGGER AS $$
DECLARE
    v_status voucher_status_enum;
BEGIN
    IF TG_OP = 'INSERT' THEN
        SELECT status INTO v_status FROM vouchers WHERE id = NEW.voucher_id;
        IF v_status IN ('POSTED', 'REVERSED') THEN
            RAISE EXCEPTION 'immutable ledger violation: cannot add entries to % voucher %', v_status, NEW.voucher_id;
        END IF;
        RETURN NEW;
    END IF;

    SELECT status INTO v_status FROM vouchers WHERE id = OLD.voucher_id;
    IF v_status IN ('POSTED', 'REVERSED') THEN
        RAISE EXCEPTION 'immutable ledger violation: cannot % entry on % voucher %', TG_OP, v_status, OLD.voucher_id;
    END IF;

    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_ledger_entries_immutable
    BEFORE INSERT OR UPDATE OR DELETE ON ledger_entries
    FOR EACH ROW
    EXECUTE FUNCTION fn_block_posted_entry_mutation();

-- 6. MCA Rule 3(1) SHA-256 Hash-Chained Audit Trigger
CREATE OR REPLACE FUNCTION fn_compute_audit_row_hash(
    p_tenant_id UUID,
    p_chain_seq BIGINT,
    p_actor_user_id UUID,
    p_actor_role TEXT,
    p_action TEXT,
    p_table_name TEXT,
    p_record_id TEXT,
    p_old_data JSONB,
    p_new_data JSONB,
    p_occurred_at TIMESTAMPTZ,
    p_prev_hash CHAR(64)
) RETURNS CHAR(64) AS $$
DECLARE
    v_canonical TEXT;
BEGIN
    v_canonical := p_tenant_id::text || '|' ||
                   p_chain_seq::text || '|' ||
                   COALESCE(p_actor_user_id::text, '') || '|' ||
                   p_actor_role || '|' ||
                   p_action || '|' ||
                   p_table_name || '|' ||
                   p_record_id || '|' ||
                   COALESCE(p_old_data::text, '') || '|' ||
                   COALESCE(p_new_data::text, '') || '|' ||
                   to_char(p_occurred_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"') || '|' ||
                   p_prev_hash;
    RETURN encode(digest(convert_to(v_canonical, 'UTF8'), 'sha256'), 'hex');
END;
$$ LANGUAGE plpgsql IMMUTABLE;

CREATE OR REPLACE FUNCTION fn_mca_audit_log() RETURNS TRIGGER AS $$
DECLARE
    v_tenant_id UUID;
    v_record_id TEXT;
    v_old_data JSONB;
    v_new_data JSONB;
    v_actor_id UUID;
    v_actor_role TEXT;
    v_occurred_at TIMESTAMPTZ;
    v_prev_hash CHAR(64);
    v_next_seq BIGINT;
    v_row_hash CHAR(64);
    v_genesis_hash CONSTANT CHAR(64) := repeat('0', 64);
BEGIN
    IF TG_OP = 'INSERT' THEN
        v_new_data := to_jsonb(NEW);
        v_old_data := NULL;
        v_record_id := COALESCE(v_new_data->>'id', '');
        v_tenant_id := CASE WHEN TG_TABLE_NAME = 'tenants' THEN (v_new_data->>'id')::uuid ELSE (v_new_data->>'tenant_id')::uuid END;
    ELSIF TG_OP = 'UPDATE' THEN
        v_new_data := to_jsonb(NEW);
        v_old_data := to_jsonb(OLD);
        v_record_id := COALESCE(v_new_data->>'id', '');
        v_tenant_id := CASE WHEN TG_TABLE_NAME = 'tenants' THEN (v_new_data->>'id')::uuid ELSE (v_new_data->>'tenant_id')::uuid END;
    ELSIF TG_OP = 'DELETE' THEN
        v_old_data := to_jsonb(OLD);
        v_new_data := NULL;
        v_record_id := COALESCE(v_old_data->>'id', '');
        v_tenant_id := CASE WHEN TG_TABLE_NAME = 'tenants' THEN (v_old_data->>'id')::uuid ELSE (v_old_data->>'tenant_id')::uuid END;
    END IF;

    v_actor_id := app_current_actor_id();
    v_actor_role := app_current_actor_role();
    v_occurred_at := clock_timestamp();

    -- Serialize chain progression per tenant without blocking unrelated tenants
    INSERT INTO audit_chain_heads (tenant_id, last_seq, last_hash)
    VALUES (v_tenant_id, 0, v_genesis_hash)
    ON CONFLICT (tenant_id) DO NOTHING;

    SELECT last_seq, last_hash
    INTO v_next_seq, v_prev_hash
    FROM audit_chain_heads
    WHERE tenant_id = v_tenant_id
    FOR UPDATE;

    v_next_seq := v_next_seq + 1;

    v_row_hash := fn_compute_audit_row_hash(
        v_tenant_id,
        v_next_seq,
        v_actor_id,
        v_actor_role,
        TG_OP,
        TG_TABLE_NAME,
        v_record_id,
        v_old_data,
        v_new_data,
        v_occurred_at,
        v_prev_hash
    );

    INSERT INTO audit_logs (
        tenant_id, chain_seq, actor_user_id, actor_role,
        action, table_name, record_id, old_data, new_data,
        occurred_at, prev_hash, row_hash
    ) VALUES (
        v_tenant_id, v_next_seq, v_actor_id, v_actor_role,
        TG_OP, TG_TABLE_NAME, v_record_id, v_old_data, v_new_data,
        v_occurred_at, v_prev_hash, v_row_hash
    );

    UPDATE audit_chain_heads
    SET last_seq = v_next_seq, last_hash = v_row_hash
    WHERE tenant_id = v_tenant_id;

    RETURN NULL;
END;
$$ LANGUAGE plpgsql SECURITY DEFINER;

CREATE OR REPLACE FUNCTION fn_block_audit_log_tamper() RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'MCA Rule 3(1) violation: audit_logs cannot be updated or deleted';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_audit_logs_append_only
    BEFORE UPDATE OR DELETE ON audit_logs
    FOR EACH ROW
    EXECUTE FUNCTION fn_block_audit_log_tamper();

CREATE TRIGGER trg_mca_audit_tenants
    AFTER INSERT OR UPDATE OR DELETE ON tenants
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_memberships
    AFTER INSERT OR UPDATE OR DELETE ON tenant_memberships
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_parties
    AFTER INSERT OR UPDATE OR DELETE ON parties
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_accounts
    AFTER INSERT OR UPDATE OR DELETE ON accounts
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_vouchers
    AFTER INSERT OR UPDATE OR DELETE ON vouchers
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_ledger_entries
    AFTER INSERT OR UPDATE OR DELETE ON ledger_entries
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

-- 7. Row-Level Security (ENABLE + FORCE on every tenant-scoped table)
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_tenants ON tenants
    USING (id = app_current_tenant_id())
    WITH CHECK (id = app_current_tenant_id());

ALTER TABLE tenant_memberships ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_memberships FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_memberships ON tenant_memberships
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE refresh_tokens ENABLE ROW LEVEL SECURITY;
ALTER TABLE refresh_tokens FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_refresh_tokens ON refresh_tokens
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE idempotency_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE idempotency_keys FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_idempotency_keys ON idempotency_keys
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE parties ENABLE ROW LEVEL SECURITY;
ALTER TABLE parties FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_parties ON parties
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE accounts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_accounts ON accounts
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE vouchers ENABLE ROW LEVEL SECURITY;
ALTER TABLE vouchers FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_vouchers ON vouchers
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE ledger_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE ledger_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_ledger_entries ON ledger_entries
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE audit_logs ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_logs FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_audit_logs ON audit_logs
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

-- 8. Least-Privilege Application Grants (if role exists)
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'finos_app') THEN
        GRANT SELECT, INSERT, UPDATE, DELETE ON
            tenants, users, tenant_memberships, refresh_tokens,
            idempotency_keys, parties, accounts, vouchers, ledger_entries
        TO finos_app;
        GRANT SELECT ON audit_logs TO finos_app;
        REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON audit_logs FROM finos_app;
        REVOKE ALL ON audit_chain_heads FROM finos_app;
    END IF;
END
$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TRIGGER IF EXISTS trg_mca_audit_ledger_entries ON ledger_entries;
DROP TRIGGER IF EXISTS trg_mca_audit_vouchers ON vouchers;
DROP TRIGGER IF EXISTS trg_mca_audit_accounts ON accounts;
DROP TRIGGER IF EXISTS trg_mca_audit_parties ON parties;
DROP TRIGGER IF EXISTS trg_mca_audit_memberships ON tenant_memberships;
DROP TRIGGER IF EXISTS trg_mca_audit_tenants ON tenants;
DROP TRIGGER IF EXISTS trg_audit_logs_append_only ON audit_logs;

DROP TRIGGER IF EXISTS trg_ledger_entries_immutable ON ledger_entries;
DROP TRIGGER IF EXISTS trg_vouchers_immutable ON vouchers;
DROP TRIGGER IF EXISTS trg_ledger_entries_balanced ON ledger_entries;
DROP TRIGGER IF EXISTS trg_vouchers_balanced ON vouchers;

DROP FUNCTION IF EXISTS fn_block_audit_log_tamper();
DROP FUNCTION IF EXISTS fn_mca_audit_log();
DROP FUNCTION IF EXISTS fn_compute_audit_row_hash(UUID, BIGINT, UUID, TEXT, TEXT, TEXT, TEXT, JSONB, JSONB, TIMESTAMPTZ, CHAR);
DROP FUNCTION IF EXISTS fn_block_posted_entry_mutation();
DROP FUNCTION IF EXISTS fn_block_posted_voucher_mutation();
DROP FUNCTION IF EXISTS fn_assert_voucher_balanced();

DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS audit_chain_heads;
DROP TABLE IF EXISTS ledger_entries;
DROP TABLE IF EXISTS vouchers;
DROP TABLE IF EXISTS accounts;
DROP TABLE IF EXISTS parties;
DROP TABLE IF EXISTS idempotency_keys;
DROP TABLE IF EXISTS refresh_tokens;
DROP TABLE IF EXISTS tenant_memberships;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS tenants;

DROP FUNCTION IF EXISTS app_current_actor_role();
DROP FUNCTION IF EXISTS app_current_actor_id();
DROP FUNCTION IF EXISTS app_current_tenant_id();

DROP TYPE IF EXISTS voucher_status_enum;
DROP TYPE IF EXISTS voucher_type_enum;
DROP TYPE IF EXISTS normal_balance_enum;
DROP TYPE IF EXISTS account_type_enum;
DROP TYPE IF EXISTS party_type_enum;
DROP TYPE IF EXISTS rbac_role_enum;
DROP TYPE IF EXISTS entity_type_enum;

-- +goose StatementEnd
