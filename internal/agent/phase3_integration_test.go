package agent_test

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/shopspring/decimal"

	"github.com/vijendrapratap/finos/internal/agent"
	"github.com/vijendrapratap/finos/internal/compliance"
	"github.com/vijendrapratap/finos/internal/expenses"
	"github.com/vijendrapratap/finos/internal/gateways"
	"github.com/vijendrapratap/finos/internal/invoicing"
	"github.com/vijendrapratap/finos/internal/ledger"
	"github.com/vijendrapratap/finos/internal/payroll"
	"github.com/vijendrapratap/finos/internal/platform/auth"
	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
	"github.com/vijendrapratap/finos/internal/reports"
	"github.com/vijendrapratap/finos/internal/vault"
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

func mustPhase3Pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping PostgreSQL integration tests in -short mode")
	}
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
	t.Cleanup(func() { _ = pg.Stop() })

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

	migDSN := fmt.Sprintf("postgres://finos_migrator:finos_migrator_dev@127.0.0.1:%d/finos?sslmode=disable", port)
	migDB, err := sql.Open("pgx", migDSN)
	if err != nil {
		t.Fatalf("open migrator db: %v", err)
	}
	if err := goose.SetDialect("postgres"); err != nil {
		_ = migDB.Close()
		t.Fatalf("goose dialect: %v", err)
	}
	if err := goose.Up(migDB, filepath.Join("..", "..", "db", "migrations")); err != nil {
		_ = migDB.Close()
		t.Fatalf("goose up: %v", err)
	}
	_ = migDB.Close()

	appDSN := fmt.Sprintf("postgres://finos_app:finos_app_dev@127.0.0.1:%d/finos?sslmode=disable", port)
	pool, err := platformdb.NewPool(context.Background(), appDSN)
	if err != nil {
		t.Fatalf("connect app pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func seedTenant(t *testing.T, ctx context.Context, pool *pgxpool.Pool, name string) (tenantID, userID uuid.UUID, coa map[string]uuid.UUID) {
	t.Helper()
	tenantID = uuid.New()
	userID = uuid.New()
	hash, err := auth.HashPassword("TestPass#2026")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, $4)`,
		userID, name+"-"+userID.String()+"@finos.test", "Founder "+name, hash,
	); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	err = platformdb.WithTenantTx(ctx, pool, tenantID, userID, auth.RoleFounderAdmin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`INSERT INTO tenants (id, legal_name, entity_type, gstin, state_code, active_lut_arn) VALUES ($1, $2, 'PVT_LTD', '27AABCP1234M1Z5', '27', 'AD270426001928L')`,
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
		t.Fatalf("seed tenant: %v", err)
	}
	return tenantID, userID, coa
}

func TestPhase3_BankingGSTPayrollAndAgenticOS(t *testing.T) {
	ctx := context.Background()
	pool := mustPhase3Pool(t)
	tenantID, userID, coa := seedTenant(t, ctx, pool, "PratapCloud")

	store, err := vault.NewLocalFSStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalFSStore: %v", err)
	}
	ledgerSvc := ledger.NewService(pool)
	vaultSvc := vault.NewService(pool, store)
	invSvc := invoicing.NewService(pool, ledgerSvc)
	expSvc := expenses.NewService(pool, ledgerSvc)
	repSvc := reports.NewService(pool)
	gwSvc := gateways.NewService(pool, ledgerSvc, invSvc, expSvc)
	compSvc := compliance.NewService(pool, compliance.SandboxGSPProvider{})
	paySvc := payroll.NewService(pool, ledgerSvc)
	agentSvc := agent.NewService(pool, nil, vaultSvc, ledgerSvc, invSvc, expSvc, repSvc, compSvc, paySvc)

	// 1. Create parties & invoices/bills in Nov 2026 (period 112026)
	usClient, err := ledgerSvc.CreateParty(ctx, ledger.CreatePartyInput{
		TenantID: tenantID, ActorID: userID, ActorRole: auth.RoleFounderAdmin,
		PartyType: "CUSTOMER", LegalName: "Acme AI Labs", IsForeign: true,
		CountryCode: "US", Currency: "USD", PaymentTermsDays: 15,
	})
	if err != nil {
		t.Fatalf("create US client: %v", err)
	}
	inClient, err := ledgerSvc.CreateParty(ctx, ledger.CreatePartyInput{
		TenantID: tenantID, ActorID: userID, ActorRole: auth.RoleFounderAdmin,
		PartyType: "CUSTOMER", LegalName: "Mumbai FinTech Pvt Ltd", IsForeign: false,
		CountryCode: "IN", Currency: "INR", GSTIN: "27AABCM9988K1Z2", StateCode: "27",
	})
	if err != nil {
		t.Fatalf("create IN client: %v", err)
	}
	vendorA, err := ledgerSvc.CreateParty(ctx, ledger.CreatePartyInput{
		TenantID: tenantID, ActorID: userID, ActorRole: auth.RoleFounderAdmin,
		PartyType: "VENDOR", LegalName: "CloudInfra India", IsForeign: false,
		CountryCode: "IN", Currency: "INR", GSTIN: "27AAACC1234K1Z9", StateCode: "27", IsMSME: true, MSMECreditDays: 45,
	})
	if err != nil {
		t.Fatalf("create vendor: %v", err)
	}

	novDate := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	expInv, err := invSvc.CreateInvoice(ctx, invoicing.CreateInvoiceInput{
		TenantID: tenantID, ActorID: userID, ActorRole: auth.RoleFounderAdmin,
		InvoiceKind: "EXPORT_LUT", PartyID: usClient.ID, InvoiceDate: novDate,
		Currency: "USD", FxRate: decimal.NewFromInt(85), PostImmediately: true,
		Lines: []invoicing.InvoiceLineInput{{
			Description: "AI Infra Retainer", HSNSACCode: "998314",
			Quantity: decimal.NewFromInt(1), UnitPriceForeign: decimal.NewFromInt(4000),
			AccountID: coa["4010"],
		}},
	})
	if err != nil {
		t.Fatalf("export invoice: %v", err)
	}
	if _, err := invSvc.CreateInvoice(ctx, invoicing.CreateInvoiceInput{
		TenantID: tenantID, ActorID: userID, ActorRole: auth.RoleFounderAdmin,
		InvoiceKind: "TAX_INVOICE", PartyID: inClient.ID, InvoiceDate: novDate,
		PostImmediately: true,
		Lines: []invoicing.InvoiceLineInput{{
			Description: "Consulting", HSNSACCode: "998313",
			Quantity: decimal.NewFromInt(1), UnitPriceForeign: decimal.NewFromInt(100000),
			GSTRate: decimal.NewFromInt(18), AccountID: coa["4020"],
		}},
	}); err != nil {
		t.Fatalf("domestic invoice: %v", err)
	}

	// Old MSME bill (Oct 1, 2026 -> > 30 days old relative to Dec 2026) to trigger Sec 43B(h) & GSTR-2B checks
	if _, err := expSvc.CreateBill(ctx, expenses.CreateBillInput{
		TenantID: tenantID, ActorID: userID, ActorRole: auth.RoleFounderAdmin,
		SupplierInvoiceNo: "CI-2026-991", PartyID: vendorA.ID, BillDate: novDate,
		TDSSection: "194J", TDSRate: decimal.NewFromInt(10), PostImmediately: true,
		Lines: []expenses.BillLineInput{{
			Description: "Dedicated GPU Rack", HSNSACCode: "998315",
			Quantity: decimal.NewFromInt(1), UnitPriceForeign: decimal.NewFromInt(50000),
			GSTRate: decimal.NewFromInt(18), ExpenseAccountID: coa["5040"],
		}},
	}); err != nil {
		t.Fatalf("vendor bill: %v", err)
	}

	// 2. Banking CSV Import & Smart Match Reconciliation (4000 USD * 85 = 340,000 -> 337,500 bank + 2,500 fee)
	skydoAcc, err := gwSvc.CreateBankAccount(ctx, tenantID, userID, auth.RoleFounderAdmin, gateways.BankAccount{
		ProviderName: "Skydo", AccountLabel: "USD Settlement", Currency: "USD", IsGateway: true,
	})
	if err != nil {
		t.Fatalf("CreateBankAccount: %v", err)
	}
	csvData := "date,description,reference,debit,credit,fee\n2026-11-15,ACME AI LABS EXP-2627-0001,SKY-771,0,337500,2500\n"
	importedTxs, err := gwSvc.ImportCSVStatement(ctx, tenantID, userID, auth.RoleFounderAdmin, skydoAcc.ID, []byte(csvData))
	if err != nil || len(importedTxs) != 1 {
		t.Fatalf("ImportCSVStatement failed: err=%v len=%d", err, len(importedTxs))
	}
	txs, err := gwSvc.ListTransactions(ctx, tenantID, "UNMATCHED")
	if err != nil || len(txs) != 1 || len(txs[0].Suggestions) == 0 {
		t.Fatalf("expected smart match suggestion on imported tx, got %+v err=%v", txs, err)
	}
	reconciled, err := gwSvc.ReconcileTransaction(ctx, gateways.ReconcileInput{
		TenantID: tenantID, ActorID: userID, ActorRole: auth.RoleFounderAdmin,
		TransactionID: txs[0].ID, MatchType: "INVOICE", TargetID: &expInv.ID,
	})
	if err != nil || reconciled.Status != "MATCHED" {
		t.Fatalf("ReconcileTransaction failed: err=%v status=%s", err, reconciled.Status)
	}

	// 3. GST Engine: GSTR-1, GSTR-2B Reconciliation, GSTR-3B Offset & Sandbox GSP Filing
	g1, err := compSvc.PrepareGSTR1(ctx, tenantID, "112026")
	if err != nil || g1.ExportCount != 1 || g1.B2BCount != 1 {
		t.Fatalf("unexpected GSTR-1: %+v err=%v", g1, err)
	}
	recRows, err := compSvc.IngestAndReconcileGSTR2B(ctx, tenantID, userID, auth.RoleFounderAdmin, "112026", []compliance.GSTR2BEntryInput{{
		SupplierGSTIN: "27AAACC1234K1Z9", SupplierName: "CloudInfra India",
		InvoiceNumber: "CI-2026-991", InvoiceDate: "2026-11-10",
		TaxableINR: decimal.NewFromInt(50000), CGSTINR: decimal.NewFromInt(4500), SGSTINR: decimal.NewFromInt(4500),
		ITCAvailable: true,
	}})
	if err != nil || len(recRows) != 1 || recRows[0].MatchStatus != "MATCHED" {
		t.Fatalf("expected MATCHED GSTR-2B row, got %+v err=%v", recRows, err)
	}
	g3b, err := compSvc.PrepareGSTR3B(ctx, tenantID, "112026")
	if err != nil {
		t.Fatalf("PrepareGSTR3B: %v", err)
	}
	// Output CGST 9,000 + SGST 9,000 minus ITC CGST 4,500 + SGST 4,500 = Cash Challan 9,000
	if !g3b.TotalCashChallan.Equal(decimal.RequireFromString("9000.00")) {
		t.Fatalf("TotalCashChallan = %s, want 9000.00", g3b.TotalCashChallan)
	}
	filed, err := compSvc.FileGSTReturn(ctx, tenantID, userID, auth.RoleFounderAdmin, "112026", "GSTR1")
	if err != nil || filed.GSTR1ARN == "" {
		t.Fatalf("FileGSTReturn GSTR1 failed: err=%v filed=%+v", err, filed)
	}
	filed, err = compSvc.FileGSTReturn(ctx, tenantID, userID, auth.RoleFounderAdmin, "112026", "GSTR3B")
	if err != nil || filed.PeriodStatus != "FILED" || filed.GSTR3BARN == "" {
		t.Fatalf("FileGSTReturn GSTR3B failed: err=%v filed=%+v", err, filed)
	}

	// 4. Payroll Run + NEFT Export + TDS Summary
	if _, err := paySvc.CreateEmployee(ctx, tenantID, userID, auth.RoleFounderAdmin, payroll.Employee{
		EmpCode: "E01", FullName: "Arjun Nair", Designation: "Staff Engineer",
		AnnualCTCINR: decimal.NewFromInt(2400000), PFEnabled: true, BankAccountNo: "50100112233", BankIFSC: "HDFC0000142",
	}); err != nil {
		t.Fatalf("CreateEmployee: %v", err)
	}
	run, err := paySvc.RunPayroll(ctx, tenantID, userID, auth.RoleFounderAdmin, "2026-11", true)
	if err != nil || run.Status != "POSTED" || !run.TotalGrossINR.Equal(decimal.RequireFromString("200000.0000")) {
		t.Fatalf("RunPayroll failed: err=%v run=%+v", err, run)
	}
	neftCSV, err := paySvc.ExportNEFTCSV(ctx, tenantID, run.ID)
	if err != nil || !strings.Contains(string(neftCSV), "Arjun Nair") {
		t.Fatalf("ExportNEFTCSV failed: err=%v csv=%s", err, string(neftCSV))
	}

	// 5. Agentic OS: Sandboxed OCR Draft Extraction -> Human Approval -> Habit Coach -> Copilot Q&A
	rawReceipt := []byte("AWS Cloud Invoice No: AWS-9921\nTotal: USD 200.00\n")
	doc, err := vaultSvc.UploadDocument(ctx, vault.UploadInput{
		TenantID: tenantID, ActorID: userID, ActorRole: auth.RoleFounderAdmin,
		FileName: "aws_receipt.txt", MimeType: "text/plain", Data: rawReceipt, DocCategory: "VENDOR_BILL",
	})
	if err != nil {
		t.Fatalf("UploadDocument: %v", err)
	}
	draft, err := agentSvc.ProposeBillFromDocument(ctx, tenantID, userID, auth.RoleFounderAdmin, doc.ID, "AWS")
	if err != nil || draft.Status != "PENDING_APPROVAL" {
		t.Fatalf("ProposeBillFromDocument failed: err=%v draft=%+v", err, draft)
	}
	approved, err := agentSvc.ReviewDraftAction(ctx, tenantID, userID, auth.RoleFounderAdmin, draft.ID, true)
	if err != nil || approved.Status != "EXECUTED" {
		t.Fatalf("ReviewDraftAction approve failed: err=%v approved=%+v", err, approved)
	}

	insights, err := agentSvc.RunHabitScan(ctx, tenantID)
	if err != nil || len(insights) == 0 {
		t.Fatalf("RunHabitScan failed: err=%v count=%d", err, len(insights))
	}
	reply, err := agentSvc.Converse(ctx, tenantID, userID, auth.RoleFounderAdmin, uuid.Nil, "Create invoice for Acme for $3000")
	if err != nil || reply.DraftAction == nil || reply.DraftAction.Status != "PENDING_APPROVAL" {
		t.Fatalf("Copilot Converse failed to stage safe draft: err=%v reply=%+v", err, reply)
	}

	// 6. Verify Balance Sheet STILL Balances & MCA Hash Chain Holds Across Everything
	stmt, err := repSvc.GetFinancialStatements(ctx, tenantID, "2026-27")
	if err != nil || !stmt.BalanceSheetBalanced {
		t.Fatalf("Balance sheet out of balance after full E2E run: err=%v assets=%s liab+eq=%s", err, stmt.TotalAssetsINR, stmt.TotalLiabAndEquityINR)
	}
	auditReport, err := ledgerSvc.VerifyAuditHashChain(ctx, tenantID, "2026-27")
	if err != nil || !auditReport.Valid {
		t.Fatalf("MCA Rule 3(1) hash chain verification failed: err=%v report=%+v", err, auditReport)
	}
}
