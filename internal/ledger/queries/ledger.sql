-- name: CreateTenant :one
INSERT INTO tenants (
    id, legal_name, entity_type, cin, gstin, state_code,
    pan_enc, pan_hash, tan_enc, active_lut_arn, lut_valid_from, lut_valid_to,
    base_currency, fy_start_month
) VALUES (
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9, $10, $11, $12,
    $13, $14
)
RETURNING *;

-- name: GetTenant :one
SELECT * FROM tenants WHERE id = $1;

-- name: CreateParty :one
INSERT INTO parties (
    tenant_id, party_type, legal_name, display_name, is_foreign,
    country_code, currency, gstin, state_code, pan_enc, pan_hash,
    pan_entity_type, is_msme, udyam_number, msme_credit_days,
    tax_id_foreign, payment_terms_days, email, phone, address_jsonb
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9, $10, $11,
    $12, $13, $14, $15,
    $16, $17, $18, $19, $20
)
RETURNING *;

-- name: ListParties :many
SELECT * FROM parties
WHERE tenant_id = $1 AND active = TRUE
ORDER BY legal_name ASC;

-- name: GetPartyByID :one
SELECT * FROM parties
WHERE tenant_id = $1 AND id = $2;

-- name: GetPartyByPANHash :one
SELECT * FROM parties
WHERE tenant_id = $1 AND pan_hash = $2
LIMIT 1;

-- name: CreateAccount :one
INSERT INTO accounts (
    tenant_id, code, name, account_type, normal_balance,
    schedule_iii_group, parent_account_id, is_system, currency
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9
)
ON CONFLICT (tenant_id, code) DO UPDATE
SET name = EXCLUDED.name,
    schedule_iii_group = EXCLUDED.schedule_iii_group,
    updated_at = now()
RETURNING *;

-- name: ListAccounts :many
SELECT * FROM accounts
WHERE tenant_id = $1 AND active = TRUE
ORDER BY code ASC;

-- name: GetAccountByCode :one
SELECT * FROM accounts
WHERE tenant_id = $1 AND code = $2;

-- name: CreateDraftVoucher :one
INSERT INTO vouchers (
    id, tenant_id, voucher_number, voucher_type, voucher_date,
    financial_year, narration, reference_type, reference_id,
    reversed_voucher_id, status, created_by
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9,
    $10, 'DRAFT', $11
)
RETURNING *;

-- name: InsertLedgerEntry :one
INSERT INTO ledger_entries (
    id, tenant_id, voucher_id, line_no, account_id, party_id,
    debit_inr, credit_inr, currency, foreign_amount, fx_rate, narration
) VALUES (
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9, $10, $11, $12
)
RETURNING *;

-- name: MarkVoucherPosted :one
UPDATE vouchers
SET status = 'POSTED',
    posted_at = now(),
    posted_by = $2,
    updated_at = now()
WHERE id = $1 AND tenant_id = $3 AND status = 'DRAFT'
RETURNING *;

-- name: MarkVoucherReversed :one
UPDATE vouchers
SET status = 'REVERSED',
    updated_at = now()
WHERE id = $1 AND tenant_id = $2 AND status = 'POSTED'
RETURNING *;

-- name: GetVoucherByID :one
SELECT * FROM vouchers
WHERE tenant_id = $1 AND id = $2;

-- name: ListLedgerEntriesByVoucher :many
SELECT * FROM ledger_entries
WHERE tenant_id = $1 AND voucher_id = $2
ORDER BY line_no ASC;

-- name: GetTrialBalance :many
SELECT
    a.id AS account_id,
    a.code,
    a.name,
    a.account_type,
    a.normal_balance,
    a.schedule_iii_group,
    COALESCE(SUM(CASE WHEN v.id IS NOT NULL THEN le.debit_inr ELSE 0 END), 0)::numeric(19,4) AS total_debit,
    COALESCE(SUM(CASE WHEN v.id IS NOT NULL THEN le.credit_inr ELSE 0 END), 0)::numeric(19,4) AS total_credit
