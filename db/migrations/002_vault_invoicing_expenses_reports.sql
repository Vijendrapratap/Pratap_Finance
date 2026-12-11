-- +goose Up
-- +goose StatementBegin

-- 1. Phase 2 Domain Enums
CREATE TYPE doc_category_enum AS ENUM (
    'SALES_INVOICE_PDF', 'VENDOR_BILL', 'EXPENSE_RECEIPT',
    'BANK_STATEMENT', 'FIRC_EFIRA', 'PAYSLIP',
    'GST_CHALLAN', 'LUT_CERT', 'CONTRACT', 'OTHER'
);

CREATE TYPE ocr_status_enum AS ENUM ('NONE', 'PENDING', 'EXTRACTED', 'REVIEWED', 'FAILED');

CREATE TYPE invoice_kind_enum AS ENUM (
    'TAX_INVOICE', 'EXPORT_LUT', 'BILL_OF_SUPPLY',
    'CREDIT_NOTE', 'DEBIT_NOTE', 'PROFORMA'
);

CREATE TYPE supply_type_enum AS ENUM (
    'INTRA_STATE', 'INTER_STATE', 'EXPORT_LUT', 'EXPORT_WITH_TAX', 'SEZ'
);

CREATE TYPE doc_post_status_enum AS ENUM ('DRAFT', 'POSTED', 'CANCELLED');
CREATE TYPE payment_status_enum AS ENUM ('UNPAID', 'PARTIAL', 'PAID');
CREATE TYPE tds_section_enum AS ENUM ('NONE', '194C', '194J', '194I', '195', '192');
CREATE TYPE draft_action_status_enum AS ENUM ('PENDING_APPROVAL', 'APPROVED', 'REJECTED', 'EXECUTED', 'EXPIRED');
CREATE TYPE draft_confidence_enum AS ENUM ('HIGH', 'MEDIUM', 'LOW');

-- 2. Tenant Profile & Business Mode (Tech Startup first, extensible to any business)
CREATE TABLE tenant_profiles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL UNIQUE REFERENCES tenants(id) ON DELETE RESTRICT,
    business_mode TEXT NOT NULL DEFAULT 'TECH_STARTUP'
        CHECK (business_mode IN ('TECH_STARTUP', 'SERVICES_AGENCY', 'TRADING_RETAIL', 'MANUFACTURING')),
    upi_id TEXT,
    bank_name TEXT,
    bank_account_no TEXT,
    bank_ifsc TEXT,
    invoice_terms TEXT NOT NULL DEFAULT 'Payment due within 30 days. Quote invoice number on wire/NEFT.',
    default_sac_code TEXT NOT NULL DEFAULT '998314',
    auto_rcm_foreign_saas BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 3. Atomic Gap-Free Per-FY Document Numbering Sequences
CREATE TABLE doc_sequences (
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    financial_year TEXT NOT NULL CHECK (financial_year ~ '^\d{4}-\d{2}$'),
    doc_type TEXT NOT NULL,
    prefix TEXT NOT NULL,
    last_number BIGINT NOT NULL DEFAULT 0 CHECK (last_number >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, financial_year, doc_type)
);

-- 4. HSN / SAC Items & Services Catalog
CREATE TABLE items_services (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    code TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL DEFAULT 'SERVICE' CHECK (kind IN ('SERVICE', 'GOODS')),
    hsn_sac_code TEXT NOT NULL DEFAULT '998314',
    gst_rate NUMERIC(5,2) NOT NULL DEFAULT 18.00 CHECK (gst_rate >= 0 AND gst_rate <= 28),
    unit TEXT NOT NULL DEFAULT 'UNIT',
    default_price NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (default_price >= 0),
    currency CHAR(3) NOT NULL DEFAULT 'INR',
    income_account_id UUID,
    expense_account_id UUID,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, income_account_id) REFERENCES accounts(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, expense_account_id) REFERENCES accounts(tenant_id, id) ON DELETE RESTRICT,
    UNIQUE (tenant_id, code),
    UNIQUE (tenant_id, id)
);

CREATE INDEX idx_items_services_tenant ON items_services (tenant_id, active, name);

-- 5. Document Vault (MinIO / S3 backed binary metadata + OCR JSON)
CREATE TABLE documents (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    file_key TEXT NOT NULL,
    file_name TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    byte_size BIGINT NOT NULL CHECK (byte_size >= 0),
    sha256_checksum CHAR(64) NOT NULL,
    doc_category doc_category_enum NOT NULL DEFAULT 'OTHER',
    financial_year TEXT NOT NULL CHECK (financial_year ~ '^\d{4}-\d{2}$'),
    ocr_status ocr_status_enum NOT NULL DEFAULT 'NONE',
    extracted_json JSONB,
    confidence draft_confidence_enum,
    tags TEXT[] NOT NULL DEFAULT '{}',
    notes TEXT NOT NULL DEFAULT '',
    uploaded_by UUID REFERENCES users(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, file_key)
);

