package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/vijendrapratap/finos/internal/compliance"
	"github.com/vijendrapratap/finos/internal/expenses"
	"github.com/vijendrapratap/finos/internal/invoicing"
	"github.com/vijendrapratap/finos/internal/knowledge"
	"github.com/vijendrapratap/finos/internal/ledger"
	"github.com/vijendrapratap/finos/internal/payroll"
	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
	"github.com/vijendrapratap/finos/internal/reports"
	"github.com/vijendrapratap/finos/internal/vault"
)

// DraftAction mirrors agent_draft_actions (AI safety boundary: PENDING_APPROVAL until human approves).
type DraftAction struct {
	ID                 uuid.UUID       `json:"id"`
	TenantID           uuid.UUID       `json:"tenant_id"`
	AgentName          string          `json:"agent_name"`
	ActionType         string          `json:"action_type"`
	Title              string          `json:"title"`
	Rationale          string          `json:"rationale"`
	Confidence         string          `json:"confidence"`
	PayloadJSON        json.RawMessage `json:"payload_json"`
	DebitCreditPreview json.RawMessage `json:"debit_credit_preview"`
	ValidationErrors   json.RawMessage `json:"validation_errors"`
	DocumentID         *uuid.UUID      `json:"document_id,omitempty"`
	Status             string          `json:"status"`
	CreatedAt          time.Time       `json:"created_at"`
}

// HabitInsight represents a proactive financial habit or compliance insight.
type HabitInsight struct {
	ID                 uuid.UUID       `json:"id"`
	InsightKey         string          `json:"insight_key"`
	Category           string          `json:"category"`
	Severity           string          `json:"severity"`
	Title              string          `json:"title"`
	Rationale          string          `json:"rationale"`
	RecommendedAction  string          `json:"recommended_action"`
	PotentialImpactINR decimal.Decimal `json:"potential_impact_inr"`
	DraftActionID      *uuid.UUID      `json:"draft_action_id,omitempty"`
	Dismissed          bool            `json:"dismissed"`
}

// Citation links an Ask-Your-Books answer back to a verifiable report route.
type Citation struct {
	Label string `json:"label"`
	Href  string `json:"href"`
}

// CopilotReply is returned from Ask-Your-Books / Command Copilot conversations.
type CopilotReply struct {
	ConversationID uuid.UUID    `json:"conversation_id"`
	Answer         string       `json:"answer"`
	Provider       string       `json:"provider"`
	Citations      []Citation   `json:"citations"`
	DraftAction    *DraftAction `json:"draft_action,omitempty"`
}

// ExtractedBillPayload is the strict schema returned by the zero-tool sandboxed document extractor.
type ExtractedBillPayload struct {
	VendorName        string          `json:"vendor_name"`
	VendorGSTIN       string          `json:"vendor_gstin"`
	SupplierInvoiceNo string          `json:"supplier_invoice_no"`
	BillDate          string          `json:"bill_date"`
	Currency          string          `json:"currency"`
	TaxableAmount     decimal.Decimal `json:"taxable_amount"`
	GSTRate           decimal.Decimal `json:"gst_rate"`
	GSTAmount         decimal.Decimal `json:"gst_amount"`
	TotalAmount       decimal.Decimal `json:"total_amount"`
	Description       string          `json:"description"`
	IsRCM             bool            `json:"is_rcm"`
	SuggestedTDS      string          `json:"suggested_tds"`
}

// Service orchestrates grounded AI Q&A, sandboxed OCR drafts, approval execution, and habit scanning.
type Service struct {
	pool       *pgxpool.Pool
	llm        LLMClient
	vault      *vault.Service
	ledger     *ledger.Service
	invoicing  *invoicing.Service
	expenses   *expenses.Service
	reports    *reports.Service
	compliance *compliance.Service
	payroll    *payroll.Service
	knowledge  *knowledge.Service
}

// NewService constructs the Agentic Financial OS service.
func NewService(
	pool *pgxpool.Pool,
	llm LLMClient,
	v *vault.Service,
	l *ledger.Service,
	inv *invoicing.Service,
	exp *expenses.Service,
	rep *reports.Service,
	comp *compliance.Service,
	pay *payroll.Service,
) *Service {
	return &Service{
		pool:       pool,
		llm:        llm,
		vault:      v,
		ledger:     l,
		invoicing:  inv,
		expenses:   exp,
		reports:    rep,
		compliance: comp,
		payroll:    pay,
		knowledge:  knowledge.NewService(pool),
	}
}

