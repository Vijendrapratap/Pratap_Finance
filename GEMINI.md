# GEMINI.md — Master Engineering, Accounting & Design Specification

## Product Identity
You are building **FinOS** (working name), an enterprise-grade, AI-native Indian Accounting, Payroll, Tax, and Export Compliance OS built for modern Indian solopreneurs, OPCs, Pvt Ltd startups, and agencies serving global (US, UAE, EU) and domestic clients.

## Non-Negotiable Architecture & Backend Rules (Go 1.23+)
1. **Architecture:** Go Modular Monolith (`cmd/api`, `cmd/worker`, `internal/{platform,ledger,knowledge,agent,invoicing,gateways,expenses,payroll,assets,compliance}`).
2. **Core Stack:** `go-chi/chi/v5`, `pgx/v5`, `sqlc` (NO GORM on financial tables), `goose` migrations, `riverqueue/river` (Postgres-native background jobs), `shopspring/decimal`, `log/slog`, OpenTelemetry.
3. **Exact Decimal Math:** NEVER use `float32` or `float64` for money, tax rates, FX rates, or depreciation. Always use `decimal.Decimal` in Go and `NUMERIC(19,4)` in PostgreSQL.
4. **Immutable Double-Entry Ledger:** Every posted voucher (`status = 'POSTED'`) MUST assert `SUM(debit) == SUM(credit)` and `COUNT(entries) >= 2` at the PostgreSQL trigger level. Posted vouchers and `ledger_entries` can NEVER be updated or deleted—only reversed via a linked Reversal Voucher or Credit/Debit Note.
5. **MCA Rule 3(1) Tamper-Evident Audit Log:** Every financial, tax, payroll, asset, and master table must have a non-disableable PostgreSQL trigger logging `(tenant_id, actor_user_id, actor_role, action, table_name, record_id, old_data, new_data, occurred_at, prev_hash, row_hash)` using SHA-256 hash chaining. Application DB role must NOT have UPDATE/DELETE privileges on `audit_logs`.
6. **Multi-Tenant Security:** Every tenant-scoped table MUST have `tenant_id UUID NOT NULL` with PostgreSQL `ENABLE` and `FORCE ROW LEVEL SECURITY`. Every DB transaction must call `SELECT set_config('app.current_tenant_id', $1, true)`.
7. **Deployment & Migration Guard:** Enforce a `DB_CONFIRM_HOST` check on destructive/production migrations (inspired by HisaabKro) and store all timestamps in UTC (`TIMESTAMPTZ`) while evaluating Indian Financial Years (April 1 – March 31) strictly in `Asia/Kolkata`.
8. **AI Safety Boundary:** LLMs and Agents NEVER execute raw SQL or write directly to `vouchers` or `ledger_entries`. Agents write proposals ONLY to `agent_draft_actions` (`PENDING_APPROVAL`) with a plain-English rationale and debit/credit preview. Final posting happens ONLY via deterministic Go services after human approval (or verified idempotent deterministic rules).
9. **Prompt-Injection Isolation:** External PDFs, emails, and gateway CSVs are untrusted input. Extract structured JSON in a zero-tool sandbox call, validate with strict Go structs, strip control characters, and never pass raw untrusted document text into tool-calling agents.

## Anti-AI-Slop Frontend Design System (Next.js App Router + Tailwind + shadcn/ui primitives)
You MUST design a timeless, architectural, high-trust financial interface (reference quality: Mercury, Linear, Ramp, Stripe Dashboard—elevating HisaabKro's speed and clarity).

### STRICT VISUAL BANS (Zero Tolerance)
- NO neon purple/blue/pink gradients, glowing mesh backgrounds, or glassmorphism cards.
- NO generic sparkle/wand AI icons slapped onto every header or button.
- NO emoji clutter in navigation, KPI cards, or table headers.
- NO oversized marketing hero cards inside the app shell or decorative SaaS illustrations.
- NO unaligned numbers in tables.

### MANDATORY DESIGN TOKENS & ERGONOMICS
- **Color System (Architectural Light Default + Optional Carbon Dark):**
  - Canvas Background: Warm Alabaster `#F4F1E8` (Dark: `#0A0A0B`)
  - Secondary / Subtle Surface: Bone `#EAE5D6` (Dark: `#141416`)
  - Elevated Card Surface: Crisp White `#FFFFFF` with 1px hairline border `#E2DDD0` (Dark: `#18181B` with `#27272A` border)
  - Primary Ink & Primary CTA: Onyx Carbon `#0A0A0B` with crisp white text
  - Muted Secondary Ink: `#57534E`
  - Brand Accent (used sparingly for active borders, focus rings, key badges): Royal Gold `#B59449` / `#C9A961`
  - Semantic Financial Status (muted, never neon): Reconciled `#166534` (bg `#DCFCE7`), Pending/Action `#92400E` (bg `#FEF3C7`), Statutory Overdue `#991B1B` (bg `#FEE2E2`).
- **Typography:**
  - UI & Data: `Inter` or `Geist Sans`.
  - Brand Wordmark / Executive Report Headings (sparingly): `Newsreader` or `Instrument Serif`.
  - Financial Figures, GSTINs, PANs, Invoice IDs, Hash Chains: `JetBrains Mono` or `Inter` with mandatory `tabular-nums` (`font-variant-numeric: tabular-nums`) and right-aligned numeric columns.
- **Interaction & Dual-Mode UX:**
  - Slim persistent left navigation rail (240px), top global search/command bar (`Cmd+K`), keyboard shortcuts (`J`/`K` navigate rows, `A` approve draft, `N` new invoice).
  - **Founder Mode vs. CA Mode Switch:** Founder Mode hides debits/credits behind plain English ("Safe to Spend", "Tax Reserved", "Needs Review"); CA Mode reveals full Chart of Accounts, Journal Vouchers, Schedule III Trial Balance, and Edit Log Hashes.
  - **Split-Pane Approval Drawer:** Original PDF/Receipt/Gateway statement on the left; structured extraction, CA agent reasoning, and debit/credit preview on the right.