CREATE INDEX idx_documents_tenant_fy_cat ON documents (tenant_id, financial_year, doc_category, created_at DESC);

CREATE TABLE document_links (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    document_id UUID NOT NULL,
    entity_type TEXT NOT NULL CHECK (entity_type IN ('INVOICE', 'BILL', 'VOUCHER', 'PARTY', 'PAYROLL_RUN', 'GST_RETURN')),
    entity_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, document_id) REFERENCES documents(tenant_id, id) ON DELETE CASCADE,
    UNIQUE (tenant_id, document_id, entity_type, entity_id)
);

CREATE INDEX idx_document_links_entity ON document_links (tenant_id, entity_type, entity_id);

-- 6. Sales Invoices, Export LUT Invoices & Notes
CREATE TABLE invoices (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    invoice_number TEXT NOT NULL,
    invoice_kind invoice_kind_enum NOT NULL DEFAULT 'TAX_INVOICE',
    supply_type supply_type_enum NOT NULL DEFAULT 'INTRA_STATE',
    party_id UUID NOT NULL,
    invoice_date DATE NOT NULL,
    due_date DATE NOT NULL,
    financial_year TEXT NOT NULL CHECK (financial_year ~ '^\d{4}-\d{2}$'),
    place_of_supply_state CHAR(2),
    currency CHAR(3) NOT NULL DEFAULT 'INR',
    fx_rate NUMERIC(19,6) NOT NULL DEFAULT 1 CHECK (fx_rate > 0),
    lut_arn TEXT,
    is_gst_inclusive BOOLEAN NOT NULL DEFAULT FALSE,
    subtotal_foreign NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (subtotal_foreign >= 0),
    subtotal_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (subtotal_inr >= 0),
    discount_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (discount_inr >= 0),
    cgst_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (cgst_inr >= 0),
    sgst_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (sgst_inr >= 0),
    igst_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (igst_inr >= 0),
    total_foreign NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (total_foreign >= 0),
    total_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (total_inr >= 0),
    amount_paid_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (amount_paid_inr >= 0),
    status doc_post_status_enum NOT NULL DEFAULT 'DRAFT',
    payment_status payment_status_enum NOT NULL DEFAULT 'UNPAID',
    irn TEXT,
    ack_no TEXT,
    public_share_token TEXT UNIQUE,
    public_share_expires_at TIMESTAMPTZ,
    notes TEXT NOT NULL DEFAULT '',
    voucher_id UUID,
    pdf_document_id UUID,
    created_by UUID REFERENCES users(id) ON DELETE RESTRICT,
    posted_by UUID REFERENCES users(id) ON DELETE RESTRICT,
    posted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, party_id) REFERENCES parties(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, voucher_id) REFERENCES vouchers(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, pdf_document_id) REFERENCES documents(tenant_id, id) ON DELETE SET NULL,
    UNIQUE (tenant_id, financial_year, invoice_number),
    UNIQUE (tenant_id, id),
    CHECK (cgst_inr = sgst_inr)
);

CREATE INDEX idx_invoices_tenant_date ON invoices (tenant_id, financial_year, invoice_date DESC);
CREATE INDEX idx_invoices_party_status ON invoices (tenant_id, party_id, payment_status);

CREATE TABLE invoice_lines (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    invoice_id UUID NOT NULL,
    line_no INT NOT NULL CHECK (line_no > 0),
    item_id UUID,
    description TEXT NOT NULL,
    hsn_sac_code TEXT NOT NULL DEFAULT '998314',
    quantity NUMERIC(19,4) NOT NULL DEFAULT 1 CHECK (quantity > 0),
    unit_price_foreign NUMERIC(19,4) NOT NULL CHECK (unit_price_foreign >= 0),
    discount_pct NUMERIC(5,2) NOT NULL DEFAULT 0 CHECK (discount_pct >= 0 AND discount_pct <= 100),
    taxable_inr NUMERIC(19,4) NOT NULL CHECK (taxable_inr >= 0),
    gst_rate NUMERIC(5,2) NOT NULL DEFAULT 0 CHECK (gst_rate >= 0 AND gst_rate <= 28),
    cgst_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (cgst_inr >= 0),
    sgst_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (sgst_inr >= 0),
    igst_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (igst_inr >= 0),
    line_total_inr NUMERIC(19,4) NOT NULL CHECK (line_total_inr >= 0),
    account_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES invoices(tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, item_id) REFERENCES items_services(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, account_id) REFERENCES accounts(tenant_id, id) ON DELETE RESTRICT,
    UNIQUE (invoice_id, line_no),
    CHECK (cgst_inr = sgst_inr)
);