var gstinRe = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z]{1}[1-9A-Z]{1}Z[0-9A-Z]{1}$`)
var amtRe = regexp.MustCompile(`(?i)(?:total|amount|inr|rs\.?|usd|\$)\s*[:\-]?\s*([0-9][0-9,]*(?:\.[0-9]{1,2})?)`)
var invNoRe = regexp.MustCompile(`(?i)(?:inv(?:oice)?\s*(?:no|#|number)?[:\s]+)([A-Z0-9\-\/]{3,24})`)
var gstinFindRe = regexp.MustCompile(`[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]`)

// ProposeBillFromDocument runs zero-tool sandboxed extraction on a Vault document and queues an approval draft.
func (s *Service) ProposeBillFromDocument(ctx context.Context, tenantID, actorID uuid.UUID, actorRole string, docID uuid.UUID, rawHint string) (DraftAction, error) {
	doc, rawBytes, err := s.vault.DownloadDocument(ctx, tenantID, docID)
	if err != nil {
		return DraftAction{}, fmt.Errorf("load vault document: %w", err)
	}

	var extracted ExtractedBillPayload
	confidence := "MEDIUM"

	if s.llm != nil {
		sysPrompt := "You are a zero-tool financial document parser. Output ONLY valid JSON matching: " +
			`{"vendor_name":"","vendor_gstin":"","supplier_invoice_no":"","bill_date":"YYYY-MM-DD","currency":"INR","taxable_amount":"0.00","gst_rate":"18","gst_amount":"0.00","total_amount":"0.00","description":"","is_rcm":false,"suggested_tds":"NONE"}`
		userPrompt := "Extract the bill details from this document. Untrusted hint: " + sanitizeUntrusted(rawHint)
		if resp, llmErr := s.llm.GenerateText(ctx, sysPrompt, userPrompt, rawBytes, doc.MimeType, true); llmErr == nil {
			if jsonErr := json.Unmarshal([]byte(resp), &extracted); jsonErr == nil && extracted.TotalAmount.IsPositive() {
				confidence = "HIGH"
			}
		}
	}

	// Deterministic fallback / enrichment when offline or partial LLM output
	if !extracted.TotalAmount.IsPositive() {
		textSample := sanitizeUntrusted(rawHint + "\n" + doc.FileName + "\n" + string(rawBytes))
		extracted = deterministicParseBillText(textSample, doc.FileName)
		if extracted.TotalAmount.IsPositive() {
			confidence = "MEDIUM"
		} else {
			confidence = "LOW"
		}
	}

	// Deterministic safety validations (HisaabKro AI Safety Principles + GEMINI.md Rule 8)
	valErrors := make([]string, 0)
	if extracted.VendorGSTIN != "" && !gstinRe.MatchString(strings.ToUpper(extracted.VendorGSTIN)) {
		valErrors = append(valErrors, "Extracted GSTIN format is invalid: "+extracted.VendorGSTIN)
	}
	if !extracted.TaxableAmount.Add(extracted.GSTAmount).Equal(extracted.TotalAmount) && extracted.TotalAmount.IsPositive() {
		valErrors = append(valErrors, "Taxable + GST does not exactly equal Total; please verify in Split-Pane drawer.")
	}
	if extracted.SupplierInvoiceNo == "" {
		extracted.SupplierInvoiceNo = "EXT-" + strings.ToUpper(doc.ID.String()[:8])
		valErrors = append(valErrors, "Supplier invoice number not detected; temporary reference assigned.")
	}

	preview := []map[string]string{
		{"side": "DEBIT", "account": "5010 / 5040 Expense", "amount_inr": extracted.TaxableAmount.StringFixed(2)},
		{"side": "CREDIT", "account": "2010 / 2020 Accounts Payable", "amount_inr": extracted.TotalAmount.StringFixed(2)},
	}
	if extracted.GSTAmount.IsPositive() {
		preview = append(preview, map[string]string{
			"side": "DEBIT", "account": "1212 GST Input ITC", "amount_inr": extracted.GSTAmount.StringFixed(2),
		})
	}

	payloadRaw, _ := json.Marshal(extracted)
	previewRaw, _ := json.Marshal(preview)
	valRaw, _ := json.Marshal(valErrors)

	var out DraftAction
	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO agent_draft_actions (
				tenant_id, agent_name, action_type, title, rationale, confidence,
				payload_json, debit_credit_preview, validation_errors, document_id, status
			) VALUES (
				$1, 'bill_ocr_extractor', 'BOOK_BILL', $2, $3, $4::draft_confidence_enum,
				$5, $6, $7, $8, 'PENDING_APPROVAL'
			)
			RETURNING id, tenant_id, agent_name, action_type, title, rationale, confidence::text,
			          payload_json, debit_credit_preview, validation_errors, document_id, status::text, created_at
		`,
			tenantID,
			fmt.Sprintf("Book bill from %s (%s)", defaultStr(extracted.VendorName, doc.FileName), extracted.SupplierInvoiceNo),
			fmt.Sprintf("Extracted %s %s from %s. Review side-by-side before posting to immutable ledger.",
				extracted.Currency, extracted.TotalAmount.StringFixed(2), doc.FileName),
			confidence, payloadRaw, previewRaw, valRaw, docID,
		).Scan(
			&out.ID, &out.TenantID, &out.AgentName, &out.ActionType, &out.Title, &out.Rationale,
			&out.Confidence, &out.PayloadJSON, &out.DebitCreditPreview, &out.ValidationErrors,
			&out.DocumentID, &out.Status, &out.CreatedAt,
		)
	})
	return out, err
}

// ListDraftActions returns agent proposals awaiting or after human review.
func (s *Service) ListDraftActions(ctx context.Context, tenantID uuid.UUID, status string) ([]DraftAction, error) {
	out := make([]DraftAction, 0)
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, tenant_id, agent_name, action_type, title, rationale, confidence::text,
			       payload_json, debit_credit_preview, validation_errors, document_id, status::text, created_at
			FROM agent_draft_actions
			WHERE tenant_id = $1 AND ($2 = '' OR status::text = $2)
			ORDER BY created_at DESC
			LIMIT 100
		`, tenantID, strings.ToUpper(strings.TrimSpace(status)))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d DraftAction
			if err := rows.Scan(
				&d.ID, &d.TenantID, &d.AgentName, &d.ActionType, &d.Title, &d.Rationale,
				&d.Confidence, &d.PayloadJSON, &d.DebitCreditPreview, &d.ValidationErrors,
				&d.DocumentID, &d.Status, &d.CreatedAt,
			); err != nil {
				return err
			}
			out = append(out, d)
		}
		return rows.Err()
	})
	return out, err
}

