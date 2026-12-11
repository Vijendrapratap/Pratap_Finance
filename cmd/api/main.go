package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"golang.org/x/time/rate"

	"github.com/vijendrapratap/finos/internal/agent"
	"github.com/vijendrapratap/finos/internal/assets"
	"github.com/vijendrapratap/finos/internal/compliance"
	"github.com/vijendrapratap/finos/internal/expenses"
	"github.com/vijendrapratap/finos/internal/gateways"
	"github.com/vijendrapratap/finos/internal/invoicing"
	"github.com/vijendrapratap/finos/internal/knowledge"
	"github.com/vijendrapratap/finos/internal/ledger"
	"github.com/vijendrapratap/finos/internal/payroll"
	"github.com/vijendrapratap/finos/internal/platform/auth"
	"github.com/vijendrapratap/finos/internal/platform/config"
	"github.com/vijendrapratap/finos/internal/platform/crypto"
	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
	"github.com/vijendrapratap/finos/internal/platform/middleware"
	"github.com/vijendrapratap/finos/internal/reports"
	"github.com/vijendrapratap/finos/internal/vault"
)

type apiServer struct {
	pool       *pgxpool.Pool
	cfg        config.Config
	logger     *slog.Logger
	encryptor  *crypto.EnvelopeEncryptor
	tokens     *auth.TokenService
	ledger     *ledger.Service
	vault      *vault.Service
	invoicing  *invoicing.Service
	expenses   *expenses.Service
	reports    *reports.Service
	gateways   *gateways.Service
	compliance *compliance.Service
	payroll    *payroll.Service
	agent      *agent.Service
	assets     *assets.Service
	knowledge  *knowledge.Service
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg, err := config.Load()
	if err != nil {
		logger.Error("load_config_failed", slog.Any("err", err))
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := platformdb.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("db_connect_failed", slog.Any("err", err))
		os.Exit(1)
	}
	defer pool.Close()

	enc, err := crypto.NewEnvelopeEncryptor(cfg.EnvelopeMasterKey, cfg.BlindIndexHMACKey)
	if err != nil {
		logger.Error("crypto_init_failed", slog.Any("err", err))
		os.Exit(1)
	}
	tokens, err := auth.NewTokenService(cfg.JWTSigningKey, cfg.JWTIssuer, cfg.AccessTokenTTL, cfg.RefreshTokenTTL)
	if err != nil {
		logger.Error("token_service_init_failed", slog.Any("err", err))
		os.Exit(1)
	}

	vaultStore, err := vault.NewLocalFSStore(os.Getenv("VAULT_LOCAL_DIR"))
	if err != nil {
		logger.Error("vault_store_init_failed", slog.Any("err", err))
		os.Exit(1)
	}
	ledgerSvc := ledger.NewService(pool)
	vaultSvc := vault.NewService(pool, vaultStore)
	invSvc := invoicing.NewService(pool, ledgerSvc)
	expSvc := expenses.NewService(pool, ledgerSvc)
	repSvc := reports.NewService(pool)
	gwSvc := gateways.NewService(pool, ledgerSvc, invSvc, expSvc)
	compSvc := compliance.NewService(pool, compliance.SandboxGSPProvider{})
	paySvc := payroll.NewService(pool, ledgerSvc)
	agentSvc := agent.NewService(pool, agent.NewLLMClientFromEnv(), vaultSvc, ledgerSvc, invSvc, expSvc, repSvc, compSvc, paySvc)
	assetSvc := assets.NewService(pool, ledgerSvc)
	knowSvc := knowledge.NewService(pool)

	srv := &apiServer{
		pool:       pool,
		cfg:        cfg,
		logger:     logger,
		encryptor:  enc,
		tokens:     tokens,
		ledger:     ledgerSvc,
		vault:      vaultSvc,
		invoicing:  invSvc,
		expenses:   expSvc,
		reports:    repSvc,
		gateways:   gwSvc,
		compliance: compSvc,
		payroll:    paySvc,
		agent:      agentSvc,
		assets:     assetSvc,
		knowledge:  knowSvc,
	}

	r := srv.routes()
	httpSrv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		logger.Info("finos_api_listening", slog.String("addr", cfg.HTTPAddr))
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http_server_error", slog.Any("err", err))
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("finos_api_shutting_down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		logger.Error("http_shutdown_error", slog.Any("err", err))
	}
}