-- 7. Vendor Bills & Expense Invoices (Procure-to-Pay + RCM + TDS + MSME tracking)
CREATE TABLE bills (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    bill_number TEXT NOT NULL,
    supplier_invoice_no TEXT NOT NULL,
    party_id UUID NOT NULL,
    bill_date DATE NOT NULL,
    due_date DATE NOT NULL,
    financial_year TEXT NOT NULL CHECK (financial_year ~ '^\d{4}-\d{2}$'),
    supply_type supply_type_enum NOT NULL DEFAULT 'INTRA_STATE',
    currency CHAR(3) NOT NULL DEFAULT 'INR',
    fx_rate NUMERIC(19,6) NOT NULL DEFAULT 1 CHECK (fx_rate > 0),
    is_rcm BOOLEAN NOT NULL DEFAULT FALSE,
    tds_section tds_section_enum NOT NULL DEFAULT 'NONE',
    tds_rate NUMERIC(5,2) NOT NULL DEFAULT 0 CHECK (tds_rate >= 0 AND tds_rate <= 30),
    tds_amount_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (tds_amount_inr >= 0),
    subtotal_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (subtotal_inr >= 0),
    cgst_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (cgst_inr >= 0),
    sgst_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (sgst_inr >= 0),
    igst_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (igst_inr >= 0),
    rcm_igst_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (rcm_igst_inr >= 0),
    total_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (total_inr >= 0),
    net_payable_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (net_payable_inr >= 0),
    amount_paid_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (amount_paid_inr >= 0),
    status doc_post_status_enum NOT NULL DEFAULT 'DRAFT',
    payment_status payment_status_enum NOT NULL DEFAULT 'UNPAID',
    itc_eligible BOOLEAN NOT NULL DEFAULT TRUE,
    notes TEXT NOT NULL DEFAULT '',
    voucher_id UUID,
    document_id UUID,
    created_by UUID REFERENCES users(id) ON DELETE RESTRICT,
    posted_by UUID REFERENCES users(id) ON DELETE RESTRICT,
    posted_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, party_id) REFERENCES parties(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, voucher_id) REFERENCES vouchers(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, document_id) REFERENCES documents(tenant_id, id) ON DELETE SET NULL,
    UNIQUE (tenant_id, financial_year, bill_number),
    UNIQUE (tenant_id, id),
    CHECK (cgst_inr = sgst_inr)
);

CREATE UNIQUE INDEX idx_bills_no_duplicate_supplier_inv
    ON bills (tenant_id, party_id, supplier_invoice_no, financial_year)
    WHERE status <> 'CANCELLED';

CREATE INDEX idx_bills_tenant_date ON bills (tenant_id, financial_year, bill_date DESC);

CREATE TABLE bill_lines (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    bill_id UUID NOT NULL,
    line_no INT NOT NULL CHECK (line_no > 0),
    description TEXT NOT NULL,
    hsn_sac_code TEXT NOT NULL DEFAULT '998314',
    quantity NUMERIC(19,4) NOT NULL DEFAULT 1 CHECK (quantity > 0),
    unit_price_foreign NUMERIC(19,4) NOT NULL CHECK (unit_price_foreign >= 0),
    taxable_inr NUMERIC(19,4) NOT NULL CHECK (taxable_inr >= 0),
    gst_rate NUMERIC(5,2) NOT NULL DEFAULT 0 CHECK (gst_rate >= 0 AND gst_rate <= 28),
    cgst_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (cgst_inr >= 0),
    sgst_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (sgst_inr >= 0),
    igst_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (igst_inr >= 0),
    line_total_inr NUMERIC(19,4) NOT NULL CHECK (line_total_inr >= 0),
    expense_account_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, bill_id) REFERENCES bills(tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, expense_account_id) REFERENCES accounts(tenant_id, id) ON DELETE RESTRICT,
    UNIQUE (bill_id, line_no),
    CHECK (cgst_inr = sgst_inr)
);

-- 8. AI Safety Boundary: Agent Draft Actions (PENDING_APPROVAL -> deterministic execution)
CREATE TABLE agent_draft_actions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    agent_name TEXT NOT NULL,
    action_type TEXT NOT NULL,
    title TEXT NOT NULL,
    rationale TEXT NOT NULL,
    confidence draft_confidence_enum NOT NULL DEFAULT 'MEDIUM',
    payload_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    debit_credit_preview JSONB NOT NULL DEFAULT '[]'::jsonb,
    validation_errors JSONB NOT NULL DEFAULT '[]'::jsonb,
    document_id UUID,
    status draft_action_status_enum NOT NULL DEFAULT 'PENDING_APPROVAL',
    reviewed_by UUID REFERENCES users(id) ON DELETE RESTRICT,
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, document_id) REFERENCES documents(tenant_id, id) ON DELETE SET NULL
);