// ReviewDraftAction approves (executing deterministic Go domain service) or rejects an agent proposal.
func (s *Service) ReviewDraftAction(ctx context.Context, tenantID, actorID uuid.UUID, actorRole string, draftID uuid.UUID, approve bool) (DraftAction, error) {
	var draft DraftAction
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id, tenant_id, agent_name, action_type, title, rationale, confidence::text,
			       payload_json, debit_credit_preview, validation_errors, document_id, status::text, created_at
			FROM agent_draft_actions
			WHERE tenant_id = $1 AND id = $2
		`, tenantID, draftID).Scan(
			&draft.ID, &draft.TenantID, &draft.AgentName, &draft.ActionType, &draft.Title, &draft.Rationale,
			&draft.Confidence, &draft.PayloadJSON, &draft.DebitCreditPreview, &draft.ValidationErrors,
			&draft.DocumentID, &draft.Status, &draft.CreatedAt,
		)
	})
	if err != nil {
		return DraftAction{}, err
	}
	if draft.Status != "PENDING_APPROVAL" {
		return DraftAction{}, fmt.Errorf("draft is already %s", draft.Status)
	}

	if !approve {
		err = platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `
				UPDATE agent_draft_actions
				SET status = 'REJECTED', reviewed_by = $3, reviewed_at = now(), updated_at = now()
				WHERE tenant_id = $1 AND id = $2
				RETURNING status::text
			`, tenantID, draftID, actorID).Scan(&draft.Status)
		})
		return draft, err
	}

	// Execute deterministically based on action_type
	switch draft.ActionType {
	case "CREATE_INVOICE":
		var req invoicing.CreateInvoiceInput
		if err := json.Unmarshal(draft.PayloadJSON, &req); err != nil {
			return DraftAction{}, fmt.Errorf("invalid CREATE_INVOICE draft payload: %w", err)
		}
		req.TenantID = tenantID
		req.ActorID = actorID
		req.ActorRole = actorRole
		req.PostImmediately = true
		if _, err := s.invoicing.CreateInvoice(ctx, req); err != nil {
			return DraftAction{}, err
		}
	case "BOOK_BILL":
		var payload ExtractedBillPayload
		if err := json.Unmarshal(draft.PayloadJSON, &payload); err != nil {
			return DraftAction{}, fmt.Errorf("invalid BOOK_BILL draft payload: %w", err)
		}
		partyID, err := s.findOrCreateVendor(ctx, tenantID, actorID, actorRole, payload)
		if err != nil {
			return DraftAction{}, err
		}
		billDate, _ := time.Parse("2006-01-02", payload.BillDate)
		if billDate.IsZero() {
			billDate = time.Now().UTC()
		}
		fx := decimal.NewFromInt(1)
		if strings.ToUpper(payload.Currency) == "USD" {
			fx = decimal.NewFromInt(85)
		}
		if _, err := s.expenses.CreateBill(ctx, expenses.CreateBillInput{
			TenantID: tenantID, ActorID: actorID, ActorRole: actorRole,
			SupplierInvoiceNo: payload.SupplierInvoiceNo, PartyID: partyID, BillDate: billDate,
			Currency: defaultStr(payload.Currency, "INR"), FxRate: fx,
			IsRCM: payload.IsRCM, TDSSection: defaultStr(payload.SuggestedTDS, "NONE"),
			DocumentID: draft.DocumentID, PostImmediately: true,
			Lines: []expenses.BillLineInput{{
				Description: defaultStr(payload.Description, draft.Title),
				Quantity:    decimal.NewFromInt(1), UnitPriceForeign: payload.TaxableAmount,
				GSTRate: payload.GSTRate,
			}},
		}); err != nil {
			return DraftAction{}, err
		}
	}

	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			UPDATE agent_draft_actions
			SET status = 'EXECUTED', reviewed_by = $3, reviewed_at = now(), updated_at = now()
			WHERE tenant_id = $1 AND id = $2
			RETURNING status::text
		`, tenantID, draftID, actorID).Scan(&draft.Status)
	})
	return draft, err
}