FROM accounts a
LEFT JOIN ledger_entries le ON le.account_id = a.id AND le.tenant_id = a.tenant_id
LEFT JOIN vouchers v ON v.id = le.voucher_id AND v.status IN ('POSTED', 'REVERSED') AND v.financial_year = $2
WHERE a.tenant_id = $1
  AND a.active = TRUE
GROUP BY a.id, a.code, a.name, a.account_type, a.normal_balance, a.schedule_iii_group
ORDER BY a.code ASC;

-- name: GetPartyLedger :many
SELECT
    v.id AS voucher_id,
    v.voucher_number,
    v.voucher_type,
    v.voucher_date,
    v.financial_year,
    v.narration AS voucher_narration,
    a.code AS account_code,
    a.name AS account_name,
    le.line_no,
    le.debit_inr,
    le.credit_inr,
    le.currency,
    le.foreign_amount,
    le.fx_rate,
    COALESCE(le.narration, v.narration) AS line_narration,
    SUM(le.debit_inr - le.credit_inr) OVER (
        ORDER BY v.voucher_date ASC, v.created_at ASC, le.line_no ASC
        ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW
    )::numeric(19,4) AS running_balance_inr
FROM ledger_entries le
JOIN vouchers v ON v.id = le.voucher_id
JOIN accounts a ON a.id = le.account_id
WHERE le.tenant_id = $1
  AND le.party_id = $2
  AND v.status IN ('POSTED', 'REVERSED')
  AND v.voucher_date BETWEEN $3 AND $4
ORDER BY v.voucher_date ASC, v.created_at ASC, le.line_no ASC;

-- name: GetAgeingReport :many
SELECT
    p.id AS party_id,
    p.legal_name,
    p.party_type,
    p.is_msme,
    p.msme_credit_days,
    COALESCE(SUM(CASE WHEN ($2::date - v.voucher_date) <= 15 THEN le.debit_inr - le.credit_inr ELSE 0 END), 0)::numeric(19,4) AS bucket_0_15,
    COALESCE(SUM(CASE WHEN ($2::date - v.voucher_date) BETWEEN 16 AND 30 THEN le.debit_inr - le.credit_inr ELSE 0 END), 0)::numeric(19,4) AS bucket_16_30,
    COALESCE(SUM(CASE WHEN ($2::date - v.voucher_date) BETWEEN 31 AND 45 THEN le.debit_inr - le.credit_inr ELSE 0 END), 0)::numeric(19,4) AS bucket_31_45,
    COALESCE(SUM(CASE WHEN ($2::date - v.voucher_date) BETWEEN 46 AND 90 THEN le.debit_inr - le.credit_inr ELSE 0 END), 0)::numeric(19,4) AS bucket_46_90,
    COALESCE(SUM(CASE WHEN ($2::date - v.voucher_date) > 90 THEN le.debit_inr - le.credit_inr ELSE 0 END), 0)::numeric(19,4) AS bucket_90_plus,
    COALESCE(SUM(le.debit_inr - le.credit_inr), 0)::numeric(19,4) AS net_balance
FROM parties p
JOIN ledger_entries le ON le.party_id = p.id AND le.tenant_id = p.tenant_id
JOIN vouchers v ON v.id = le.voucher_id AND v.status IN ('POSTED', 'REVERSED') AND v.voucher_date <= $2::date
JOIN accounts a ON a.id = le.account_id AND a.code LIKE ANY($3::text[])
WHERE p.tenant_id = $1
GROUP BY p.id, p.legal_name, p.party_type, p.is_msme, p.msme_credit_days
HAVING COALESCE(SUM(le.debit_inr - le.credit_inr), 0) <> 0
ORDER BY p.legal_name ASC;

-- name: ListAuditLogsForVerification :many
SELECT
    id,
    tenant_id,
    chain_seq,
    actor_user_id,
    actor_role,
    action,
    table_name,
    record_id,
    COALESCE(old_data::text, '')::text AS old_data_text,
    COALESCE(new_data::text, '')::text AS new_data_text,
    to_char(occurred_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"')::text AS occurred_at_utc,
    prev_hash,
    row_hash
FROM audit_logs
WHERE tenant_id = $1
ORDER BY chain_seq ASC;
