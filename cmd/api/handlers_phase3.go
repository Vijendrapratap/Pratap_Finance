package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/vijendrapratap/finos/internal/compliance"
	"github.com/vijendrapratap/finos/internal/gateways"
	"github.com/vijendrapratap/finos/internal/payroll"
	"github.com/vijendrapratap/finos/internal/platform/crypto"
	"github.com/vijendrapratap/finos/internal/platform/middleware"
)

func (s *apiServer) handleListBankAccounts(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.gateways.ListBankAccounts(r.Context(), c.TenantID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleCreateBankAccount(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var req gateways.BankAccount
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid bank account payload"})
		return
	}
	acc, err := s.gateways.CreateBankAccount(r.Context(), c.TenantID, c.UserID, c.Role, req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, acc)
}

func (s *apiServer) handleListBankTransactions(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.gateways.ListTransactions(r.Context(), c.TenantID, r.URL.Query().Get("status"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleImportBankCSV(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	bankID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid bank account id"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 10<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed to read CSV payload"})
		return
	}
	rows, err := s.gateways.ImportCSVStatement(r.Context(), c.TenantID, c.UserID, c.Role, bankID, raw)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, rows)
}

func (s *apiServer) handleReconcileBankTx(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	txID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid transaction id"})
		return
	}
	var req gateways.ReconcileInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid reconcile payload"})
		return
	}
	req.TenantID = c.TenantID
	req.ActorID = c.UserID
	req.ActorRole = c.Role
	req.TransactionID = txID
	out, err := s.gateways.ReconcileTransaction(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *apiServer) handleGSTR1(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	res, err := s.compliance.PrepareGSTR1(r.Context(), c.TenantID, r.URL.Query().Get("period"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *apiServer) handleListGSTR2B(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.compliance.ListGSTR2BReconciliation(r.Context(), c.TenantID, r.URL.Query().Get("period"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleImportGSTR2B(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var req struct {
		ReturnPeriod string                        `json:"return_period"`
		Entries      []compliance.GSTR2BEntryInput `json:"entries"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 5<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid GSTR-2B payload"})
		return
	}
	rows, err := s.compliance.IngestAndReconcileGSTR2B(r.Context(), c.TenantID, c.UserID, c.Role, req.ReturnPeriod, req.Entries)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleGSTR3B(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	res, err := s.compliance.PrepareGSTR3B(r.Context(), c.TenantID, r.URL.Query().Get("period"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *apiServer) handleFileGSTReturn(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var req struct {
		ReturnPeriod string `json:"return_period"`
		ReturnType   string `json:"return_type"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid GST filing request"})
		return
	}
	res, err := s.compliance.FileGSTReturn(r.Context(), c.TenantID, c.UserID, c.Role, req.ReturnPeriod, req.ReturnType)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *apiServer) handleListEmployees(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.payroll.ListEmployees(r.Context(), c.TenantID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleCreateEmployee(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var req payroll.Employee
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid employee payload"})
		return
	}
	if req.PAN != "" {
		norm, _, ok := crypto.ParsePAN(req.PAN)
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
	}
	emp, err := s.payroll.CreateEmployee(r.Context(), c.TenantID, c.UserID, c.Role, req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, emp)
}

func (s *apiServer) handleListPayrollRuns(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.payroll.ListPayrollRuns(r.Context(), c.TenantID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleRunPayroll(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var req struct {
		PayMonth        string `json:"pay_month"`
		PostImmediately bool   `json:"post_immediately"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payroll run payload"})
		return
	}
	run, err := s.payroll.RunPayroll(r.Context(), c.TenantID, c.UserID, c.Role, req.PayMonth, req.PostImmediately)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func (s *apiServer) handleExportNEFT(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	runID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payroll run id"})
		return
	}
	raw, err := s.payroll.ExportNEFTCSV(r.Context(), c.TenantID, runID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", `attachment; filename="neft_payout.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *apiServer) handleTDSSummary(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.payroll.GetTDSSummary(r.Context(), c.TenantID, r.URL.Query().Get("fy"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleListDrafts(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.agent.ListDraftActions(r.Context(), c.TenantID, r.URL.Query().Get("status"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleProposeBillFromDoc(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	docID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid document id"})
		return
	}
	var req struct {
		Hint string `json:"hint"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
	draft, err := s.agent.ProposeBillFromDocument(r.Context(), c.TenantID, c.UserID, c.Role, docID, req.Hint)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, draft)
}

func (s *apiServer) handleReviewDraft(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	draftID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid draft id"})
		return
	}
	var req struct {
		Decision string `json:"decision"` // APPROVE or REJECT
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid review payload"})
		return
	}
	approve := strings.EqualFold(strings.TrimSpace(req.Decision), "APPROVE")
	out, err := s.agent.ReviewDraftAction(r.Context(), c.TenantID, c.UserID, c.Role, draftID, approve)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *apiServer) handleListInsights(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.agent.ListInsights(r.Context(), c.TenantID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleRunHabitScan(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.agent.RunHabitScan(r.Context(), c.TenantID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleCopilotConverse(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var req struct {
		ConversationID uuid.UUID `json:"conversation_id"`
		Message        string    `json:"message"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid copilot request"})
		return
	}
	reply, err := s.agent.Converse(r.Context(), c.TenantID, c.UserID, c.Role, req.ConversationID, req.Message)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, reply)
}