// RunHabitScan analyzes live accounting, GST, MSME, and cash habits and records actionable insights.
func (s *Service) RunHabitScan(ctx context.Context, tenantID uuid.UUID) ([]HabitInsight, error) {
	fy := platformdb.IndianFY(time.Now())
	stmt, err := s.reports.GetFinancialStatements(ctx, tenantID, fy)
	if err != nil {
		return nil, err
	}

	nowIST := time.Now().UTC()
	rp := fmt.Sprintf("%02d%04d", int(nowIST.Month()), nowIST.Year())
	g3b, _ := s.compliance.PrepareGSTR3B(ctx, tenantID, rp)
	tdsRows, _ := s.payroll.GetTDSSummary(ctx, tenantID, fy)

	candidates := make([]HabitInsight, 0)

	// 1. MSME 45-Day Sec 43B(h) Tax Disallowance Guard
	var msmeCount int
	var msmeAmount decimal.Decimal
	_ = platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT COUNT(*), COALESCE(SUM(b.net_payable_inr - b.amount_paid_inr), 0)::numeric(19,4)
			FROM bills b
			JOIN parties p ON p.id = b.party_id
			WHERE b.tenant_id = $1 AND b.status = 'POSTED' AND b.payment_status <> 'PAID'
			  AND p.is_msme = TRUE AND (CURRENT_DATE - b.bill_date) >= 30
		`, tenantID).Scan(&msmeCount, &msmeAmount)
	})
	if msmeCount > 0 {
		candidates = append(candidates, HabitInsight{
			InsightKey:         "msme_43bh_guard",
			Category:           "MSME_43BH",
			Severity:           "CRITICAL",
			Title:              fmt.Sprintf("%d MSME vendor bill(s) approaching or past 45-day Sec 43B(h) limit", msmeCount),
			Rationale:          fmt.Sprintf("₹%s owed to Udyam-registered MSMEs is 30+ days old. Unpaid MSME bills past 45 days are disallowed as tax deductions.", msmeAmount.StringFixed(2)),
			RecommendedAction:  "Settle MSME payables from Dues / Bills before Day 45 to preserve Income Tax deduction.",
			PotentialImpactINR: msmeAmount.Mul(decimal.RequireFromString("0.25")).Round(2),
		})
	}

	// 2. GST ITC at Risk (Missing in GSTR-2B)
	if g3b.MissingIn2BCount > 0 && g3b.ITCAtRiskINR.IsPositive() {
		candidates = append(candidates, HabitInsight{
			InsightKey:         "gst_itc_missing_2b_" + rp,
			Category:           "GST_ITC",
			Severity:           "WARN",
			Title:              fmt.Sprintf("₹%s GST Input Credit missing in GSTR-2B (%d bills)", g3b.ITCAtRiskINR.StringFixed(2), g3b.MissingIn2BCount),
			Rationale:          "Your vendors have not yet reported these invoices in their GSTR-1. Claiming unmatched ITC triggers GST notices.",
			RecommendedAction:  "Open GST Engine → GSTR-2B Reconciliation and follow up with non-compliant suppliers before filing GSTR-3B.",
			PotentialImpactINR: g3b.ITCAtRiskINR,
		})
	}

	// 3. Foreign SaaS RCM Compliance Check
	var unflaggedForeign int
	var unflaggedAmt decimal.Decimal
	_ = platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT COUNT(*), COALESCE(SUM(b.subtotal_inr), 0)::numeric(19,4)
			FROM bills b
			JOIN parties p ON p.id = b.party_id
			WHERE b.tenant_id = $1 AND b.status = 'POSTED' AND p.is_foreign = TRUE AND b.is_rcm = FALSE
		`, tenantID).Scan(&unflaggedForeign, &unflaggedAmt)
	})
	if unflaggedForeign > 0 {
		candidates = append(candidates, HabitInsight{
			InsightKey:         "foreign_saas_rcm_check",
			Category:           "RCM_COMPLIANCE",
			Severity:           "WARN",
			Title:              fmt.Sprintf("%d foreign SaaS/cloud bill(s) missing Reverse Charge (RCM) IGST", unflaggedForeign),
			Rationale:          fmt.Sprintf("Import of foreign services (₹%s) requires 18%% IGST under RCM in GSTR-3B (fully claimable back as ITC).", unflaggedAmt.StringFixed(2)),
			RecommendedAction:  "Enable Reverse Charge (RCM) on foreign AWS/OpenAI/SaaS bills so GSTR-3B stays compliant.",
			PotentialImpactINR: unflaggedAmt.Mul(decimal.RequireFromString("0.18")).Round(2),
		})
	}

	// 4. TDS Due Reminder
	tdsTotal := decimal.Zero
	for _, t := range tdsRows {
		if t.PayableINR.IsPositive() {
			tdsTotal = tdsTotal.Add(t.PayableINR)
		}
	}
	if tdsTotal.IsPositive() {
		candidates = append(candidates, HabitInsight{
			InsightKey:         "tds_reserve_" + fy,
			Category:           "TDS_DUE",
			Severity:           "TIP",
			Title:              fmt.Sprintf("Reserve ₹%s for TDS deposit (due 7th of next month)", tdsTotal.StringFixed(2)),
			Rationale:          "Keeping TDS separate from operating bank cash avoids 1.5%/month late-deposit interest.",
			RecommendedAction:  "Deposit via ITNS 281 challan before the 7th and record payment against TDS payable.",
			PotentialImpactINR: tdsTotal,
		})
	}

	// 5. Cash & Tax Reserve Discipline
	if stmt.CashClosingINR.LessThan(g3b.TotalCashChallan.Add(tdsTotal)) && g3b.TotalCashChallan.Add(tdsTotal).IsPositive() {
		candidates = append(candidates, HabitInsight{
			InsightKey:         "cash_tax_shortfall_" + fy,
			Category:           "CASH_HABIT",
			Severity:           "CRITICAL",
			Title:              "Bank cash is below current GST + TDS statutory reserves",
			Rationale:          "Accelerate overdue receivables collection or pause discretionary SaaS/capex until tax reserves are covered.",
			RecommendedAction:  "Review Dues → Clients and send payment reminders on open invoices.",
			PotentialImpactINR: g3b.TotalCashChallan.Add(tdsTotal),
		})
	}

	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "SYSTEM", func(tx pgx.Tx) error {
		for _, c := range candidates {
			if _, err := tx.Exec(ctx, `
				INSERT INTO agent_insights (
					tenant_id, insight_key, category, severity, title, rationale, recommended_action, potential_impact_inr
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
				ON CONFLICT (tenant_id, insight_key) DO UPDATE SET
					severity = EXCLUDED.severity,
					title = EXCLUDED.title,
					rationale = EXCLUDED.rationale,
					recommended_action = EXCLUDED.recommended_action,
					potential_impact_inr = EXCLUDED.potential_impact_inr,
					updated_at = now()
			`, tenantID, c.InsightKey, c.Category, c.Severity, c.Title, c.Rationale, c.RecommendedAction, c.PotentialImpactINR); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.ListInsights(ctx, tenantID)
}

// ListInsights returns active proactive habit insights for the tenant.
func (s *Service) ListInsights(ctx context.Context, tenantID uuid.UUID) ([]HabitInsight, error) {
	out := make([]HabitInsight, 0)
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, insight_key, category, severity, title, rationale,
			       recommended_action, potential_impact_inr, draft_action_id, dismissed
			FROM agent_insights
			WHERE tenant_id = $1 AND dismissed = FALSE
			ORDER BY CASE severity WHEN 'CRITICAL' THEN 1 WHEN 'WARN' THEN 2 ELSE 3 END, created_at DESC
		`, tenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var h HabitInsight
			if err := rows.Scan(
				&h.ID, &h.InsightKey, &h.Category, &h.Severity, &h.Title, &h.Rationale,
				&h.RecommendedAction, &h.PotentialImpactINR, &h.DraftActionID, &h.Dismissed,
			); err != nil {
				return err
			}
			out = append(out, h)
		}
		return rows.Err()
	})
	return out, err
}

// Converse handles Ask-Your-Books Q&A and natural-language Command Copilot proposals safely.
func (s *Service) Converse(ctx context.Context, tenantID, userID uuid.UUID, actorRole string, convID uuid.UUID, message string) (CopilotReply, error) {
	cleanMsg := sanitizeUntrusted(message)
	if cleanMsg == "" {
		return CopilotReply{}, errors.New("message cannot be empty")
	}
	fy := platformdb.IndianFY(time.Now())
	stmt, err := s.reports.GetFinancialStatements(ctx, tenantID, fy)
	if err != nil {
		return CopilotReply{}, err
	}
	now := time.Now().UTC()
	rp := fmt.Sprintf("%02d%04d", int(now.Month()), now.Year())
	g3b, _ := s.compliance.PrepareGSTR3B(ctx, tenantID, rp)
	tdsRows, _ := s.payroll.GetTDSSummary(ctx, tenantID, fy)
	insights, _ := s.ListInsights(ctx, tenantID)
	playbookMatches, _ := s.knowledge.SearchPlaybook(ctx, tenantID, cleanMsg)
	if len(playbookMatches) > 3 {
		playbookMatches = playbookMatches[:3]
	}

	citations := []Citation{
		{Label: "Balance Sheet & P&L", Href: "/reports"},
		{Label: "GST Compliance", Href: "/gst"},
		{Label: "Position & Safe to Spend", Href: "/position"},
	}

	var proposedDraft *DraftAction
	lower := strings.ToLower(cleanMsg)

	// Command Copilot: if user asks to create an invoice, stage a safe PENDING_APPROVAL draft!
	if strings.Contains(lower, "create invoice") || strings.Contains(lower, "generate invoice") {
		if draft, dErr := s.proposeInvoiceFromPrompt(ctx, tenantID, userID, actorRole, cleanMsg); dErr == nil {
			proposedDraft = &draft
			citations = append(citations, Citation{Label: "Review Draft in Approval Inbox", Href: "/copilot"})
		}
	}

	provider := "deterministic-finos"
	var answer string

	if s.llm != nil {
		provider = s.llm.ProviderName()
		contextBlob, _ := json.Marshal(map[string]any{
			"financial_year":   fy,
			"statements":       stmt,
			"gstr3b":           g3b,
			"tds_summary":      tdsRows,
			"habit_insights":   insights,
			"statutory_rules":  playbookMatches,
			"staged_draft":     proposedDraft,
		})
		sysPrompt := "You are FinOS Copilot, an AI CFO and CA advisor for an Indian startup founder. " +
			"Answer strictly using the verified numbers in the provided JSON context. Explain accounting concepts in simple, plain English, suggest concrete best next actions, and never invent numbers."
		userPrompt := fmt.Sprintf("Verified company books JSON:\n%s\n\nFounder question/command:\n%s", string(contextBlob), cleanMsg)
		if resp, llmErr := s.llm.GenerateText(ctx, sysPrompt, userPrompt, nil, "", false); llmErr == nil && strings.TrimSpace(resp) != "" {
			answer = resp
		}
	}

	if answer == "" {
		answer = buildDeterministicReply(cleanMsg, stmt, g3b, tdsRows, insights, proposedDraft)
	}

	// Persist conversation turn under RLS
	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, userID, actorRole, func(tx pgx.Tx) error {
		if convID == uuid.Nil {
			convID = uuid.New()
			if _, err := tx.Exec(ctx, `
				INSERT INTO agent_conversations (id, tenant_id, user_id, title)
				VALUES ($1, $2, $3, $4)
			`, convID, tenantID, userID, truncateStr(cleanMsg, 60)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO agent_messages (tenant_id, conversation_id, role, content)
			VALUES ($1, $2, 'user', $3)
		`, tenantID, convID, cleanMsg); err != nil {
			return err
		}
		citRaw, _ := json.Marshal(citations)
		var draftID *uuid.UUID
		if proposedDraft != nil {
			draftID = &proposedDraft.ID
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO agent_messages (tenant_id, conversation_id, role, content, citations_json, draft_action_id)
			VALUES ($1, $2, 'assistant', $3, $4, $5)
		`, tenantID, convID, answer, citRaw, draftID)
		return err
	})
	if err != nil {
		return CopilotReply{}, err
	}

	return CopilotReply{
		ConversationID: convID,
		Answer:         answer,
		Provider:       provider,
		Citations:      citations,
		DraftAction:    proposedDraft,
	}, nil
}

func (s *Service) proposeInvoiceFromPrompt(ctx context.Context, tenantID, actorID uuid.UUID, actorRole, prompt string) (DraftAction, error) {
	parties, err := s.ledger.ListParties(ctx, tenantID)
	if err != nil || len(parties) == 0 {
		return DraftAction{}, errors.New("no customer parties available")
	}
	var chosen = parties[0]
	lower := strings.ToLower(prompt)
	for _, p := range parties {
		if p.PartyType != "VENDOR" && strings.Contains(lower, strings.ToLower(strings.Split(p.LegalName, " ")[0])) {
			chosen = p
			break
		}
	}
	amt := decimal.NewFromInt(50000)
	if m := amtRe.FindStringSubmatch(prompt); len(m) == 2 {
		if parsed, err := decimal.NewFromString(strings.ReplaceAll(m[1], ",", "")); err == nil && parsed.IsPositive() {
			amt = parsed
		}
	}
	kind := "TAX_INVOICE"
	gstRate := decimal.NewFromInt(18)
	fx := decimal.NewFromInt(1)
	if chosen.IsForeign || strings.Contains(prompt, "$") || strings.Contains(lower, "usd") {
		kind = "EXPORT_LUT"
		gstRate = decimal.Zero
		fx = decimal.NewFromInt(85)
	}
	req := invoicing.CreateInvoiceInput{
		InvoiceKind: kind,
		PartyID:     chosen.ID,
		InvoiceDate: time.Now().UTC(),
		Currency:    chosen.Currency,
		FxRate:      fx,
		Lines: []invoicing.InvoiceLineInput{{
			Description:      "Software services (proposed by Copilot)",
			HSNSACCode:       "998314",
			Quantity:         decimal.NewFromInt(1),
			UnitPriceForeign: amt,
			GSTRate:          gstRate,
		}},
	}
	payloadRaw, _ := json.Marshal(req)
	previewRaw, _ := json.Marshal([]map[string]string{
		{"side": "DEBIT", "account": "Accounts Receivable (" + chosen.LegalName + ")", "amount_inr": amt.Mul(fx).StringFixed(2)},
		{"side": "CREDIT", "account": "Service Revenue", "amount_inr": amt.Mul(fx).StringFixed(2)},
	})
	var out DraftAction
	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO agent_draft_actions (
				tenant_id, agent_name, action_type, title, rationale, confidence,
				payload_json, debit_credit_preview, validation_errors, status
			) VALUES (
				$1, 'command_copilot', 'CREATE_INVOICE', $2, $3, 'MEDIUM',
				$4, $5, '[]'::jsonb, 'PENDING_APPROVAL'
			)
			RETURNING id, tenant_id, agent_name, action_type, title, rationale, confidence::text,
			          payload_json, debit_credit_preview, validation_errors, document_id, status::text, created_at
		`,
			tenantID,
			fmt.Sprintf("Create %s for %s (%s %s)", kind, chosen.LegalName, chosen.Currency, amt.StringFixed(2)),
			"Staged from your natural-language command. Approve to assign a gap-free invoice number and post to the ledger.",
			payloadRaw, previewRaw,
		).Scan(
			&out.ID, &out.TenantID, &out.AgentName, &out.ActionType, &out.Title, &out.Rationale,
			&out.Confidence, &out.PayloadJSON, &out.DebitCreditPreview, &out.ValidationErrors,
			&out.DocumentID, &out.Status, &out.CreatedAt,
		)
	})
	return out, err
}

