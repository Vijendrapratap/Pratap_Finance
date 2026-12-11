-- +goose Up
-- +goose StatementBegin

-- 1. Phase 2C/2D/3 Domain Enums
CREATE TYPE bank_tx_status_enum AS ENUM ('UNMATCHED', 'MATCHED', 'IGNORED');
CREATE TYPE gst_period_status_enum AS ENUM ('OPEN', 'RECONCILED', 'FILED');
CREATE TYPE gstr2b_match_status_enum AS ENUM ('MATCHED', 'VALUE_MISMATCH', 'MISSING_IN_BOOKS', 'MISSING_IN_2B');
CREATE TYPE tax_regime_enum AS ENUM ('NEW', 'OLD');
CREATE TYPE payroll_status_enum AS ENUM ('DRAFT', 'POSTED');

-- 2. Banking & Payment Gateway Accounts
CREATE TABLE bank_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    account_id UUID NOT NULL,
    provider_name TEXT NOT NULL,
    account_label TEXT NOT NULL,
    account_number_masked TEXT NOT NULL DEFAULT '',
    ifsc_or_swift TEXT NOT NULL DEFAULT '',
    currency CHAR(3) NOT NULL DEFAULT 'INR',
    is_gateway BOOLEAN NOT NULL DEFAULT FALSE,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, account_id) REFERENCES accounts(tenant_id, id) ON DELETE RESTRICT,
    UNIQUE (tenant_id, id)
);

CREATE TABLE bank_transactions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    bank_account_id UUID NOT NULL,
    tx_date DATE NOT NULL,
    description TEXT NOT NULL,
    reference_no TEXT NOT NULL DEFAULT '',
    debit_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (debit_inr >= 0),
    credit_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (credit_inr >= 0),
    foreign_amount NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (foreign_amount >= 0),
    currency CHAR(3) NOT NULL DEFAULT 'INR',
    gateway_fee_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (gateway_fee_inr >= 0),
    status bank_tx_status_enum NOT NULL DEFAULT 'UNMATCHED',
    matched_entity_type TEXT,
    matched_entity_id UUID,
    voucher_id UUID,
    document_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, bank_account_id) REFERENCES bank_accounts(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, voucher_id) REFERENCES vouchers(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, document_id) REFERENCES documents(tenant_id, id) ON DELETE SET NULL,
    CHECK ((debit_inr > 0 AND credit_inr = 0) OR (credit_inr > 0 AND debit_inr = 0))
);

CREATE INDEX idx_bank_tx_tenant_status ON bank_transactions (tenant_id, status, tx_date DESC);

-- 3. GST Return Periods & GSTR-2B Reconciliation
CREATE TABLE gst_periods (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    return_period CHAR(6) NOT NULL CHECK (return_period ~ '^\d{6}$'), -- MMYYYY e.g. 112026
    financial_year TEXT NOT NULL CHECK (financial_year ~ '^\d{4}-\d{2}$'),
    gstin TEXT NOT NULL DEFAULT '',
    status gst_period_status_enum NOT NULL DEFAULT 'OPEN',
    gstr1_arn TEXT,
    gstr1_filed_at TIMESTAMPTZ,
    gstr3b_arn TEXT,
    gstr3b_filed_at TIMESTAMPTZ,
    gstr1_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    gstr3b_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, return_period),
    UNIQUE (tenant_id, id)
);

CREATE TABLE gstr2b_entries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    return_period CHAR(6) NOT NULL CHECK (return_period ~ '^\d{6}$'),
    supplier_gstin TEXT NOT NULL,
    supplier_name TEXT NOT NULL DEFAULT '',
    invoice_number TEXT NOT NULL,
    invoice_date DATE NOT NULL,
    taxable_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    cgst_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    sgst_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    igst_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    itc_available BOOLEAN NOT NULL DEFAULT TRUE,
    match_status gstr2b_match_status_enum NOT NULL DEFAULT 'MISSING_IN_BOOKS',
    matched_bill_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, matched_bill_id) REFERENCES bills(tenant_id, id) ON DELETE SET NULL,
    UNIQUE (tenant_id, return_period, supplier_gstin, invoice_number)
);

CREATE INDEX idx_gstr2b_tenant_period ON gstr2b_entries (tenant_id, return_period, match_status);