func (s *apiServer) routes() http.Handler {
	r := chi.NewRouter()
	r.Use(chimw.RequestID)
	r.Use(chimw.RealIP)
	r.Use(chimw.Recoverer)
	r.Use(corsMiddleware(s.cfg.CORSAllowedOrigins))
	r.Use(middleware.RateLimit(rate.Limit(30), 60))
	r.Use(middleware.StructuredLogger(s.logger))

	r.Get("/healthz", s.handleHealth)

	r.Route("/api/v1", func(api chi.Router) {
		api.Post("/auth/register", s.handleRegister)
		api.Post("/auth/login", s.handleLogin)
		api.Post("/auth/refresh", s.handleRefresh)
		api.Get("/public/invoices/{token}", s.handlePublicInvoice)
		api.Get("/gst/hsn-sac", s.handleSearchHSNSAC)
		api.Get("/fx/rate", s.handleGetFXRate)

		api.Group(func(authed chi.Router) {
			authed.Use(middleware.Authenticate(s.tokens))
			authed.Use(middleware.Idempotency(s.pool))

			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/ledger/accounts", s.handleListAccounts)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/ledger/parties", s.handleListParties)
			authed.With(middleware.RequirePermission(auth.PermMasterWrite)).Post("/ledger/parties", s.handleCreateParty)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/ledger/vouchers", s.handlePostVoucher)
			authed.With(middleware.RequirePermission(auth.PermLedgerReverse)).Post("/ledger/vouchers/{id}/reverse", s.handleReverseVoucher)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/ledger/trial-balance", s.handleTrialBalance)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/ledger/parties/{id}/ledger", s.handlePartyLedger)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/ledger/ageing", s.handleAgeingReport)
			authed.With(middleware.RequirePermission(auth.PermTallyImport)).Post("/ledger/tally-import", s.handleTallyImport)
			authed.With(middleware.RequirePermission(auth.PermAuditVerify)).Get("/audit/verify", s.handleVerifyAudit)

			// Phase 2: Document Vault, Invoicing, Vendor Bills, Financial Statements & Activity
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/vault/documents", s.handleListDocuments)
			authed.With(middleware.RequirePermission(auth.PermMasterWrite)).Post("/vault/documents", s.handleUploadDocument)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/vault/documents/{id}/download", s.handleDownloadDocument)

			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/items", s.handleListItems)
			authed.With(middleware.RequirePermission(auth.PermMasterWrite)).Post("/items", s.handleCreateItem)

			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/invoices", s.handleListInvoices)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/invoices", s.handleCreateInvoice)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/invoices/{id}", s.handleGetInvoice)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/invoices/{id}/post", s.handlePostInvoice)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/invoices/{id}/receipt", s.handleRecordReceipt)

			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/bills", s.handleListBills)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/bills", s.handleCreateBill)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/bills/{id}/post", s.handlePostBill)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/bills/{id}/payment", s.handleRecordBillPayment)

			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/reports/statements", s.handleFinancialStatements)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/activity", s.handleListActivity)

			// Phase 2C: Banking & Gateway Reconciliation
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/banking/accounts", s.handleListBankAccounts)
			authed.With(middleware.RequirePermission(auth.PermMasterWrite)).Post("/banking/accounts", s.handleCreateBankAccount)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/banking/transactions", s.handleListBankTransactions)
			authed.With(middleware.RequirePermission(auth.PermMasterWrite)).Post("/banking/accounts/{id}/import-csv", s.handleImportBankCSV)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/banking/transactions/{id}/reconcile", s.handleReconcileBankTx)

			// Phase 2C: GST Compliance & Sandbox GSP Filing
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/gst/gstr1", s.handleGSTR1)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/gst/gstr2b", s.handleListGSTR2B)
			authed.With(middleware.RequirePermission(auth.PermMasterWrite)).Post("/gst/gstr2b/import", s.handleImportGSTR2B)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/gst/gstr3b", s.handleGSTR3B)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/gst/file", s.handleFileGSTReturn)

			// Phase 2D: Payroll & TDS
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/payroll/employees", s.handleListEmployees)
			authed.With(middleware.RequirePermission(auth.PermMasterWrite)).Post("/payroll/employees", s.handleCreateEmployee)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/payroll/runs", s.handleListPayrollRuns)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/payroll/runs", s.handleRunPayroll)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/payroll/runs/{id}/neft", s.handleExportNEFT)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/payroll/tds-summary", s.handleTDSSummary)

			// Phase 3: Agentic Financial OS (Approval Inbox, Habit Coach, Ask-Your-Books Copilot)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/agent/drafts", s.handleListDrafts)
			authed.With(middleware.RequirePermission(auth.PermMasterWrite)).Post("/agent/drafts/from-document/{id}", s.handleProposeBillFromDoc)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/agent/drafts/{id}/review", s.handleReviewDraft)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/agent/insights", s.handleListInsights)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Post("/agent/insights/scan", s.handleRunHabitScan)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Post("/agent/copilot", s.handleCopilotConverse)

			// Phase 4: Company Profile, Recurring Invoices, E-Invoice IRN, Fixed Assets, Knowledge & Tally Export
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/tenant/profile", s.handleGetTenantProfile)
			authed.With(middleware.RequirePermission(auth.PermMasterWrite)).Put("/tenant/profile", s.handleUpdateTenantProfile)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/invoices/{id}/irn", s.handleGenerateInvoiceIRN)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/invoices/recurring", s.handleListRecurring)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/invoices/recurring", s.handleCreateRecurring)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/invoices/recurring/run", s.handleRunRecurring)

			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/assets", s.handleListAssets)
			authed.With(middleware.RequirePermission(auth.PermMasterWrite)).Post("/assets", s.handleRegisterAsset)
			authed.With(middleware.RequirePermission(auth.PermLedgerPost)).Post("/assets/depreciate", s.handleRunDepreciation)

			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/knowledge/playbook", s.handleSearchPlaybook)
			authed.With(middleware.RequirePermission(auth.PermLedgerRead)).Get("/reports/tally-export", s.handleExportTallyXML)
		})
	})

	return r
}

