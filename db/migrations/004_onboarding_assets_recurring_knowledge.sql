-- +goose Up
-- +goose StatementBegin

-- 1. Recurring SaaS / Retainer Invoice Schedules
CREATE TABLE recurring_invoices (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    party_id UUID NOT NULL,
    template_name TEXT NOT NULL,
    invoice_kind invoice_kind_enum NOT NULL DEFAULT 'TAX_INVOICE',
    currency CHAR(3) NOT NULL DEFAULT 'INR',
    fx_rate NUMERIC(19,6) NOT NULL DEFAULT 1 CHECK (fx_rate > 0),
    description TEXT NOT NULL,
    hsn_sac_code TEXT NOT NULL DEFAULT '998314',
    unit_price_foreign NUMERIC(19,4) NOT NULL CHECK (unit_price_foreign > 0),
    gst_rate NUMERIC(5,2) NOT NULL DEFAULT 18.00 CHECK (gst_rate >= 0 AND gst_rate <= 28),
    interval_days INT NOT NULL DEFAULT 30 CHECK (interval_days >= 1),
    next_run_date DATE NOT NULL,
    auto_post BOOLEAN NOT NULL DEFAULT FALSE,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    last_invoice_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, party_id) REFERENCES parties(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, last_invoice_id) REFERENCES invoices(tenant_id, id) ON DELETE SET NULL
);

-- 2. Fixed Assets & Depreciation Register (Laptops, GPUs, Servers, Software)
CREATE TABLE fixed_assets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    asset_code TEXT NOT NULL,
    name TEXT NOT NULL,
    category TEXT NOT NULL CHECK (category IN ('COMPUTERS_GPUS', 'SOFTWARE', 'OFFICE_EQUIPMENT')),
    asset_account_id UUID NOT NULL,
    purchase_date DATE NOT NULL,
    cost_inr NUMERIC(19,4) NOT NULL CHECK (cost_inr > 0),
    salvage_value_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (salvage_value_inr >= 0),
    useful_life_months INT NOT NULL DEFAULT 36 CHECK (useful_life_months > 0),
    depreciation_method TEXT NOT NULL DEFAULT 'SLM' CHECK (depreciation_method IN ('SLM', 'WDV')),
    accumulated_dep_inr NUMERIC(19,4) NOT NULL DEFAULT 0 CHECK (accumulated_dep_inr >= 0),
    last_dep_date DATE,
    bill_id UUID,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, asset_account_id) REFERENCES accounts(tenant_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (tenant_id, bill_id) REFERENCES bills(tenant_id, id) ON DELETE SET NULL,
    UNIQUE (tenant_id, asset_code)
);

-- 3. Tenant Financial Knowledge Base & Custom SOPs (Full-Text Indexed)
CREATE TABLE knowledge_articles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    slug TEXT NOT NULL,
    title TEXT NOT NULL,
    category TEXT NOT NULL DEFAULT 'POLICY',
    content TEXT NOT NULL,
    search_tsv TSVECTOR GENERATED ALWAYS AS (to_tsvector('english', coalesce(title, '') || ' ' || coalesce(content, ''))) STORED,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, slug)
);

CREATE INDEX idx_knowledge_articles_tsv ON knowledge_articles USING GIN (search_tsv);

-- 3b. Safe Public Invoice Token Policy & Resolver (view-only, unexpired POSTED invoices only)
CREATE POLICY public_share_token_read_invoices ON invoices
    FOR SELECT
    USING (
        NULLIF(current_setting('app.public_invoice_token', true), '') IS NOT NULL
        AND public_share_token = current_setting('app.public_invoice_token', true)
        AND status = 'POSTED'
        AND public_share_expires_at > now()
    );

CREATE OR REPLACE FUNCTION fn_resolve_invoice_token(p_token TEXT)
RETURNS TABLE (tenant_id UUID, invoice_id UUID) AS $$
BEGIN
    IF NULLIF(trim(p_token), '') IS NULL THEN
        RETURN;
    END IF;
    PERFORM set_config('app.public_invoice_token', trim(p_token), true);
    RETURN QUERY
    SELECT i.tenant_id, i.id
    FROM invoices i
    WHERE i.public_share_token = trim(p_token)
      AND i.status = 'POSTED'
      AND i.public_share_expires_at > now()
    LIMIT 1;
END;
$$ LANGUAGE plpgsql VOLATILE;

-- 4. MCA Rule 3(1) Audit Triggers
CREATE TRIGGER trg_mca_audit_recurring_invoices
    AFTER INSERT OR UPDATE OR DELETE ON recurring_invoices
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_fixed_assets
    AFTER INSERT OR UPDATE OR DELETE ON fixed_assets
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

CREATE TRIGGER trg_mca_audit_knowledge_articles
    AFTER INSERT OR UPDATE OR DELETE ON knowledge_articles
    FOR EACH ROW EXECUTE FUNCTION fn_mca_audit_log();

-- 5. Row-Level Security (ENABLE + FORCE)
ALTER TABLE recurring_invoices ENABLE ROW LEVEL SECURITY;
ALTER TABLE recurring_invoices FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_recurring_invoices ON recurring_invoices
    USING (tenant_id = app_current_tenant_id()) WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE fixed_assets ENABLE ROW LEVEL SECURITY;
ALTER TABLE fixed_assets FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_fixed_assets ON fixed_assets
    USING (tenant_id = app_current_tenant_id()) WITH CHECK (tenant_id = app_current_tenant_id());

ALTER TABLE knowledge_articles ENABLE ROW LEVEL SECURITY;
ALTER TABLE knowledge_articles FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation_knowledge_articles ON knowledge_articles
    USING (tenant_id = app_current_tenant_id()) WITH CHECK (tenant_id = app_current_tenant_id());

-- 6. Least-Privilege Application Grants
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'finos_app') THEN
        GRANT SELECT, INSERT, UPDATE, DELETE ON
            recurring_invoices, fixed_assets, knowledge_articles
        TO finos_app;
    END IF;
END
$$;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TRIGGER IF EXISTS trg_mca_audit_knowledge_articles ON knowledge_articles;
DROP TRIGGER IF EXISTS trg_mca_audit_fixed_assets ON fixed_assets;
DROP TRIGGER IF EXISTS trg_mca_audit_recurring_invoices ON recurring_invoices;

DROP FUNCTION IF EXISTS fn_resolve_invoice_token(TEXT);
DROP POLICY IF EXISTS public_share_token_read_invoices ON invoices;
DROP TABLE IF EXISTS knowledge_articles;
DROP TABLE IF EXISTS fixed_assets;
DROP TABLE IF EXISTS recurring_invoices;

-- +goose StatementEnd