-- 4. Payroll & Statutory TDS (Sec 192 / PF / PT)
CREATE TABLE employees (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    emp_code TEXT NOT NULL,
    full_name TEXT NOT NULL,
    designation TEXT NOT NULL DEFAULT 'Software Engineer',
    email TEXT NOT NULL DEFAULT '',
    pan_enc BYTEA,
    pan_hash CHAR(64),
    uan_number TEXT NOT NULL DEFAULT '',
    pf_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    esi_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    pt_state CHAR(2) NOT NULL DEFAULT '27',
    tax_regime tax_regime_enum NOT NULL DEFAULT 'NEW',
    annual_ctc_inr NUMERIC(19,4) NOT NULL CHECK (annual_ctc_inr > 0),
    basic_pct NUMERIC(5,2) NOT NULL DEFAULT 50.00 CHECK (basic_pct > 0 AND basic_pct <= 100),
    hra_pct NUMERIC(5,2) NOT NULL DEFAULT 40.00 CHECK (hra_pct >= 0 AND hra_pct <= 100),
    bank_account_no TEXT NOT NULL DEFAULT '',
    bank_ifsc TEXT NOT NULL DEFAULT '',
    joined_on DATE NOT NULL DEFAULT CURRENT_DATE,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, emp_code),
    UNIQUE (tenant_id, id)
);

CREATE TABLE payroll_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    pay_month CHAR(7) NOT NULL CHECK (pay_month ~ '^\d{4}-\d{2}$'), -- YYYY-MM
    financial_year TEXT NOT NULL CHECK (financial_year ~ '^\d{4}-\d{2}$'),
    run_date DATE NOT NULL,
    status payroll_status_enum NOT NULL DEFAULT 'DRAFT',
    total_gross_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    total_pf_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    total_pt_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    total_tds_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    total_net_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    voucher_id UUID,
    created_by UUID REFERENCES users(id) ON DELETE RESTRICT,
    posted_by UUID REFERENCES users(id) ON DELETE RESTRICT,
    posted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, voucher_id) REFERENCES vouchers(tenant_id, id) ON DELETE RESTRICT,
    UNIQUE (tenant_id, pay_month),
    UNIQUE (tenant_id, id)
);

CREATE TABLE payroll_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    payroll_run_id UUID NOT NULL,
    employee_id UUID NOT NULL,
    basic_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    hra_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    special_allowance_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    gross_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    employee_pf_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    employer_pf_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    pt_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    tds_192_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    net_pay_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, payroll_run_id) REFERENCES payroll_runs(tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees(tenant_id, id) ON DELETE RESTRICT,
    UNIQUE (payroll_run_id, employee_id)
);

-- 5. Agentic Financial OS: Proactive Habit Insights & Copilot Conversations
CREATE TABLE agent_insights (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    insight_key TEXT NOT NULL,
    category TEXT NOT NULL CHECK (category IN ('GST_ITC', 'RCM_COMPLIANCE', 'MSME_43BH', 'CASH_HABIT', 'SPEND_BURN', 'TDS_DUE')),
    severity TEXT NOT NULL CHECK (severity IN ('CRITICAL', 'WARN', 'TIP')),
    title TEXT NOT NULL,
    rationale TEXT NOT NULL,
    recommended_action TEXT NOT NULL,
    potential_impact_inr NUMERIC(19,4) NOT NULL DEFAULT 0,
    draft_action_id UUID,
    dismissed BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, insight_key)
);

CREATE TABLE agent_conversations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    title TEXT NOT NULL DEFAULT 'FinOS Copilot',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id)
);

CREATE TABLE agent_messages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    conversation_id UUID NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('user', 'assistant')),
    content TEXT NOT NULL,
    citations_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    draft_action_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, conversation_id) REFERENCES agent_conversations(tenant_id, id) ON DELETE CASCADE
);

-- 6. Seed Default COA Payroll Liability Accounts if Missing (2320 Salary Payable, 2330 PF/PT Payable)
CREATE OR REPLACE FUNCTION fn_seed_payroll_accounts(p_tenant_id UUID) RETURNS VOID AS $$
BEGIN
    INSERT INTO accounts (tenant_id, code, name, account_type, normal_balance, schedule_iii_group, is_system, currency)
    VALUES
        (p_tenant_id, '2320', 'Net Salary Payable', 'LIABILITY', 'CREDIT', 'OTHER_CURRENT_LIABILITIES', TRUE, 'INR'),
        (p_tenant_id, '2330', 'PF & Professional Tax Payable', 'LIABILITY', 'CREDIT', 'OTHER_CURRENT_LIABILITIES', TRUE, 'INR')
    ON CONFLICT (tenant_id, code) DO NOTHING;