func (s *apiServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.pool.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "degraded"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *apiServer) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string    `json:"email"`
		Password string    `json:"password"`
		TenantID uuid.UUID `json:"tenant_id"`
		TOTPCode string    `json:"totp_code"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if req.TenantID == uuid.Nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "tenant_id is required"})
		return
	}

	var userID uuid.UUID
	var passHash string
	var totpEnabled bool
	var totpEnc []byte
	var active bool

	err := s.pool.QueryRow(r.Context(),
		`SELECT id, password_hash, totp_enabled, totp_secret_enc, active FROM users WHERE email = $1`,
		strings.ToLower(strings.TrimSpace(req.Email)),
	).Scan(&userID, &passHash, &totpEnabled, &totpEnc, &active)
	if err != nil || !active || !auth.CheckPassword(passHash, req.Password) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
		return
	}

	if totpEnabled {
		secret, err := s.encryptor.Decrypt(totpEnc, []byte(userID.String()))
		if err != nil || !auth.VerifyTOTP(secret, req.TOTPCode, time.Now().UTC()) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid TOTP code"})
			return
		}
	}

	var role string
	var refreshRaw string
	err = platformdb.WithTenantTx(r.Context(), s.pool, req.TenantID, userID, "AUTH", func(tx pgx.Tx) error {
		var memberActive bool
		if err := tx.QueryRow(r.Context(),
			`SELECT role::text, active FROM tenant_memberships WHERE tenant_id = $1 AND user_id = $2`,
			req.TenantID, userID,
		).Scan(&role, &memberActive); err != nil || !memberActive {
			return errors.New("membership not active")
		}
		var err error
		refreshRaw, _, err = s.tokens.IssueRefreshToken(r.Context(), tx, req.TenantID, userID)
		return err
	})
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "no active membership for tenant"})
		return
	}

	accessToken, err := s.tokens.IssueAccessToken(userID, req.TenantID, role)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to issue token"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  accessToken,
		"refresh_token": refreshRaw,
		"expires_in":    int(s.cfg.AccessTokenTTL.Seconds()),
		"role":          role,
	})
}

func (s *apiServer) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TenantID     uuid.UUID `json:"tenant_id"`
		RefreshToken string    `json:"refresh_token"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil || req.TenantID == uuid.Nil || req.RefreshToken == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "tenant_id and refresh_token required"})
		return
	}

	var newRefresh, role string
	var userID uuid.UUID
	err := platformdb.WithTenantTx(r.Context(), s.pool, req.TenantID, uuid.Nil, "AUTH", func(tx pgx.Tx) error {
		var err error
		newRefresh, userID, _, err = s.tokens.RotateRefreshToken(r.Context(), tx, req.RefreshToken)
		if err != nil {
			return err
		}
		return tx.QueryRow(r.Context(),
			`SELECT role::text FROM tenant_memberships WHERE tenant_id = $1 AND user_id = $2 AND active = TRUE`,
			req.TenantID, userID,
		).Scan(&role)
	})
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	access, err := s.tokens.IssueAccessToken(userID, req.TenantID, role)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to issue access token"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  access,
		"refresh_token": newRefresh,
		"expires_in":    int(s.cfg.AccessTokenTTL.Seconds()),
	})
}

