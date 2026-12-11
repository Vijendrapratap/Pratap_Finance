# FinOS — CA-Grade Indian Finance, Payroll, Export & Audit Platform

Digital Chartered Accountancy platform backed by a deterministic Go double-entry accounting engine, PostgreSQL Row-Level Security, and MCA Rule 3(1) SHA-256 tamper-evident audit logging.

## Phase 1 Foundation

- **Database & Security (`db/`, `internal/platform/`):**
  - PostgreSQL 16 + `pgvector` schema with `ENABLE` and `FORCE ROW LEVEL SECURITY` on all tenant-scoped tables.
  - Least-privilege role split (`finos_migrator` for schema migrations, `finos_app` with `NOBYPASSRLS` and revoked `UPDATE`/`DELETE` on `audit_logs`).
  - `DB_CONFIRM_HOST` migration guard on non-local databases (`make migrate-up` / `make migrate-down`).
  - AES-256-GCM envelope encryption + HMAC-SHA256 blind indexes for PAN/TAN/secrets.
  - Short-lived HS256 JWTs (`15m`), rotating refresh-token families with reuse revocation, RFC 6238 TOTP MFA, RBAC, and Postgres-backed `Idempotency-Key` middleware.
- **Deterministic Double-Entry Ledger (`internal/ledger/`):**
  - Exact `shopspring/decimal` + `NUMERIC(19,4)` arithmetic (zero floating-point money math).
  - Deferred PostgreSQL constraint triggers enforcing `SUM(debit_inr) == SUM(credit_inr)` and `COUNT(entries) >= 2` on posted vouchers, plus strict immutability triggers requiring linked Reversal Vouchers.
  - MCA Rule 3(1) SHA-256 hash-chained `audit_logs` trigger and Go cryptographic verifier (`VerifyAuditHashChain`).
  - Indian Startup Chart of Accounts seeder mapped to Schedule III groups, Trial Balance, Khata-style Party Ledger, AR/AP Ageing (with MSME 15/45-day buckets), and TallyPrime XML/JSON importer.
- **Services (`cmd/api`, `cmd/worker`):**
  - Chi HTTP API server with structured `slog` logging, CORS, and rate limiting.
  - River Postgres-native background worker (`audit_chain_verify`).

## Quickstart

```bash
cp .env.example .env
make up            # Starts pgvector/pg16 and MinIO
make migrate-up    # Runs goose migrations (enforces DB_CONFIRM_HOST on remote hosts)
make sqlc          # Regenerates typed pgx/v5 queries
make test          # Runs unit + PostgreSQL RLS/immutability/audit integration tests
```
