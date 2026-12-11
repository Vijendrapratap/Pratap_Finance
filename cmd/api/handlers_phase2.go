package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/vijendrapratap/finos/internal/expenses"
	"github.com/vijendrapratap/finos/internal/invoicing"
	"github.com/vijendrapratap/finos/internal/platform/middleware"
	"github.com/vijendrapratap/finos/internal/vault"
)

func (s *apiServer) handleListDocuments(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	docs, err := s.vault.ListDocuments(r.Context(), c.TenantID, r.URL.Query().Get("fy"), r.URL.Query().Get("category"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, docs)
}

func (s *apiServer) handleUploadDocument(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	if err := r.ParseMultipartForm(25 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "multipart form required (max 25MB)"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "file field is required"})
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, 25<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed to read uploaded file"})
		return
	}

	mimeType := strings.TrimSpace(header.Header.Get("Content-Type"))
	if mimeType == "" || mimeType == "application/octet-stream" {
		mimeType = http.DetectContentType(data)
	}

	var tags []string
	if rawTags := strings.TrimSpace(r.FormValue("tags")); rawTags != "" {
		for _, t := range strings.Split(rawTags, ",") {
			if clean := strings.TrimSpace(t); clean != "" {
				tags = append(tags, clean)
			}
		}
	}

	var linkID *uuid.UUID
	if rawLinkID := strings.TrimSpace(r.FormValue("link_entity_id")); rawLinkID != "" {
		if parsed, parseErr := uuid.Parse(rawLinkID); parseErr == nil {
			linkID = &parsed
		}
	}

	doc, err := s.vault.UploadDocument(r.Context(), vault.UploadInput{
		TenantID:      c.TenantID,
		ActorID:       c.UserID,
		ActorRole:     c.Role,
		FileName:      header.Filename,
		MimeType:      mimeType,
		Data:          data,
		DocCategory:   r.FormValue("doc_category"),
		FinancialYear: r.FormValue("financial_year"),
		Tags:          tags,
		Notes:         r.FormValue("notes"),
		LinkEntity:    r.FormValue("link_entity"),
		LinkEntityID:  linkID,
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, doc)
}

func (s *apiServer) handleDownloadDocument(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	docID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid document id"})
		return
	}
	doc, raw, err := s.vault.DownloadDocument(r.Context(), c.TenantID, docID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", doc.MimeType)
	w.Header().Set("Content-Disposition", `inline; filename="`+doc.FileName+`"`)
	w.Header().Set("X-FinOS-SHA256", doc.SHA256Checksum)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *apiServer) handleListItems(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	items, err := s.invoicing.ListItems(r.Context(), c.TenantID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *apiServer) handleCreateItem(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var req invoicing.ItemService
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid item payload"})
		return
	}
	item, err := s.invoicing.CreateItem(r.Context(), c.TenantID, c.UserID, c.Role, req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *apiServer) handleListInvoices(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.invoicing.ListInvoices(r.Context(), c.TenantID, r.URL.Query().Get("fy"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleCreateInvoice(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var req invoicing.CreateInvoiceInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid invoice payload"})
		return
	}
	req.TenantID = c.TenantID
	req.ActorID = c.UserID
	req.ActorRole = c.Role
	inv, err := s.invoicing.CreateInvoice(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, inv)
}

func (s *apiServer) handleGetInvoice(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid invoice id"})
		return
	}
	inv, err := s.invoicing.GetInvoice(r.Context(), c.TenantID, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

func (s *apiServer) handlePostInvoice(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid invoice id"})
		return
	}
	inv, err := s.invoicing.PostInvoice(r.Context(), c.TenantID, c.UserID, c.Role, id)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

func (s *apiServer) handleRecordReceipt(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid invoice id"})
		return
	}
	var req invoicing.RecordReceiptInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid receipt payload"})
		return
	}
	req.TenantID = c.TenantID
	req.ActorID = c.UserID
	req.ActorRole = c.Role
	req.InvoiceID = id
	inv, err := s.invoicing.RecordReceipt(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

func (s *apiServer) handleListBills(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	rows, err := s.expenses.ListBills(r.Context(), c.TenantID, r.URL.Query().Get("fy"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleCreateBill(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	var req expenses.CreateBillInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid bill payload"})
		return
	}
	req.TenantID = c.TenantID
	req.ActorID = c.UserID
	req.ActorRole = c.Role
	bill, err := s.expenses.CreateBill(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, bill)
}

func (s *apiServer) handlePostBill(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid bill id"})
		return
	}
	bill, err := s.expenses.PostBill(r.Context(), c.TenantID, c.UserID, c.Role, id)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, bill)
}

func (s *apiServer) handleRecordBillPayment(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid bill id"})
		return
	}
	var req expenses.RecordBillPaymentInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payment payload"})
		return
	}
	req.TenantID = c.TenantID
	req.ActorID = c.UserID
	req.ActorRole = c.Role
	req.BillID = id
	bill, err := s.expenses.RecordPayment(r.Context(), req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, bill)
}

func (s *apiServer) handleFinancialStatements(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	stmt, err := s.reports.GetFinancialStatements(r.Context(), c.TenantID, r.URL.Query().Get("fy"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, stmt)
}

func (s *apiServer) handleListActivity(w http.ResponseWriter, r *http.Request) {
	c, _ := middleware.ClaimsFromContext(r.Context())
	limit := 60
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	items, err := s.reports.ListActivity(r.Context(), c.TenantID, r.URL.Query().Get("table"), limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, items)
}