func (s *apiServer) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.ledger.ListAccounts(r.Context(), c.TenantID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleListParties(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.ledger.ListParties(r.Context(), c.TenantID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleCreateParty(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var req ledger.CreatePartyInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	req.TenantID = c.TenantID
	req.ActorID = c.UserID
	req.ActorRole = c.Role

	if req.PAN != "" {
		norm, entityType, ok := crypto.ParsePAN(req.PAN)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid PAN format"})
			return
		}
		enc, err := s.encryptor.Encrypt(norm, []byte(c.TenantID.String()))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to encrypt PAN"})
			return
		}
		req.PANEnc = enc
		req.PANHash = s.encryptor.BlindIndex(norm)
		req.PANEntityType = entityType
	}

	party, err := s.ledger.CreateParty(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, party)
}

func (s *apiServer) handlePostVoucher(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var req ledger.PostVoucherRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid voucher payload"})
		return
	}
	req.TenantID = c.TenantID
	req.ActorID = c.UserID
	req.ActorRole = c.Role

	v, err := s.ledger.PostVoucher(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (s *apiServer) handleReverseVoucher(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	voucherID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid voucher id"})
		return
	}
	var req struct {
		ReversalDate string `json:"reversal_date"`
		Reason       string `json:"reason"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	revDate := time.Now().UTC()
	if req.ReversalDate != "" {
		parsed, err := time.Parse("2006-01-02", req.ReversalDate)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "reversal_date must be YYYY-MM-DD"})
			return
		}
		revDate = parsed
	}

	rev, err := s.ledger.ReverseVoucher(r.Context(), ledger.ReverseVoucherRequest{
		TenantID:          c.TenantID,
		ActorID:           c.UserID,
		ActorRole:         c.Role,
		OriginalVoucherID: voucherID,
		ReversalDate:      revDate,
		Reason:            req.Reason,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, rev)
}

func (s *apiServer) handleTrialBalance(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	fy := r.URL.Query().Get("fy")
	if fy == "" {
		fy = platformdb.IndianFY(time.Now())
	}
	tb, err := s.ledger.GetTrialBalance(r.Context(), c.TenantID, fy)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, tb)
}

func (s *apiServer) handlePartyLedger(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	partyID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid party id"})
		return
	}
	fromStr := r.URL.Query().Get("from")
	toStr := r.URL.Query().Get("to")
	from := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Now().UTC().AddDate(1, 0, 0)
	if fromStr != "" {
		if t, err := time.Parse("2006-01-02", fromStr); err == nil {
			from = t
		}
	}
	if toStr != "" {
		if t, err := time.Parse("2006-01-02", toStr); err == nil {
			to = t
		}
	}
	rows, err := s.ledger.GetPartyLedger(r.Context(), c.TenantID, partyID, from, to)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleAgeingReport(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	asOf := time.Now().UTC()
	if s := r.URL.Query().Get("as_of"); s != "" {
		if t, err := time.Parse("2006-01-02", s); err == nil {
			asOf = t
		}
	}
	prefixes := []string{"11%", "20%"}
	if kind := r.URL.Query().Get("kind"); kind == "AR" {
		prefixes = []string{"11%"}
	} else if kind == "AP" {
		prefixes = []string{"20%"}
	}
	rows, err := s.ledger.GetAgeingReport(r.Context(), c.TenantID, asOf, prefixes)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleTallyImport(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 25<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed to read import file"})
		return
	}
	parsed, err := ledger.ParseTallyImport(raw)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, parsed)
}

func (s *apiServer) handleVerifyAudit(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	fy := r.URL.Query().Get("fy")
	report, err := s.ledger.VerifyAuditHashChain(r.Context(), c.TenantID, fy)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func corsMiddleware(allowed []string) func(http.Handler) http.Handler {
	allowSet := make(map[string]bool, len(allowed))
	for _, o := range allowed {
		allowSet[o] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if allowSet[origin] {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// Keep decimal referenced cleanly if unused in main handlers.
var _ = decimal.Zero
