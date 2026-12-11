package assets_test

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
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/shopspring/decimal"

	"github.com/vijendrapratap/finos/internal/assets"
	"github.com/vijendrapratap/finos/internal/invoicing"
	"github.com/vijendrapratap/finos/internal/knowledge"
	"github.com/vijendrapratap/finos/internal/ledger"
	"github.com/vijendrapratap/finos/internal/platform/auth"
	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
	"github.com/vijendrapratap/finos/internal/reports"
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

func TestPhase4_AssetsRecurringPublicLinkAndTallyExport(t *testing.T) {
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

	ctx := context.Background()
	tenantID := uuid.New()
	userID := uuid.New()
	hash, _ := auth.HashPassword("TestPass#2026")
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Founder', $3)`,
		userID, "p4-"+userID.String()+"@finos.test", hash); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	err = platformdb.WithTenantTx(ctx, pool, tenantID, userID, auth.RoleFounderAdmin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO tenants (id, legal_name, entity_type, state_code) VALUES ($1, 'PratapAI Pvt Ltd', 'PVT_LTD', '27')`, tenantID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO tenant_memberships (tenant_id, user_id, role) VALUES ($1, $2, 'FOUNDER_ADMIN')`, tenantID, userID); err != nil {
			return err
		}
		_, err := ledger.SeedDefaultIndianStartupCOA(ctx, tx, tenantID)
		return err
	})
	if err != nil {
		t.Fatalf("seed tenant: %v", err)
	}

	ledgerSvc := ledger.NewService(pool)
	assetSvc := assets.NewService(pool, ledgerSvc)
	invSvc := invoicing.NewService(pool, ledgerSvc)
	repSvc := reports.NewService(pool)
	knowSvc := knowledge.NewService(pool)

	// 1. Register Fixed Asset & Run Monthly Depreciation
	fa, err := assetSvc.RegisterAsset(ctx, assets.RegisterAssetInput{
		TenantID: tenantID, ActorID: userID, ActorRole: auth.RoleFounderAdmin,
		AssetCode: "GPU-01", Name: "H100 Dev Workstation", Category: "COMPUTERS_GPUS",
		PurchaseDate: time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		CostINR: decimal.NewFromInt(360000), UsefulLifeMonths: 36, PostPurchaseEntry: true,
	})
	if err != nil || !fa.NetBookValueINR.Equal(decimal.RequireFromString("360000.0000")) {
		t.Fatalf("RegisterAsset failed: err=%v fa=%+v", err, fa)
	}
	depRes, err := assetSvc.RunMonthlyDepreciation(ctx, tenantID, userID, auth.RoleFounderAdmin, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC))
	if err != nil || depRes.AssetsUpdated != 1 || !depRes.TotalDepINR.Equal(decimal.RequireFromString("10000.00")) {
		t.Fatalf("RunMonthlyDepreciation failed: err=%v res=%+v", err, depRes)
	}

	// 2. Recurring Schedule -> Auto-Generate Invoice -> Public Share Token Lookup
	client, err := ledgerSvc.CreateParty(ctx, ledger.CreatePartyInput{
		TenantID: tenantID, ActorID: userID, ActorRole: auth.RoleFounderAdmin,
		PartyType: "CUSTOMER", LegalName: "Nexus Tech Pvt Ltd", CountryCode: "IN", Currency: "INR", StateCode: "27",
	})
	if err != nil {
		t.Fatalf("CreateParty: %v", err)
	}
	_, err = invSvc.CreateRecurringSchedule(ctx, tenantID, userID, auth.RoleFounderAdmin, invoicing.RecurringSchedule{
		PartyID: client.ID, TemplateName: "Monthly SaaS", InvoiceKind: "TAX_INVOICE",
		Currency: "INR", Description: "SaaS License", HSNSACCode: "998314",
		UnitPriceForeign: decimal.NewFromInt(50000), GSTRate: decimal.NewFromInt(18),
		IntervalDays: 30, NextRunDate: "2026-11-01", AutoPost: true,
	})
	if err != nil {
		t.Fatalf("CreateRecurringSchedule: %v", err)
	}
	gen, err := invSvc.RunDueRecurringSchedules(ctx, tenantID, userID, auth.RoleFounderAdmin, time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC))
	if err != nil || len(gen) != 1 || gen[0].PublicShareToken == "" {
		t.Fatalf("RunDueRecurringSchedules failed: err=%v gen=%+v", err, gen)
	}

	pubView, err := invSvc.GetPublicInvoiceByToken(ctx, gen[0].PublicShareToken)
	if err != nil || pubView.Invoice.InvoiceNumber != gen[0].InvoiceNumber || pubView.CompanyName != "PratapAI Pvt Ltd" {
		t.Fatalf("GetPublicInvoiceByToken failed: err=%v view=%+v", err, pubView)
	}

	// 3. Tally XML Export & Knowledge Playbook / HSN Search
	xmlBytes, err := repSvc.ExportTallyXML(ctx, tenantID, "2026-27")
	if err != nil || !strings.Contains(string(xmlBytes), "<ENVELOPE>") || !strings.Contains(string(xmlBytes), gen[0].InvoiceNumber) {
		t.Fatalf("ExportTallyXML failed: err=%v len=%d", err, len(xmlBytes))
	}
	if len(knowledge.SearchHSNSAC("998314")) == 0 {
		t.Fatalf("expected HSN/SAC results for 998314")
	}
	pb, err := knowSvc.SearchPlaybook(ctx, tenantID, "MSME")
	if err != nil || len(pb) == 0 {
		t.Fatalf("SearchPlaybook failed: err=%v", err)
	}

	// 4. Balance Sheet & MCA Audit Chain Hold
	stmt, err := repSvc.GetFinancialStatements(ctx, tenantID, "2026-27")
	if err != nil || !stmt.BalanceSheetBalanced {
		t.Fatalf("Balance sheet out of balance: err=%v", err)
	}
	auditRep, err := ledgerSvc.VerifyAuditHashChain(ctx, tenantID, "2026-27")
	if err != nil || !auditRep.Valid {
		t.Fatalf("MCA audit chain failed: err=%v rep=%+v", err, auditRep)
	}
}
