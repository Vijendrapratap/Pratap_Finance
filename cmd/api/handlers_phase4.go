package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/vijendrapratap/finos/internal/assets"
	"github.com/vijendrapratap/finos/internal/compliance"
	"github.com/vijendrapratap/finos/internal/gateways"
	"github.com/vijendrapratap/finos/internal/invoicing"
	"github.com/vijendrapratap/finos/internal/knowledge"
	"github.com/vijendrapratap/finos/internal/ledger"
	"github.com/vijendrapratap/finos/internal/platform/auth"
	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
	"github.com/vijendrapratap/finos/internal/platform/middleware"
)

func (s *apiServer) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email        string `json:"email"`
		FullName     string `json:"full_name"`
		Password     string `json:"password"`
		CompanyName  string `json:"company_name"`
		EntityType   string `json:"entity_type"`
		StateCode    string `json:"state_code"`
		GSTIN        string `json:"gstin"`
		BusinessMode string `json:"business_mode"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid registration payload"})
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || len(req.Password) < 8 || strings.TrimSpace(req.CompanyName) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "email, password (8+ chars), and company_name are required"})
		return
	}
	entityType := strings.ToUpper(strings.TrimSpace(req.EntityType))
	if entityType == "" {
		entityType = "PVT_LTD"
	}
	stateCode := strings.TrimSpace(req.StateCode)
	if stateCode == "" {
		stateCode = "27"
	}
	bizMode := strings.ToUpper(strings.TrimSpace(req.BusinessMode))
	if bizMode == "" {
		bizMode = "TECH_STARTUP"
	}
	fullName := strings.TrimSpace(req.FullName)
	if fullName == "" {
		fullName = email
	}

	passHash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to hash password"})
		return
	}

	userID := uuid.New()
	tenantID := uuid.New()

	if _, err := s.pool.Exec(r.Context(), `
		INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, $4)
	`, userID, email, fullName, passHash); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "account with this email already exists"})
		return
	}

	var refreshRaw string
	err = platformdb.WithTenantTx(r.Context(), s.pool, tenantID, userID, auth.RoleFounderAdmin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO tenants (id, legal_name, entity_type, gstin, state_code)
			VALUES ($1, $2, $3::entity_type_enum, NULLIF($4, ''), $5)
		`, tenantID, strings.TrimSpace(req.CompanyName), entityType, strings.ToUpper(strings.TrimSpace(req.GSTIN)), stateCode); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO tenant_memberships (tenant_id, user_id, role) VALUES ($1, $2, 'FOUNDER_ADMIN')
		`, tenantID, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO tenant_profiles (tenant_id, business_mode) VALUES ($1, $2)
		`, tenantID, bizMode); err != nil {
			return err
		}
		if _, err := ledger.SeedDefaultIndianStartupCOA(r.Context(), tx, tenantID); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `SELECT fn_seed_payroll_accounts($1)`, tenantID); err != nil {
			return err
		}
		refreshRaw, _, err = s.tokens.IssueRefreshToken(r.Context(), tx, tenantID, userID)
		return err
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	// Seed default SAC catalog & bank/gateway accounts
	_, _ = s.invoicing.CreateItem(r.Context(), tenantID, userID, auth.RoleFounderAdmin, invoicing.ItemService{
		Code: "SAAS-DEV", Name: "Product Engineering & SaaS Retainer", Kind: "SERVICE", HSNSACCode: "998314", GSTRate: decimal.NewFromInt(18), Unit: "MONTH", Currency: "INR",
	})
	_, _ = s.invoicing.CreateItem(r.Context(), tenantID, userID, auth.RoleFounderAdmin, invoicing.ItemService{
		Code: "AI-ARCH", Name: "Technical Advisory & AI Architecture", Kind: "SERVICE", HSNSACCode: "998313", GSTRate: decimal.NewFromInt(18), Unit: "PROJECT", Currency: "INR",
	})
	_, _ = s.gateways.CreateBankAccount(r.Context(), tenantID, userID, auth.RoleFounderAdmin, gateways.BankAccount{
		ProviderName: "Primary Bank", AccountLabel: "Operating Current A/C", Currency: "INR", IsGateway: false,
	})
	_, _ = s.gateways.CreateBankAccount(r.Context(), tenantID, userID, auth.RoleFounderAdmin, gateways.BankAccount{
		ProviderName: "Skydo / Wise", AccountLabel: "Export FX Clearing", Currency: "USD", IsGateway: true,
	})

	accessToken, err := s.tokens.IssueAccessToken(userID, tenantID, auth.RoleFounderAdmin)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to issue token"})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"tenant_id":     tenantID,
		"user_id":       userID,
		"role":          auth.RoleFounderAdmin,
		"access_token":  accessToken,
		"refresh_token": refreshRaw,
		"expires_in":    int(s.cfg.AccessTokenTTL.Seconds()),
	})
}