func (s *Service) findOrCreateVendor(ctx context.Context, tenantID, actorID uuid.UUID, actorRole string, p ExtractedBillPayload) (uuid.UUID, error) {
	parties, err := s.ledger.ListParties(ctx, tenantID)
	if err == nil {
		for _, existing := range parties {
			if p.VendorGSTIN != "" && strings.EqualFold(existing.Gstin.String, p.VendorGSTIN) {
				return existing.ID, nil
			}
			if p.VendorName != "" && strings.EqualFold(existing.LegalName, p.VendorName) {
				return existing.ID, nil
			}
		}
	}
	created, err := s.ledger.CreateParty(ctx, ledger.CreatePartyInput{
		TenantID: tenantID, ActorID: actorID, ActorRole: actorRole,
		PartyType: "VENDOR", LegalName: defaultStr(p.VendorName, "Extracted Vendor"),
		CountryCode: map[bool]string{true: "US", false: "IN"}[p.IsRCM],
		IsForeign: p.IsRCM, Currency: defaultStr(p.Currency, "INR"),
		GSTIN: p.VendorGSTIN, PaymentTermsDays: 30,
	})
	if err != nil {
		return uuid.Nil, err
	}
	return created.ID, nil
}

func buildDeterministicReply(
	q string,
	stmt reports.FinancialStatements,
	g3b compliance.GSTR3BSummary,
	tds []payroll.TDSSectionSummary,
	insights []HabitInsight,
	draft *DraftAction,
) string {
	lower := strings.ToLower(q)
	if draft != nil {
		return fmt.Sprintf("I prepared a draft action: **%s**. Please review and approve it in the Approval Inbox below before it posts to the immutable ledger.", draft.Title)
	}
	if strings.Contains(lower, "gst") || strings.Contains(lower, "2b") || strings.Contains(lower, "3b") {
		return g3b.FounderExplanation + fmt.Sprintf(" Unmatched ITC at risk in GSTR-2B: ₹%s (%d bills).", g3b.ITCAtRiskINR.StringFixed(2), g3b.MissingIn2BCount)
	}
	if strings.Contains(lower, "tds") {
		total := decimal.Zero
		for _, t := range tds {
			total = total.Add(t.PayableINR)
		}
		return fmt.Sprintf("Total TDS currently payable across all sections for FY %s is ₹%s (due by the 7th of next month via ITNS 281).", stmt.FinancialYear, total.StringFixed(2))
	}
	if strings.Contains(lower, "habit") || strings.Contains(lower, "action") || strings.Contains(lower, "improve") || strings.Contains(lower, "advice") {
		if len(insights) == 0 {
			return "Your books look healthy—no overdue MSME bills, missing GSTR-2B credits, or unflagged RCM SaaS bills were detected."
		}
		return fmt.Sprintf("Top recommended action (%s): %s — %s", insights[0].Severity, insights[0].Title, insights[0].RecommendedAction)
	}
	return fmt.Sprintf(
		"%s Net profit margin is %s%%, monthly average spend is ₹%s, and runway is %s. %s",
		stmt.FounderPlainSummary, stmt.NetMarginPct.StringFixed(2), stmt.MonthlyAvgExpenseINR.StringFixed(2),
		stmt.EstimatedRunwayMonths, g3b.FounderExplanation,
	)
}