CREATE INDEX idx_agent_drafts_tenant_status ON agent_draft_actions (tenant_id, status, created_at DESC);

-- 9. MCA Rule 3(1) Audit Triggers on Phase 2 Tables
CREATE TRIGGER trg_mca_audit_tenant_profiles
    AFTER INSERT OR UPDATE OR DELETE ON tenant_profiles
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_items_services
    AFTER INSERT OR UPDATE OR DELETE ON items_services
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_documents
    AFTER INSERT OR UPDATE OR DELETE ON documents
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_invoices
    AFTER INSERT OR UPDATE OR DELETE ON invoices
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_invoice_lines
    AFTER INSERT OR UPDATE OR DELETE ON invoice_lines
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_bills
    AFTER INSERT OR UPDATE OR DELETE ON bills
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_bill_lines
    AFTER INSERT OR UPDATE OR DELETE ON bill_lines
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_agent_drafts
    AFTER INSERT OR UPDATE OR DELETE ON agent_draft_actions
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

-- 10. Row-Level Security (ENABLE + FORCE on every tenant-scoped table)
ALTER TABLE tenant_profiles ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_profiles FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_tenant_profiles ON tenant_profiles
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE doc_sequences ENABLE ROW LEVEL SECURITY;
ALTER TABLE doc_sequences FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_doc_sequences ON doc_sequences
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE items_services ENABLE ROW LEVEL SECURITY;
ALTER TABLE items_services FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_items_services ON items_services
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE documents ENABLE ROW LEVEL SECURITY;
ALTER TABLE documents FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_documents ON documents
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE document_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE document_links FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_document_links ON document_links
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE invoices ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoices FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_invoices ON invoices
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE invoice_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE invoice_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_invoice_lines ON invoice_lines
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE bills ENABLE ROW LEVEL SECURITY;
ALTER TABLE bills FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_bills ON bills
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE bill_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE bill_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_bill_lines ON bill_lines
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE agent_draft_actions ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_draft_actions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_agent_drafts ON agent_draft_actions
    USING (tenant_id = app_current_tenant_id())
    WITH CHECK (tenant_id = app_current_tenant_id());

-- 11. Least-Privilege Application Grants
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'finos_app') THEN
        GRANT SELECT, INSERT, UPDATE, DELETE ON
            tenant_profiles, doc_sequences, items_services,
            documents, document_links, invoices, invoice_lines,
            bills, bill_lines, agent_draft_actions
        TO finos_app;
    END IF;
END
$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TRIGGER IF EXISTS trg_mca_audit_agent_drafts ON agent_draft_actions;
DROP TRIGGER IF EXISTS trg_mca_audit_bill_lines ON bill_lines;
DROP TRIGGER IF EXISTS trg_mca_audit_bills ON bills;
DROP TRIGGER IF EXISTS trg_mca_audit_invoice_lines ON invoice_lines;
DROP TRIGGER IF EXISTS trg_mca_audit_invoices ON invoices;
DROP TRIGGER IF EXISTS trg_mca_audit_documents ON documents;
DROP TRIGGER IF EXISTS trg_mca_audit_items_services ON items_services;
DROP TRIGGER IF EXISTS trg_mca_audit_tenant_profiles ON tenant_profiles;

DROP TABLE IF EXISTS agent_draft_actions;
DROP TABLE IF EXISTS bill_lines;
DROP TABLE IF EXISTS bills;
DROP TABLE IF EXISTS invoice_lines;
DROP TABLE IF EXISTS invoices;
DROP TABLE IF EXISTS document_links;
DROP TABLE IF EXISTS documents;
DROP TABLE IF EXISTS items_services;
DROP TABLE IF EXISTS doc_sequences;
DROP TABLE IF EXISTS tenant_profiles;

DROP TYPE IF EXISTS draft_confidence_enum;
DROP TYPE IF EXISTS draft_action_status_enum;
DROP TYPE IF EXISTS tds_section_enum;
DROP TYPE IF EXISTS payment_status_enum;
DROP TYPE IF EXISTS doc_post_status_enum;
DROP TYPE IF EXISTS supply_type_enum;
DROP TYPE IF EXISTS invoice_kind_enum;
DROP TYPE IF EXISTS ocr_status_enum;
DROP TYPE IF EXISTS doc_category_enum;

-- +goose StatementEnd