func (s *apiServer) handleGetTenantProfile(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var res struct {
		TenantID           uuid.UUID `json:"tenant_id"`
		LegalName          string    `json:"legal_name"`
		EntityType         string    `json:"entity_type"`
		GSTIN              string    `json:"gstin"`
		StateCode          string    `json:"state_code"`
		ActiveLUTARN       string    `json:"active_lut_arn"`
		BusinessMode       string    `json:"business_mode"`
		UPIID              string    `json:"upi_id"`
		BankName           string    `json:"bank_name"`
		BankAccountNo      string    `json:"bank_account_no"`
		BankIFSC           string    `json:"bank_ifsc"`
		InvoiceTerms       string    `json:"invoice_terms"`
		DefaultSACCode     string    `json:"default_sac_code"`
		AutoRCMForeignSaaS bool      `json:"auto_rcm_foreign_saas"`
	}
	err := platformdb.WithTenantTx(r.Context(), s.pool, c.TenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `
			SELECT t.id, t.legal_name, t.entity_type::text, COALESCE(t.gstin, ''), COALESCE(t.state_code, ''),
			       COALESCE(t.active_lut_arn, ''), COALESCE(tp.business_mode, 'TECH_STARTUP'),
			       COALESCE(tp.upi_id, ''), COALESCE(tp.bank_name, ''), COALESCE(tp.bank_account_no, ''),
			       COALESCE(tp.bank_ifsc, ''), COALESCE(tp.invoice_terms, ''), COALESCE(tp.default_sac_code, '998314'),
			       COALESCE(tp.auto_rcm_foreign_saas, TRUE)
			FROM tenants t
			LEFT JOIN tenant_profiles tp ON tp.tenant_id = t.id
			WHERE t.id = $1
		`, c.TenantID).Scan(
			&res.TenantID, &res.LegalName, &res.EntityType, &res.GSTIN, &res.StateCode,
			&res.ActiveLUTARN, &res.BusinessMode, &res.UPIID, &res.BankName, &res.BankAccountNo,
			&res.BankIFSC, &res.InvoiceTerms, &res.DefaultSACCode, &res.AutoRCMForeignSaaS,
		)
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *apiServer) handleUpdateTenantProfile(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var req struct {
		LegalName          string `json:"legal_name"`
		GSTIN              string `json:"gstin"`
		StateCode          string `json:"state_code"`
		ActiveLUTARN       string `json:"active_lut_arn"`
		BusinessMode       string `json:"business_mode"`
		UPIID              string `json:"upi_id"`
		BankName           string `json:"bank_name"`
		BankAccountNo      string `json:"bank_account_no"`
		BankIFSC           string `json:"bank_ifsc"`
		InvoiceTerms       string `json:"invoice_terms"`
		DefaultSACCode     string `json:"default_sac_code"`
		AutoRCMForeignSaaS bool   `json:"auto_rcm_foreign_saas"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid profile payload"})
		return
	}
	err := platformdb.WithTenantTx(r.Context(), s.pool, c.TenantID, c.UserID, c.Role, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `
			UPDATE tenants
			SET legal_name = COALESCE(NULLIF($2, ''), legal_name),
			    gstin = NULLIF($3, ''),
			    state_code = NULLIF($4, ''),
			    active_lut_arn = NULLIF($5, ''),
			    updated_at = now()
			WHERE id = $1
		`, c.TenantID, strings.TrimSpace(req.LegalName), strings.ToUpper(strings.TrimSpace(req.GSTIN)),
			strings.TrimSpace(req.StateCode), strings.TrimSpace(req.ActiveLUTARN)); err != nil {
			return err
		}
		biz := strings.ToUpper(strings.TrimSpace(req.BusinessMode))
		if biz == "" {
			biz = "TECH_STARTUP"
		}
		sac := strings.TrimSpace(req.DefaultSACCode)
		if sac == "" {
			sac = "998314"
		}
		_, err := tx.Exec(r.Context(), `
			INSERT INTO tenant_profiles (
				tenant_id, business_mode, upi_id, bank_name, bank_account_no,
				bank_ifsc, invoice_terms, default_sac_code, auto_rcm_foreign_saas
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (tenant_id) DO UPDATE SET
				business_mode = EXCLUDED.business_mode,
				upi_id = EXCLUDED.upi_id,
				bank_name = EXCLUDED.bank_name,
				bank_account_no = EXCLUDED.bank_account_no,
				bank_ifsc = EXCLUDED.bank_ifsc,
				invoice_terms = COALESCE(NULLIF(EXCLUDED.invoice_terms, ''), tenant_profiles.invoice_terms),
				default_sac_code = EXCLUDED.default_sac_code,
				auto_rcm_foreign_saas = EXCLUDED.auto_rcm_foreign_saas,
				updated_at = now()
		`, c.TenantID, biz, strings.TrimSpace(req.UPIID), strings.TrimSpace(req.BankName),
			strings.TrimSpace(req.BankAccountNo), strings.ToUpper(strings.TrimSpace(req.BankIFSC)),
			strings.TrimSpace(req.InvoiceTerms), sac, req.AutoRCMForeignSaaS)
		return err
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.handleGetTenantProfile(w, r)
}

func (s *apiServer) handlePublicInvoice(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	view, err := s.invoicing.GetPublicInvoiceByToken(r.Context(), token)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *apiServer) handleGenerateInvoiceIRN(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	invID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid invoice id"})
		return
	}
	inv, err := s.invoicing.GetInvoice(r.Context(), c.TenantID, invID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	irn, ack, err := (compliance.SandboxGSPProvider{}).GenerateIRN(r.Context(), inv.PartyGSTIN, inv.InvoiceNumber, inv.TotalINR)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	updated, err := s.invoicing.SetInvoiceIRN(r.Context(), c.TenantID, c.UserID, c.Role, invID, irn, ack)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *apiServer) handleListRecurring(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.invoicing.ListRecurringSchedules(r.Context(), c.TenantID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleCreateRecurring(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var req invoicing.RecurringSchedule
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid recurring invoice payload"})
		return
	}
	out, err := s.invoicing.CreateRecurringSchedule(r.Context(), c.TenantID, c.UserID, c.Role, req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *apiServer) handleRunRecurring(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	generated, err := s.invoicing.RunDueRecurringSchedules(r.Context(), c.TenantID, c.UserID, c.Role, time.Now().UTC())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, generated)
}

func (s *apiServer) handleListAssets(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.assets.ListAssets(r.Context(), c.TenantID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleRegisterAsset(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var req assets.RegisterAssetInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid fixed asset payload"})
		return
	}
	req.TenantID = c.TenantID
	req.ActorID = c.UserID
	req.ActorRole = c.Role
	out, err := s.assets.RegisterAsset(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *apiServer) handleRunDepreciation(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	res, err := s.assets.RunMonthlyDepreciation(r.Context(), c.TenantID, c.UserID, c.Role, time.Now().UTC())
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *apiServer) handleSearchHSNSAC(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, knowledge.SearchHSNSAC(r.URL.Query().Get("q")))
}

func (s *apiServer) handleGetFXRate(w http.ResponseWriter, r *http.Request) {
	quote := invoicing.FetchReferenceFXRate(r.Context(), r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	writeJSON(w, http.StatusOK, quote)
}

func (s *apiServer) handleSearchPlaybook(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.knowledge.SearchPlaybook(r.Context(), c.TenantID, r.URL.Query().Get("q"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleExportTallyXML(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	fy := r.URL.Query().Get("fy")
	raw, err := s.reports.ExportTallyXML(r.Context(), c.TenantID, fy)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/xml")
	w.Header().Set("Content-Disposition", `attachment; filename="finos_tally_export.xml"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}