END;
$$ LANGUAGE plpgsql;

-- 7. MCA Rule 3(1) Audit Triggers
CREATE TRIGGER trg_mca_audit_bank_accounts
    AFTER INSERT OR UPDATE OR DELETE ON bank_accounts
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_bank_transactions
    AFTER INSERT OR UPDATE OR DELETE ON bank_transactions
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_gst_periods
    AFTER INSERT OR UPDATE OR DELETE ON gst_periods
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_gstr2b_entries
    AFTER INSERT OR UPDATE OR DELETE ON gstr2b_entries
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_employees
    AFTER INSERT OR UPDATE OR DELETE ON employees
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_payroll_runs
    AFTER INSERT OR UPDATE OR DELETE ON payroll_runs
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_payroll_items
    AFTER INSERT OR UPDATE OR DELETE ON payroll_items
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

-- 8. Row-Level Security (ENABLE + FORCE)
ALTER TABLE bank_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE bank_accounts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_bank_accounts ON bank_accounts
    USING (tenant_id = app_current_tenant_id()) WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE bank_transactions ENABLE ROW LEVEL SECURITY;
ALTER TABLE bank_transactions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_bank_transactions ON bank_transactions
    USING (tenant_id = app_current_tenant_id()) WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE gst_periods ENABLE ROW LEVEL SECURITY;
ALTER TABLE gst_periods FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_gst_periods ON gst_periods
    USING (tenant_id = app_current_tenant_id()) WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE gstr2b_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE gstr2b_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_gstr2b_entries ON gstr2b_entries
    USING (tenant_id = app_current_tenant_id()) WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE employees ENABLE ROW LEVEL SECURITY;
ALTER TABLE employees FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_employees ON employees
    USING (tenant_id = app_current_tenant_id()) WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE payroll_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE payroll_runs FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_payroll_runs ON payroll_runs
    USING (tenant_id = app_current_tenant_id()) WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE payroll_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE payroll_items FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_payroll_items ON payroll_items
    USING (tenant_id = app_current_tenant_id()) WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE agent_insights ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_insights FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_agent_insights ON agent_insights
    USING (tenant_id = app_current_tenant_id()) WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE agent_conversations ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_conversations FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_agent_conversations ON agent_conversations
    USING (tenant_id = app_current_tenant_id()) WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE agent_messages ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_messages FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_agent_messages ON agent_messages
    USING (tenant_id = app_current_tenant_id()) WITH CHECK (tenant_id = app_current_tenant_id());

-- 9. Least-Privilege Application Grants
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'finos_app') THEN
        GRANT SELECT, INSERT, UPDATE, DELETE ON
            bank_accounts, bank_transactions, gst_periods, gstr2b_entries,
            employees, payroll_runs, payroll_items,
            agent_insights, agent_conversations, agent_messages
        TO finos_app;
    END IF;
END
$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TRIGGER IF EXISTS trg_mca_audit_payroll_items ON payroll_items;
DROP TRIGGER IF EXISTS trg_mca_audit_payroll_runs ON payroll_runs;
DROP TRIGGER IF EXISTS trg_mca_audit_employees ON employees;
DROP TRIGGER IF EXISTS trg_mca_audit_gstr2b_entries ON gstr2b_entries;
DROP TRIGGER IF EXISTS trg_mca_audit_gst_periods ON gst_periods;
DROP TRIGGER IF EXISTS trg_mca_audit_bank_transactions ON bank_transactions;
DROP TRIGGER IF EXISTS trg_mca_audit_bank_accounts ON bank_accounts;

DROP FUNCTION IF EXISTS fn_seed_payroll_accounts(UUID);

DROP TABLE IF EXISTS agent_messages;
DROP TABLE IF EXISTS agent_conversations;
DROP TABLE IF EXISTS agent_insights;
DROP TABLE IF EXISTS payroll_items;
DROP TABLE IF EXISTS payroll_runs;
DROP TABLE IF EXISTS employees;
DROP TABLE IF EXISTS gstr2b_entries;
DROP TABLE IF EXISTS gst_periods;
DROP TABLE IF EXISTS bank_transactions;
DROP TABLE IF EXISTS bank_accounts;

DROP TYPE IF EXISTS payroll_status_enum;
DROP TYPE IF EXISTS tax_regime_enum;
DROP TYPE IF EXISTS gstr2b_match_status_enum;
DROP TYPE IF EXISTS gst_period_status_enum;
DROP TYPE IF EXISTS bank_tx_status_enum;

-- +goose StatementEnd
