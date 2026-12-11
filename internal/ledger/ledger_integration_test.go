package ledger_test

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/shopspring/decimal"

	"github.com/vijendrapratap/finos/internal/ledger"
	"github.com/vijendrapratap/finos/internal/ledger/db"
	"github.com/vijendrapratap/finos/internal/platform/auth"
	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
)

func freePort(t *testing.T) uint32 {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("find free port: %v", err)
	}
	defer ln.Close()
	return uint32(ln.Addr().(*net.TCPAddr).Port)
}

func mustTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping PostgreSQL integration tests in -short mode")
	}

	dsn := os.Getenv("FINOS_TEST_DB_URL")
	if dsn == "" {
		port := freePort(t)
		pg := embeddedpostgres.NewDatabase(
			embeddedpostgres.DefaultConfig().
				Version(embeddedpostgres.V16).
				Port(port).
				Username("postgres").
				Password("postgres").
				Database("finos").
				RuntimePath(filepath.Join(t.TempDir(), "pg-runtime")).
				DataPath(filepath.Join(t.TempDir(), "pg-data")).
				BinariesPath(filepath.Join(os.TempDir(), "finos-embedded-pg16-cache")),
		)
		if err := pg.Start(); err != nil {
			t.Fatalf("start embedded postgres: %v", err)
		}
		t.Cleanup(func() {
			_ = pg.Stop()
		})

		adminDSN := fmt.Sprintf("postgres://postgres:postgres@127.0.0.1:%d/finos?sslmode=disable", port)
		adminDB, err := sql.Open("pgx", adminDSN)
		if err != nil {
			t.Fatalf("open admin db: %v", err)
		}
		if _, err := adminDB.Exec(`
			CREATE EXTENSION IF NOT EXISTS pgcrypto;
			CREATE ROLE finos_migrator WITH LOGIN PASSWORD 'finos_migrator_dev' CREATEDB;
			CREATE ROLE finos_app WITH LOGIN PASSWORD 'finos_app_dev' NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
			GRANT ALL PRIVILEGES ON DATABASE finos TO finos_migrator;
			GRANT CONNECT ON DATABASE finos TO finos_app;
			GRANT ALL ON SCHEMA public TO finos_migrator;
			GRANT USAGE ON SCHEMA public TO finos_app;
		`); err != nil {
			_ = adminDB.Close()
			t.Fatalf("bootstrap roles: %v", err)
		}
		_ = adminDB.Close()

		migrateDSN := fmt.Sprintf("postgres://finos_migrator:finos_migrator_dev@127.0.0.1:%d/finos?sslmode=disable", port)
		migDB, err := sql.Open("pgx", migrateDSN)
		if err != nil {
			t.Fatalf("open migrator db: %v", err)
		}
		migrationsDir := filepath.Join("..", "..", "db", "migrations")
		if err := goose.SetDialect("postgres"); err != nil {
			_ = migDB.Close()
			t.Fatalf("goose dialect: %v", err)
		}
		if err := goose.Up(migDB, migrationsDir); err != nil {
			_ = migDB.Close()
			t.Fatalf("goose up: %v", err)
		}
		_ = migDB.Close()

		dsn = fmt.Sprintf("postgres://finos_app:finos_app_dev@127.0.0.1:%d/finos?sslmode=disable", port)
	}

	pool, err := platformdb.NewPool(context.Background(), dsn)
	if err != nil {
		t.Fatalf("connect test db: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func seedTenantAndUser(t *testing.T, ctx context.Context, pool *pgxpool.Pool, name string) (tenantID, userID uuid.UUID, coa map[string]uuid.UUID) {
	t.Helper()
	tenantID = uuid.New()
	userID = uuid.New()

	passHash, err := auth.HashPassword("TestPass#2026")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	_, err = pool.Exec(ctx,
		`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, $4)`,
		userID, name+"-"+userID.String()+"@finos.test", "Founder "+name, passHash,
	)
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}

	err = platformdb.WithTenantTx(ctx, pool, tenantID, userID, auth.RoleFounderAdmin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`INSERT INTO tenants (id, legal_name, entity_type, state_code) VALUES ($1, $2, 'OPC', '09')`,
			tenantID, name,
		); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO tenant_memberships (tenant_id, user_id, role) VALUES ($1, $2, 'FOUNDER_ADMIN')`,
			tenantID, userID,
		); err != nil {
			return err
		}
		var seedErr error
		coa, seedErr = ledger.SeedDefaultIndianStartupCOA(ctx, tx, tenantID)
		return seedErr
	})
	if err != nil {
		t.Fatalf("seed tenant %s: %v", name, err)
	}
	return tenantID, userID, coa
}

func TestRLSIsolationAndAuditAndImmutability(t *testing.T) {
	ctx := context.Background()
	pool := mustTestPool(t)
	svc := ledger.NewService(pool)

	tenantA, userA, coaA := seedTenantAndUser(t, ctx, pool, "Alpha OPC")
	tenantB, _, coaB := seedTenantAndUser(t, ctx, pool, "Beta Pvt Ltd")

	// 1. Query without app.current_tenant_id must return 0 rows due to FORCE RLS.
	var count int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM accounts`).Scan(&count); err != nil {
		t.Fatalf("unscoped select failed: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 rows without tenant context, got %d", count)
	}

	// 2. Tenant A cannot see Tenant B's accounts.
	accsA, err := svc.ListAccounts(ctx, tenantA)
	if err != nil {
		t.Fatalf("ListAccounts A: %v", err)
	}
	for _, a := range accsA {
		if a.TenantID != tenantA {
			t.Fatalf("RLS leak: tenant A saw account belonging to %s", a.TenantID)
		}
	}

	// 3. Create party for Tenant A & post balanced voucher.
	partyA, err := svc.CreateParty(ctx, ledger.CreatePartyInput{
		TenantID:    tenantA,
		ActorID:     userA,
		ActorRole:   auth.RoleFounderAdmin,
		PartyType:   "CUSTOMER",
		LegalName:   "Global US Client Inc",
		IsForeign:   true,
		CountryCode: "US",
		Currency:    "USD",
	})
	if err != nil {
		t.Fatalf("CreateParty: %v", err)
	}

	vDate := time.Date(2026, time.May, 15, 0, 0, 0, 0, time.UTC)
	amt := decimal.RequireFromString("850000.0000")
	voucher, err := svc.PostVoucher(ctx, ledger.PostVoucherRequest{
		TenantID:      tenantA,
		ActorID:       userA,
		ActorRole:     auth.RoleFounderAdmin,
		VoucherNumber: "SAL/2026-27/0001",
		VoucherType:   string(db.VoucherTypeEnumSALES),
		VoucherDate:   vDate,
		Narration:     "Export invoice INV-001",
		Entries: []ledger.VoucherEntryInput{
			{AccountID: coaA["1110"], PartyID: &partyA.ID, DebitINR: amt, Currency: "USD", ForeignAmount: decimal.RequireFromString("10000.00"), FxRate: decimal.RequireFromString("85.00")},
			{AccountID: coaA["4010"], CreditINR: amt, Currency: "INR"},
		},
	})
	if err != nil {
		t.Fatalf("PostVoucher: %v", err)
	}

	// 4. Raw DB trigger must reject unbalanced voucher even if Go validation is bypassed.
	err = platformdb.WithTenantTx(ctx, pool, tenantA, userA, auth.RoleFounderAdmin, func(tx pgx.Tx) error {
		vID := uuid.New()
		if _, err := tx.Exec(ctx,
			`INSERT INTO vouchers (id, tenant_id, voucher_number, voucher_type, voucher_date, financial_year, narration, status)
			 VALUES ($1, $2, 'BAD/2026-27/0001', 'JOURNAL', '2026-05-16', '2026-27', 'Unbalanced test', 'DRAFT')`,
			vID, tenantA,
		); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO ledger_entries (tenant_id, voucher_id, line_no, account_id, debit_inr) VALUES ($1, $2, 1, $3, 100.00)`,
			tenantA, vID, coaA["1010"],
		); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO ledger_entries (tenant_id, voucher_id, line_no, account_id, credit_inr) VALUES ($1, $2, 2, $3, 99.00)`,
			tenantA, vID, coaA["4010"],
		); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE vouchers SET status = 'POSTED' WHERE id = $1`, vID)
		return err
	})
	if err == nil {
		t.Fatal("expected PostgreSQL deferred constraint trigger to reject unbalanced POSTED voucher")
	}

	// 5. Cross-tenant account reference must fail.
	_, err = svc.PostVoucher(ctx, ledger.PostVoucherRequest{
		TenantID:      tenantA,
		ActorID:       userA,
		ActorRole:     auth.RoleFounderAdmin,
		VoucherNumber: "X/2026-27/0001",
		VoucherType:   "JOURNAL",
		VoucherDate:   vDate,
		Narration:     "Cross-tenant attempt",
		Entries: []ledger.VoucherEntryInput{
			{AccountID: coaA["1010"], DebitINR: decimal.NewFromInt(100)},
			{AccountID: coaB["4010"], CreditINR: decimal.NewFromInt(100)},
		},
	})
	if err == nil {
		t.Fatal("expected cross-tenant account FK/trigger violation")
	}

	// 6. Posted voucher & ledger_entries immutability check.
	err = platformdb.WithTenantTx(ctx, pool, tenantA, userA, auth.RoleFounderAdmin, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE vouchers SET narration = 'tampered' WHERE id = $1`, voucher.ID)
		return err
	})
	if err == nil {
		t.Fatal("expected UPDATE on POSTED voucher to fail")
	}

	err = platformdb.WithTenantTx(ctx, pool, tenantA, userA, auth.RoleFounderAdmin, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM ledger_entries WHERE voucher_id = $1`, voucher.ID)
		return err
	})
	if err == nil {
		t.Fatal("expected DELETE on POSTED ledger_entries to fail")
	}

	// 7. Reversal creates linked REVERSAL voucher and marks original REVERSED.
	rev, err := svc.ReverseVoucher(ctx, ledger.ReverseVoucherRequest{
		TenantID:          tenantA,
		ActorID:           userA,
		ActorRole:         auth.RoleFounderAdmin,
		OriginalVoucherID: voucher.ID,
		ReversalDate:      vDate.AddDate(0, 0, 1),
		Reason:            "Client billing correction",
	})
	if err != nil {
		t.Fatalf("ReverseVoucher: %v", err)
	}
	if rev.Status != db.VoucherStatusEnumPOSTED {
		t.Fatalf("expected reversal voucher POSTED, got %s", rev.Status)
	}

	// 8. Verify Trial Balance nets to 0 after reversal, and Party Ledger shows 2 entries.
	tb, err := svc.GetTrialBalance(ctx, tenantA, "2026-27")
	if err != nil {
		t.Fatalf("GetTrialBalance: %v", err)
	}
	var sumDr, sumCr decimal.Decimal
	for _, r := range tb {
		sumDr = sumDr.Add(r.TotalDebit)
		sumCr = sumCr.Add(r.TotalCredit)
	}
	if !sumDr.Equal(sumCr) {
		t.Fatalf("trial balance out of balance: dr=%s cr=%s", sumDr, sumCr)
	}

	khata, err := svc.GetPartyLedger(ctx, tenantA, partyA.ID, vDate.AddDate(0, 0, -1), vDate.AddDate(0, 0, 5))
	if err != nil {
		t.Fatalf("GetPartyLedger: %v", err)
	}
	if len(khata) != 2 || !khata[1].RunningBalanceInr.IsZero() {
		t.Fatalf("expected 2 khata rows ending at 0 running balance, got len=%d", len(khata))
	}

	// 9. Audit log tamper protection & SHA-256 chain verification.
	err = platformdb.WithTenantTx(ctx, pool, tenantA, userA, auth.RoleFounderAdmin, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM audit_logs WHERE tenant_id = $1`, tenantA)
		return err
	})
	if err == nil {
		t.Fatal("expected DELETE on audit_logs to be blocked")
	}

	reportA, err := svc.VerifyAuditHashChain(ctx, tenantA, "2026-27")
	if err != nil {
		t.Fatalf("VerifyAuditHashChain A: %v", err)
	}
	if !reportA.Valid || reportA.TotalChecked == 0 {
		t.Fatalf("expected valid non-empty audit chain for tenant A, got %+v", reportA)
	}

	reportB, err := svc.VerifyAuditHashChain(ctx, tenantB, "2026-27")
	if err != nil {
		t.Fatalf("VerifyAuditHashChain B: %v", err)
	}
	if !reportB.Valid || reportB.TotalChecked == 0 {
		t.Fatalf("expected valid non-empty audit chain for tenant B, got %+v", reportB)
	}

	// 10. TallyPrime JSON import + Ageing report check on tenant B.
	tallyJSON := []byte(`{
		"company_name": "Beta Pvt Ltd",
		"ledgers": [
			{"name": "MSME Cloud Vendor", "parent_group": "Sundry Creditors", "udyam_number": "UDYAM-UP-50-0099999", "opening_balance": "40000.00 Cr"},
			{"name": "HDFC Current", "parent_group": "Bank Accounts", "opening_balance": "40000.00 Dr"}
		]
	}`)
	_, obVoucher, err := svc.ImportTallyOpeningBalances(ctx, tenantB, uuid.Nil, auth.RoleFounderAdmin, vDate.AddDate(0, 0, -40), tallyJSON)
	if err != nil {
		t.Fatalf("ImportTallyOpeningBalances: %v", err)
	}
	if obVoucher == nil || obVoucher.Status != db.VoucherStatusEnumPOSTED {
		t.Fatalf("expected posted opening balance voucher, got %+v", obVoucher)
	}
	ageing, err := svc.GetAgeingReport(ctx, tenantB, vDate, []string{"20%"})
	if err != nil {
		t.Fatalf("GetAgeingReport: %v", err)
	}
	if len(ageing) != 1 || !ageing[0].Bucket3145.Equal(decimal.RequireFromString("-40000.0000")) {
		t.Fatalf("unexpected AP ageing row: %+v", ageing)
	}
}
