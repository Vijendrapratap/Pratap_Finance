package reports_test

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

	"github.com/vijendrapratap/finos/internal/expenses"
	"github.com/vijendrapratap/finos/internal/invoicing"
	"github.com/vijendrapratap/finos/internal/ledger"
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

func mustPhase2Pool(t *testing.T) *pgxpool.Pool {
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
			`INSERT INTO tenants (id, legal_name, entity_type, state_code, active_lut_arn) VALUES ($1, $2, 'PVT_LTD', '27', 'AD270426001928L')`,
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

func TestPhase2_VaultInvoicingBillsStatementsAndAudit(t *testing.T) {
	ctx := context.Background()
	pool := mustPhase2Pool(t)

	tenantA, userA, coaA := seedTenant(t, ctx, pool, "PratapAI")
	tenantB, _, _ := seedTenant(t, ctx, pool, "OtherStartup")

	store, err := vault.NewLocalFSStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalFSStore: %v", err)
	}
	ledgerSvc := ledger.NewService(pool)
	vaultSvc := vault.NewService(pool, store)
	invSvc := invoicing.NewService(pool, ledgerSvc)
	expSvc := expenses.NewService(pool, ledgerSvc)
	repSvc := reports.NewService(pool)

	// 1. Seed Parties for Tenant A
	usClient, err := ledgerSvc.CreateParty(ctx, ledger.CreatePartyInput{
		TenantID: tenantA, ActorID: userA, ActorRole: auth.RoleFounderAdmin,
		PartyType: "CUSTOMER", LegalName: "Acme AI Inc", IsForeign: true,
		CountryCode: "US", Currency: "USD", PaymentTermsDays: 30,
	})
	if err != nil {
		t.Fatalf("create US client: %v", err)
	}
	inClient, err := ledgerSvc.CreateParty(ctx, ledger.CreatePartyInput{
		TenantID: tenantA, ActorID: userA, ActorRole: auth.RoleFounderAdmin,
		PartyType: "CUSTOMER", LegalName: "Bombay Tech Pvt Ltd", IsForeign: false,
		CountryCode: "IN", Currency: "INR", GSTIN: "27AABCB1234F1Z2", StateCode: "27", PaymentTermsDays: 15,
	})
	if err != nil {
		t.Fatalf("create domestic client: %v", err)
	}
	awsVendor, err := ledgerSvc.CreateParty(ctx, ledger.CreatePartyInput{
		TenantID: tenantA, ActorID: userA, ActorRole: auth.RoleFounderAdmin,
		PartyType: "VENDOR", LegalName: "Amazon Web Services Inc", IsForeign: true,
		CountryCode: "US", Currency: "USD", PaymentTermsDays: 15,
	})
	if err != nil {
		t.Fatalf("create AWS vendor: %v", err)
	}
	consultantVendor, err := ledgerSvc.CreateParty(ctx, ledger.CreatePartyInput{
		TenantID: tenantA, ActorID: userA, ActorRole: auth.RoleFounderAdmin,
		PartyType: "VENDOR", LegalName: "Mehta Tech Advisors", IsForeign: false,
		CountryCode: "IN", Currency: "INR", StateCode: "27", IsMSME: true, MSMECreditDays: 45,
	})
	if err != nil {
		t.Fatalf("create consultant vendor: %v", err)
	}

	// 2. Upload Bill PDF to Document Vault & Verify Tenant Isolation
	pdfBytes := []byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog >>\nendobj\n")
	doc, err := vaultSvc.UploadDocument(ctx, vault.UploadInput{
		TenantID: tenantA, ActorID: userA, ActorRole: auth.RoleFounderAdmin,
		FileName: "AWS_Nov_2026.pdf", MimeType: "application/pdf", Data: pdfBytes,
		DocCategory: "VENDOR_BILL", FinancialYear: "2026-27", Tags: []string{"cloud", "rcm"},
	})
	if err != nil {
		t.Fatalf("UploadDocument: %v", err)
	}
	if _, _, err := vaultSvc.DownloadDocument(ctx, tenantB, doc.ID); err == nil {
		t.Fatalf("expected RLS isolation error when Tenant B downloads Tenant A's document")
	}
	_, downloaded, err := vaultSvc.DownloadDocument(ctx, tenantA, doc.ID)
	if err != nil || string(downloaded) != string(pdfBytes) {
		t.Fatalf("DownloadDocument mismatch: err=%v", err)
	}

	// 3. Create & Post Export LUT Invoice ($5,000 @ ₹85.00 = ₹4,25,000) + Receipt with Skydo fee
	invDate := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	expInv, err := invSvc.CreateInvoice(ctx, invoicing.CreateInvoiceInput{
		TenantID: tenantA, ActorID: userA, ActorRole: auth.RoleFounderAdmin,
		InvoiceKind: "EXPORT_LUT", PartyID: usClient.ID, InvoiceDate: invDate,
		Currency: "USD", FxRate: decimal.NewFromInt(85), PostImmediately: true,
		Lines: []invoicing.InvoiceLineInput{{
			Description: "AI Platform Retainer", HSNSACCode: "998314",
			Quantity: decimal.NewFromInt(1), UnitPriceForeign: decimal.NewFromInt(5000),
			GSTRate: decimal.Zero, AccountID: coaA["4010"],
		}},
	})
	if err != nil {
		t.Fatalf("CreateInvoice export: %v", err)
	}
	if expInv.InvoiceNumber != "EXP-2627-0001" || !expInv.TotalINR.Equal(decimal.RequireFromString("425000.0000")) {
		t.Fatalf("unexpected export invoice: %+v", expInv)
	}

	settledInv, err := invSvc.RecordReceipt(ctx, invoicing.RecordReceiptInput{
		TenantID: tenantA, ActorID: userA, ActorRole: auth.RoleFounderAdmin,
		InvoiceID: expInv.ID, ReceiptDate: invDate.AddDate(0, 0, 5),
		BankAccountID: coaA["1010"],
		AmountINR:     decimal.NewFromInt(422500),
		GatewayFeeINR: decimal.NewFromInt(2500),
		Reference:     "SKYDO-991",
	})
	if err != nil {
		t.Fatalf("RecordReceipt: %v", err)
	}
	if settledInv.PaymentStatus != "PAID" {
		t.Fatalf("expected PAID, got %s", settledInv.PaymentStatus)
	}

	// 4. Create & Post Domestic Intra-State Invoice (₹1,00,000 + 18% GST -> CGST 9,000 + SGST 9,000)
	domInv, err := invSvc.CreateInvoice(ctx, invoicing.CreateInvoiceInput{
		TenantID: tenantA, ActorID: userA, ActorRole: auth.RoleFounderAdmin,
		InvoiceKind: "TAX_INVOICE", PartyID: inClient.ID, InvoiceDate: invDate,
		PostImmediately: true,
		Lines: []invoicing.InvoiceLineInput{{
			Description: "Enterprise Architecture Sprint", HSNSACCode: "998313",
			Quantity: decimal.NewFromInt(1), UnitPriceForeign: decimal.NewFromInt(100000),
			GSTRate: decimal.NewFromInt(18), AccountID: coaA["4020"],
		}},
	})
	if err != nil {
		t.Fatalf("CreateInvoice domestic: %v", err)
	}
	if domInv.InvoiceNumber != "INV-2627-0001" || !domInv.CGSTINR.Equal(domInv.SGSTINR) || !domInv.TotalINR.Equal(decimal.RequireFromString("118000.0000")) {
		t.Fatalf("unexpected domestic invoice: %+v", domInv)
	}

	// 5. Book Foreign SaaS Bill with RCM ($1,000 @ ₹85 = ₹85,000 + 18% RCM IGST ₹15,300)
	awsBill, err := expSvc.CreateBill(ctx, expenses.CreateBillInput{
		TenantID: tenantA, ActorID: userA, ActorRole: auth.RoleFounderAdmin,
		SupplierInvoiceNo: "AWS-NOV-882", PartyID: awsVendor.ID, BillDate: invDate,
		Currency: "USD", FxRate: decimal.NewFromInt(85), IsRCM: true,
		DocumentID: &doc.ID, PostImmediately: true,
		Lines: []expenses.BillLineInput{{
			Description: "EC2 & GPU Compute", HSNSACCode: "998315",
			Quantity: decimal.NewFromInt(1), UnitPriceForeign: decimal.NewFromInt(1000),
			GSTRate: decimal.NewFromInt(18), ExpenseAccountID: coaA["5010"],
		}},
	})
	if err != nil {
		t.Fatalf("CreateBill AWS RCM: %v", err)
	}
	if !awsBill.RCMIGSTINR.Equal(decimal.RequireFromString("15300.0000")) || awsBill.Status != "POSTED" {
		t.Fatalf("unexpected AWS RCM bill: %+v", awsBill)
	}

	// 6. Book Consultant Bill with 10% Sec 194J TDS + Duplicate Supplier Invoice Guard
	consBill, err := expSvc.CreateBill(ctx, expenses.CreateBillInput{
		TenantID: tenantA, ActorID: userA, ActorRole: auth.RoleFounderAdmin,
		SupplierInvoiceNo: "MTA-2026-04", PartyID: consultantVendor.ID, BillDate: invDate,
		TDSSection: "194J", TDSRate: decimal.NewFromInt(10), PostImmediately: true,
		Lines: []expenses.BillLineInput{{
			Description: "Security & SOC2 Advisory", HSNSACCode: "998313",
			Quantity: decimal.NewFromInt(1), UnitPriceForeign: decimal.NewFromInt(50000),
			GSTRate: decimal.NewFromInt(18), ExpenseAccountID: coaA["5040"],
		}},
	})
	if err != nil {
		t.Fatalf("CreateBill consultant: %v", err)
	}
	if !consBill.TDSAmountINR.Equal(decimal.RequireFromString("5000.0000")) || !consBill.NetPayableINR.Equal(decimal.RequireFromString("54000.0000")) {
		t.Fatalf("unexpected consultant bill TDS/payable: %+v", consBill)
	}
	if _, dupErr := expSvc.CreateBill(ctx, expenses.CreateBillInput{
		TenantID: tenantA, ActorID: userA, ActorRole: auth.RoleFounderAdmin,
		SupplierInvoiceNo: "MTA-2026-04", PartyID: consultantVendor.ID, BillDate: invDate,
		Lines: []expenses.BillLineInput{{Description: "Duplicate", UnitPriceForeign: decimal.NewFromInt(100)}},
	}); dupErr == nil {
		t.Fatalf("expected duplicate supplier_invoice_no to fail")
	}

	// 7. Compute Schedule III Financial Statements & Assert Balance Sheet Balances
	stmt, err := repSvc.GetFinancialStatements(ctx, tenantA, "2026-27")
	if err != nil {
		t.Fatalf("GetFinancialStatements: %v", err)
	}
	if !stmt.BalanceSheetBalanced {
		t.Fatalf("Balance sheet out of balance: assets=%s liab+eq=%s", stmt.TotalAssetsINR, stmt.TotalLiabAndEquityINR)
	}
	// Income = 425,000 + 100,000 = 525,000; Expense = 2,500 (fee) + 85,000 (AWS) + 50,000 (consultant) = 137,500; Net Profit = 387,500
	if !stmt.TotalIncomeINR.Equal(decimal.RequireFromString("525000.0000")) {
		t.Fatalf("TotalIncomeINR = %s, want 525000.0000", stmt.TotalIncomeINR)
	}
	if !stmt.TotalExpenseINR.Equal(decimal.RequireFromString("137500.0000")) {
		t.Fatalf("TotalExpenseINR = %s, want 137500.0000", stmt.TotalExpenseINR)
	}
	if !stmt.NetProfitINR.Equal(decimal.RequireFromString("387500.0000")) {
		t.Fatalf("NetProfitINR = %s, want 387500.0000", stmt.NetProfitINR)
	}
	if !stmt.CashClosingINR.Equal(decimal.RequireFromString("422500.0000")) {
		t.Fatalf("CashClosingINR = %s, want 422500.0000", stmt.CashClosingINR)
	}

	// 8. Verify Human-Readable Activity Timeline & MCA Rule 3(1) Hash Chain
	activity, err := repSvc.ListActivity(ctx, tenantA, "", 50)
	if err != nil {
		t.Fatalf("ListActivity: %v", err)
	}
	if len(activity) < 6 {
		t.Fatalf("expected at least 6 activity entries, got %d", len(activity))
	}

	auditReport, err := ledgerSvc.VerifyAuditHashChain(ctx, tenantA, "2026-27")
	if err != nil {
		t.Fatalf("VerifyAuditHashChain: %v", err)
	}
	if !auditReport.Valid {
		t.Fatalf("MCA audit chain failed: %s (seq %d)", auditReport.FailureReason, auditReport.FailureSeq)
	}
}