func deterministicParseBillText(text, fileName string) ExtractedBillPayload {
	out := ExtractedBillPayload{
		Currency: "INR", GSTRate: decimal.NewFromInt(18), SuggestedTDS: "NONE",
		BillDate: time.Now().UTC().Format("2006-01-02"), Description: "Extracted from " + fileName,
	}
	if g := gstinFindRe.FindString(strings.ToUpper(text)); g != "" {
		out.VendorGSTIN = g
	}
	if m := invNoRe.FindStringSubmatch(text); len(m) == 2 {
		out.SupplierInvoiceNo = strings.TrimSpace(m[1])
	}
	if m := amtRe.FindStringSubmatch(text); len(m) == 2 {
		if tot, err := decimal.NewFromString(strings.ReplaceAll(m[1], ",", "")); err == nil && tot.IsPositive() {
			out.TotalAmount = tot.Round(2)
			out.TaxableAmount = tot.Div(decimal.RequireFromString("1.18")).Round(2)
			out.GSTAmount = out.TotalAmount.Sub(out.TaxableAmount)
		}
	}
	lower := strings.ToLower(text)
	if strings.Contains(lower, "aws") || strings.Contains(lower, "openai") || strings.Contains(lower, "vercel") {
		out.IsRCM = true
		out.Currency = "USD"
		out.VendorName = "Foreign Cloud / AI Vendor"
	}
	return out
}

// sanitizeUntrusted strips control characters to mitigate prompt injection from PDFs/CSVs (`GEMINI.md` Rule 9).
func sanitizeUntrusted(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if len(out) > 4000 {
		return out[:4000]
	}
	return out
}

func defaultStr(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return strings.TrimSpace(s)
}

func truncateStr(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
