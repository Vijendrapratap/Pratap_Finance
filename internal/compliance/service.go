package compliance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
)

// GSPProvider abstracts live Goods and Services Tax Suvidha Provider APIs (ClearTax, Sandbox.co.in, Masters India).
type GSPProvider interface {
	Name() string
	SubmitGSTR1(ctx context.Context, gstin, period string, payload json.RawMessage) (arn string, err error)
	SubmitGSTR3B(ctx context.Context, gstin, period string, payload json.RawMessage) (arn string, err error)
	GenerateIRN(ctx context.Context, gstin, invoiceNo string, totalINR decimal.Decimal) (irn, ackNo string, err error)
}

// SandboxGSPProvider simulates GSTN IRP/GSP submissions deterministically for local dev and pre-flight validation.
type SandboxGSPProvider struct{}

func (SandboxGSPProvider) Name() string { return "SANDBOX_GSP" }

func (SandboxGSPProvider) SubmitGSTR1(_ context.Context, gstin, period string, _ json.RawMessage) (string, error) {
	sum := sha256.Sum256([]byte("GSTR1|" + gstin + "|" + period))
	return "AA" + period[:4] + strings.ToUpper(hex.EncodeToString(sum[:5])), nil
}

func (SandboxGSPProvider) SubmitGSTR3B(_ context.Context, gstin, period string, _ json.RawMessage) (string, error) {
	sum := sha256.Sum256([]byte("GSTR3B|" + gstin + "|" + period))
	return "AB" + period[:4] + strings.ToUpper(hex.EncodeToString(sum[:5])), nil
}

func (SandboxGSPProvider) GenerateIRN(_ context.Context, gstin, invoiceNo string, totalINR decimal.Decimal) (string, string, error) {
	sum := sha256.Sum256([]byte("IRN|" + gstin + "|" + invoiceNo + "|" + totalINR.StringFixed(2)))
	return hex.EncodeToString(sum[:]), "1126" + strings.ToUpper(hex.EncodeToString(sum[:5])), nil
}

// GSTR1Summary holds portal-mirror GSTR-1 sections and GSTN-ready JSON.
type GSTR1Summary struct {
	ReturnPeriod    string          `json:"return_period"`
	TotalInvoices   int             `json:"total_invoices"`
	B2BCount        int             `json:"b2b_count"`
	ExportCount     int             `json:"export_count"`
	B2CSCount       int             `json:"b2cs_count"`
	CDNRCount       int             `json:"cdnr_count"`
	TaxableValueINR decimal.Decimal `json:"taxable_value_inr"`
	CGSTINR         decimal.Decimal `json:"cgst_inr"`
	SGSTINR         decimal.Decimal `json:"sgst_inr"`
	IGSTINR         decimal.Decimal `json:"igst_inr"`
	ExportZeroINR   decimal.Decimal `json:"export_zero_inr"`
	Warnings        []string        `json:"warnings"`
	PortalJSON      json.RawMessage `json:"portal_json"`
}

// GSTR2BEntryInput represents one supplier invoice row from GSTR-2B JSON.
type GSTR2BEntryInput struct {
	SupplierGSTIN string          `json:"supplier_gstin"`
	SupplierName  string          `json:"supplier_name"`
	InvoiceNumber string          `json:"invoice_number"`
	InvoiceDate   string          `json:"invoice_date"`
	TaxableINR    decimal.Decimal `json:"taxable_inr"`
	CGSTINR       decimal.Decimal `json:"cgst_inr"`
	SGSTINR       decimal.Decimal `json:"sgst_inr"`
	IGSTINR       decimal.Decimal `json:"igst_inr"`
	ITCAvailable  bool            `json:"itc_available"`
}

// GSTR2BReconcileRow shows the reconciliation status of one GSTR-2B or Books entry.
type GSTR2BReconcileRow struct {
	Source        string          `json:"source"` // 2B or BOOKS
	SupplierGSTIN string          `json:"supplier_gstin"`
	SupplierName  string          `json:"supplier_name"`
	InvoiceNumber string          `json:"invoice_number"`
	TaxableINR    decimal.Decimal `json:"taxable_inr"`
	TotalGSTINR   decimal.Decimal `json:"total_gst_inr"`
	MatchStatus   string          `json:"match_status"`
	MatchedBillID *uuid.UUID      `json:"matched_bill_id,omitempty"`
}

// GSTR3BSummary holds monthly GST liability, RCM, ITC offset optimization, and PMT-06 net cash payable.
type GSTR3BSummary struct {
	ReturnPeriod       string          `json:"return_period"`
	OutwardTaxableINR  decimal.Decimal `json:"outward_taxable_inr"`
	ExportZeroRatedINR decimal.Decimal `json:"export_zero_rated_inr"`
	OutputCGSTINR      decimal.Decimal `json:"output_cgst_inr"`
	OutputSGSTINR      decimal.Decimal `json:"output_sgst_inr"`
	OutputIGSTINR      decimal.Decimal `json:"output_igst_inr"`
	RCMIGSTINR         decimal.Decimal `json:"rcm_igst_inr"`
	EligibleITCCGSTINR decimal.Decimal `json:"eligible_itc_cgst_inr"`
	EligibleITCSGSTINR decimal.Decimal `json:"eligible_itc_sgst_inr"`
	EligibleITCIGSTINR decimal.Decimal `json:"eligible_itc_igst_inr"`
	CashCGSTPayableINR decimal.Decimal `json:"cash_cgst_payable_inr"`
	CashSGSTPayableINR decimal.Decimal `json:"cash_sgst_payable_inr"`
	CashIGSTPayableINR decimal.Decimal `json:"cash_igst_payable_inr"`
	TotalCashChallan   decimal.Decimal `json:"total_cash_challan_inr"`
	ITCCarryForwardINR decimal.Decimal `json:"itc_carry_forward_inr"`
	MissingIn2BCount   int             `json:"missing_in_2b_count"`
	ITCAtRiskINR       decimal.Decimal `json:"itc_at_risk_inr"`
	PeriodStatus       string          `json:"period_status"`
	GSTR1ARN           string          `json:"gstr1_arn,omitempty"`
	GSTR3BARN          string          `json:"gstr3b_arn,omitempty"`
	FounderExplanation string          `json:"founder_explanation"`
}

// Service manages GSTR-1, GSTR-2B reconciliation, GSTR-3B offset computation, and GSP filing.
type Service struct {
	pool *pgxpool.Pool
	gsp  GSPProvider
}

// NewService constructs a GST compliance Service.
func NewService(pool *pgxpool.Pool, gsp GSPProvider) *Service {
	if gsp == nil {
		gsp = SandboxGSPProvider{}
	}
	return &Service{pool: pool, gsp: gsp}
}

// PrepareGSTR1 compiles outward supplies for returnPeriod (MMYYYY) into GSTN JSON and summary.
func (s *Service) PrepareGSTR1(ctx context.Context, tenantID uuid.UUID, returnPeriod string) (GSTR1Summary, error) {
	start, end, fy, err := parseReturnPeriod(returnPeriod)
	if err != nil {
		return GSTR1Summary{}, err
	}
	out := GSTR1Summary{ReturnPeriod: returnPeriod, Warnings: make([]string, 0)}

	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		var tenantGSTIN string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(gstin, '') FROM tenants WHERE id = $1`, tenantID).Scan(&tenantGSTIN); err != nil {
			return err
		}

		rows, err := tx.Query(ctx, `
			SELECT i.invoice_number, i.invoice_kind::text, i.supply_type::text, i.invoice_date::text,
			       COALESCE(i.place_of_supply_state, ''), COALESCE(p.gstin, ''), p.legal_name,
			       i.subtotal_inr, i.cgst_inr, i.sgst_inr, i.igst_inr, i.total_inr
			FROM invoices i
			JOIN parties p ON p.id = i.party_id
			WHERE i.tenant_id = $1
			  AND i.status = 'POSTED'
			  AND i.invoice_date BETWEEN $2 AND $3
			ORDER BY i.invoice_date ASC, i.invoice_number ASC
		`, tenantID, start, end)
		if err != nil {
			return err
		}
		defer rows.Close()

		type portalDoc map[string]any
		b2b := make([]portalDoc, 0)
		exp := make([]portalDoc, 0)
		b2cs := make([]portalDoc, 0)
		cdnr := make([]portalDoc, 0)

		for rows.Next() {
			var invNo, kind, supply, invDate, pos, ctin, partyName string
			var taxable, cgst, sgst, igst, total decimal.Decimal
			if err := rows.Scan(&invNo, &kind, &supply, &invDate, &pos, &ctin, &partyName, &taxable, &cgst, &sgst, &igst, &total); err != nil {
				return err
			}
			out.TotalInvoices++
			out.TaxableValueINR = out.TaxableValueINR.Add(taxable)
			out.CGSTINR = out.CGSTINR.Add(cgst)
			out.SGSTINR = out.SGSTINR.Add(sgst)
			out.IGSTINR = out.IGSTINR.Add(igst)

			doc := portalDoc{
				"inum": invNo, "idt": invDate, "val": total.StringFixed(2),
				"txval": taxable.StringFixed(2), "pos": pos,
				"camt": cgst.StringFixed(2), "samt": sgst.StringFixed(2), "iamt": igst.StringFixed(2),
			}
			switch {
			case kind == "CREDIT_NOTE" || kind == "DEBIT_NOTE":
				out.CDNRCount++
				cdnr = append(cdnr, doc)
			case supply == "EXPORT_LUT" || supply == "EXPORT_WITH_TAX":
				out.ExportCount++
				if supply == "EXPORT_LUT" {
					out.ExportZeroINR = out.ExportZeroINR.Add(taxable)
				}
				doc["exp_typ"] = map[bool]string{true: "WOPAY", false: "WPAY"}[supply == "EXPORT_LUT"]
				exp = append(exp, doc)
			case ctin != "":
				out.B2BCount++
				doc["ctin"] = ctin
				b2b = append(b2b, doc)
			default:
				out.B2CSCount++
				b2cs = append(b2cs, doc)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}

		if tenantGSTIN == "" {
			out.Warnings = append(out.Warnings, "Company GSTIN is not configured on tenant profile.")
		}

		portalMap := map[string]any{
			"gstin": tenantGSTIN,
			"fp":    returnPeriod,
			"fy":    fy,
			"b2b":   b2b,
			"exp":   exp,
			"b2cs":  b2cs,
			"cdnr":  cdnr,
		}
		rawJSON, _ := json.Marshal(portalMap)
		out.PortalJSON = rawJSON
		return nil
	})
	return out, err
}

// IngestAndReconcileGSTR2B saves imported GSTR-2B supplier rows and reconciles them against posted vendor bills.
func (s *Service) IngestAndReconcileGSTR2B(ctx context.Context, tenantID, actorID uuid.UUID, actorRole, returnPeriod string, entries []GSTR2BEntryInput) ([]GSTR2BReconcileRow, error) {
	start, end, _, err := parseReturnPeriod(returnPeriod)
	if err != nil {
		return nil, err
	}

	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		for _, e := range entries {
			invDate, parseErr := time.Parse("2006-01-02", strings.TrimSpace(e.InvoiceDate))
			if parseErr != nil {
				invDate = start
			}
			_, err := tx.Exec(ctx, `
				INSERT INTO gstr2b_entries (
					tenant_id, return_period, supplier_gstin, supplier_name,
					invoice_number, invoice_date, taxable_inr, cgst_inr, sgst_inr, igst_inr,
					itc_available, match_status
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, 'MISSING_IN_BOOKS')
				ON CONFLICT (tenant_id, return_period, supplier_gstin, invoice_number)
				DO UPDATE SET
					taxable_inr = EXCLUDED.taxable_inr,
					cgst_inr = EXCLUDED.cgst_inr,
					sgst_inr = EXCLUDED.sgst_inr,
					igst_inr = EXCLUDED.igst_inr,
					itc_available = EXCLUDED.itc_available,
					updated_at = now()
			`,
				tenantID, returnPeriod, strings.ToUpper(strings.TrimSpace(e.SupplierGSTIN)),
				strings.TrimSpace(e.SupplierName), strings.TrimSpace(e.InvoiceNumber),
				invDate, e.TaxableINR, e.CGSTINR, e.SGSTINR, e.IGSTINR, e.ITCAvailable,
			)
			if err != nil {
				return err
			}
		}

		// Deterministic matcher against posted bills in this period
		_, err := tx.Exec(ctx, `
			UPDATE gstr2b_entries g
			SET
				matched_bill_id = b.id,
				match_status = CASE
					WHEN ABS((g.cgst_inr + g.sgst_inr + g.igst_inr) - (b.cgst_inr + b.sgst_inr + b.igst_inr)) <= 1.00
						THEN 'MATCHED'::gstr2b_match_status_enum
					ELSE 'VALUE_MISMATCH'::gstr2b_match_status_enum
				END,
				updated_at = now()
			FROM bills b
			JOIN parties p ON p.id = b.party_id
			WHERE g.tenant_id = $1
			  AND g.return_period = $2
			  AND b.tenant_id = g.tenant_id
			  AND b.status = 'POSTED'
			  AND b.bill_date BETWEEN $3 AND $4
			  AND UPPER(COALESCE(p.gstin, '')) = UPPER(g.supplier_gstin)
			  AND LOWER(TRIM(b.supplier_invoice_no)) = LOWER(TRIM(g.invoice_number))
		`, tenantID, returnPeriod, start, end)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.ListGSTR2BReconciliation(ctx, tenantID, returnPeriod)
}

// ListGSTR2BReconciliation returns both GSTR-2B rows and domestic ITC bills missing in GSTR-2B.
func (s *Service) ListGSTR2BReconciliation(ctx context.Context, tenantID uuid.UUID, returnPeriod string) ([]GSTR2BReconcileRow, error) {
	start, end, _, err := parseReturnPeriod(returnPeriod)
	if err != nil {
		return nil, err
	}
	out := make([]GSTR2BReconcileRow, 0)
	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT supplier_gstin, supplier_name, invoice_number, taxable_inr,
			       (cgst_inr + sgst_inr + igst_inr)::numeric(19,4), match_status::text, matched_bill_id
			FROM gstr2b_entries
			WHERE tenant_id = $1 AND return_period = $2
			ORDER BY invoice_date ASC
		`, tenantID, returnPeriod)
		if err != nil {
			return err
		}
		for rows.Next() {
			var r GSTR2BReconcileRow
			r.Source = "2B"
			if err := rows.Scan(&r.SupplierGSTIN, &r.SupplierName, &r.InvoiceNumber, &r.TaxableINR, &r.TotalGSTINR, &r.MatchStatus, &r.MatchedBillID); err != nil {
				rows.Close()
				return err
			}
			out = append(out, r)
		}
		rows.Close()

		// Also surface domestic ITC bills not present in GSTR-2B (vendor non-compliance / ITC at risk!)
		bRows, err := tx.Query(ctx, `
			SELECT b.id, COALESCE(p.gstin, ''), p.legal_name, b.supplier_invoice_no, b.subtotal_inr,
			       (b.cgst_inr + b.sgst_inr + b.igst_inr)::numeric(19,4)
			FROM bills b
			JOIN parties p ON p.id = b.party_id
			WHERE b.tenant_id = $1
			  AND b.status = 'POSTED'
			  AND b.itc_eligible = TRUE
			  AND b.is_rcm = FALSE
			  AND b.bill_date BETWEEN $2 AND $3
			  AND (b.cgst_inr + b.sgst_inr + b.igst_inr) > 0
			  AND NOT EXISTS (
				SELECT 1 FROM gstr2b_entries g
				WHERE g.tenant_id = b.tenant_id AND g.return_period = $4 AND g.matched_bill_id = b.id
			  )
		`, tenantID, start, end, returnPeriod)
		if err != nil {
			return err
		}
		defer bRows.Close()
		for bRows.Next() {
			var r GSTR2BReconcileRow
			var bid uuid.UUID
			r.Source = "BOOKS"
			r.MatchStatus = "MISSING_IN_2B"
			if err := bRows.Scan(&bid, &r.SupplierGSTIN, &r.SupplierName, &r.InvoiceNumber, &r.TaxableINR, &r.TotalGSTINR); err != nil {
				return err
			}
			r.MatchedBillID = &bid
			out = append(out, r)
		}
		return bRows.Err()
	})
	return out, err
}

// PrepareGSTR3B computes GSTR-3B outward tax, RCM liability, ITC offset rules, and cash challan due.
func (s *Service) PrepareGSTR3B(ctx context.Context, tenantID uuid.UUID, returnPeriod string) (GSTR3BSummary, error) {
	start, end, _, err := parseReturnPeriod(returnPeriod)
	if err != nil {
		return GSTR3BSummary{}, err
	}
	out := GSTR3BSummary{ReturnPeriod: returnPeriod, PeriodStatus: "OPEN"}

	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			SELECT
				COALESCE(SUM(CASE WHEN supply_type <> 'EXPORT_LUT' THEN subtotal_inr ELSE 0 END), 0)::numeric(19,4),
				COALESCE(SUM(CASE WHEN supply_type = 'EXPORT_LUT' THEN subtotal_inr ELSE 0 END), 0)::numeric(19,4),
				COALESCE(SUM(cgst_inr), 0)::numeric(19,4),
				COALESCE(SUM(sgst_inr), 0)::numeric(19,4),
				COALESCE(SUM(igst_inr), 0)::numeric(19,4)
			FROM invoices
			WHERE tenant_id = $1 AND status = 'POSTED' AND invoice_date BETWEEN $2 AND $3
		`, tenantID, start, end).Scan(
			&out.OutwardTaxableINR, &out.ExportZeroRatedINR,
			&out.OutputCGSTINR, &out.OutputSGSTINR, &out.OutputIGSTINR,
		); err != nil {
			return err
		}

		if err := tx.QueryRow(ctx, `
			SELECT
				COALESCE(SUM(CASE WHEN is_rcm THEN rcm_igst_inr ELSE 0 END), 0)::numeric(19,4),
				COALESCE(SUM(CASE WHEN itc_eligible THEN cgst_inr ELSE 0 END), 0)::numeric(19,4),
				COALESCE(SUM(CASE WHEN itc_eligible THEN sgst_inr ELSE 0 END), 0)::numeric(19,4),
				COALESCE(SUM(CASE WHEN itc_eligible THEN igst_inr + (CASE WHEN is_rcm THEN rcm_igst_inr ELSE 0 END) ELSE 0 END), 0)::numeric(19,4)
			FROM bills
			WHERE tenant_id = $1 AND status = 'POSTED' AND bill_date BETWEEN $2 AND $3
		`, tenantID, start, end).Scan(
			&out.RCMIGSTINR, &out.EligibleITCCGSTINR, &out.EligibleITCSGSTINR, &out.EligibleITCIGSTINR,
		); err != nil {
			return err
		}

		// Compute ITC offset according to GST Sec 49(5) / Rule 88A:
		// 1. IGST ITC pays IGST Output first, remainder pays CGST then SGST.
		remIGSTOut := out.OutputIGSTINR
		remCGSTOut := out.OutputCGSTINR
		remSGSTOut := out.OutputSGSTINR
		remIGSTITC := out.EligibleITCIGSTINR

		used := decimal.Min(remIGSTOut, remIGSTITC)
		remIGSTOut = remIGSTOut.Sub(used)
		remIGSTITC = remIGSTITC.Sub(used)

		usedCGST := decimal.Min(remCGSTOut, remIGSTITC)
		remCGSTOut = remCGSTOut.Sub(usedCGST)
		remIGSTITC = remIGSTITC.Sub(usedCGST)

		usedSGST := decimal.Min(remSGSTOut, remIGSTITC)
		remSGSTOut = remSGSTOut.Sub(usedSGST)
		remIGSTITC = remIGSTITC.Sub(usedSGST)

		// 2. CGST ITC pays CGST then IGST (never SGST).
		remCGSTITC := out.EligibleITCCGSTINR
		uC := decimal.Min(remCGSTOut, remCGSTITC)
		remCGSTOut = remCGSTOut.Sub(uC)
		remCGSTITC = remCGSTITC.Sub(uC)
		uCI := decimal.Min(remIGSTOut, remCGSTITC)
		remIGSTOut = remIGSTOut.Sub(uCI)
		remCGSTITC = remCGSTITC.Sub(uCI)

		// 3. SGST ITC pays SGST then IGST (never CGST).
		remSGSTITC := out.EligibleITCSGSTINR
		uS := decimal.Min(remSGSTOut, remSGSTITC)
		remSGSTOut = remSGSTOut.Sub(uS)
		remSGSTITC = remSGSTITC.Sub(uS)
		uSI := decimal.Min(remIGSTOut, remSGSTITC)
		remIGSTOut = remIGSTOut.Sub(uSI)
		remSGSTITC = remSGSTITC.Sub(uSI)

		// 4. RCM IGST must be paid in cash (Sec 49(4))
		out.CashCGSTPayableINR = remCGSTOut.Round(2)
		out.CashSGSTPayableINR = remSGSTOut.Round(2)
		out.CashIGSTPayableINR = remIGSTOut.Add(out.RCMIGSTINR).Round(2)
		out.TotalCashChallan = out.CashCGSTPayableINR.Add(out.CashSGSTPayableINR).Add(out.CashIGSTPayableINR)
		out.ITCCarryForwardINR = remIGSTITC.Add(remCGSTITC).Add(remSGSTITC).Round(2)

		var g1arn, g3barn, pStatus string
		err = tx.QueryRow(ctx, `
			SELECT status::text, COALESCE(gstr1_arn, ''), COALESCE(gstr3b_arn, '')
			FROM gst_periods WHERE tenant_id = $1 AND return_period = $2
		`, tenantID, returnPeriod).Scan(&pStatus, &g1arn, &g3barn)
		if err == nil {
			out.PeriodStatus = pStatus
			out.GSTR1ARN = g1arn
			out.GSTR3BARN = g3barn
		}

		// Count bills with ITC not matched in 2B
		_ = tx.QueryRow(ctx, `
			SELECT COUNT(*), COALESCE(SUM(b.cgst_inr + b.sgst_inr + b.igst_inr), 0)::numeric(19,4)
			FROM bills b
			WHERE b.tenant_id = $1 AND b.status = 'POSTED' AND b.itc_eligible = TRUE AND b.is_rcm = FALSE
			  AND b.bill_date BETWEEN $2 AND $3
			  AND (b.cgst_inr + b.sgst_inr + b.igst_inr) > 0
			  AND NOT EXISTS (
				SELECT 1 FROM gstr2b_entries g WHERE g.tenant_id = b.tenant_id AND g.return_period = $4 AND g.matched_bill_id = b.id
			  )
		`, tenantID, start, end, returnPeriod).Scan(&out.MissingIn2BCount, &out.ITCAtRiskINR)

		out.FounderExplanation = fmt.Sprintf(
			"For period %s: Output GST is ₹%s plus ₹%s RCM on foreign SaaS. After claiming ₹%s of Input Tax Credit, net cash payable via PMT-06 challan is ₹%s.",
			returnPeriod,
			out.OutputCGSTINR.Add(out.OutputSGSTINR).Add(out.OutputIGSTINR).StringFixed(2),
			out.RCMIGSTINR.StringFixed(2),
			out.EligibleITCCGSTINR.Add(out.EligibleITCSGSTINR).Add(out.EligibleITCIGSTINR).StringFixed(2),
			out.TotalCashChallan.StringFixed(2),
		)
		return nil
	})
	return out, err
}

// FileGSTReturn submits GSTR-1 or GSTR-3B via the configured GSPProvider after human sign-off and records the ARN.
func (s *Service) FileGSTReturn(ctx context.Context, tenantID, actorID uuid.UUID, actorRole, returnPeriod, returnType string) (GSTR3BSummary, error) {
	rt := strings.ToUpper(strings.TrimSpace(returnType))
	if rt != "GSTR1" && rt != "GSTR3B" {
		return GSTR3BSummary{}, errors.New("return_type must be GSTR1 or GSTR3B")
	}

	g1, err := s.PrepareGSTR1(ctx, tenantID, returnPeriod)
	if err != nil {
		return GSTR3BSummary{}, err
	}
	g3b, err := s.PrepareGSTR3B(ctx, tenantID, returnPeriod)
	if err != nil {
		return GSTR3BSummary{}, err
	}

	var gstin string
	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT COALESCE(gstin, '') FROM tenants WHERE id = $1`, tenantID).Scan(&gstin)
	})
	if err != nil {
		return GSTR3BSummary{}, err
	}
	if gstin == "" {
		gstin = "27AABCS0000A1Z5" // Sandbox default if tenant hasn't set GSTIN yet
	}

	_, _, fy, _ := parseReturnPeriod(returnPeriod)
	g3bJSON, _ := json.Marshal(g3b)

	var arn string
	if rt == "GSTR1" {
		arn, err = s.gsp.SubmitGSTR1(ctx, gstin, returnPeriod, g1.PortalJSON)
	} else {
		arn, err = s.gsp.SubmitGSTR3B(ctx, gstin, returnPeriod, g3bJSON)
	}
	if err != nil {
		return GSTR3BSummary{}, fmt.Errorf("GSP %s submission failed: %w", rt, err)
	}

	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		if rt == "GSTR1" {
			_, err := tx.Exec(ctx, `
				INSERT INTO gst_periods (tenant_id, return_period, financial_year, gstin, status, gstr1_arn, gstr1_filed_at, gstr1_json)
				VALUES ($1, $2, $3, $4, 'RECONCILED', $5, now(), $6)
				ON CONFLICT (tenant_id, return_period)
				DO UPDATE SET gstr1_arn = EXCLUDED.gstr1_arn, gstr1_filed_at = now(), gstr1_json = EXCLUDED.gstr1_json, updated_at = now()
			`, tenantID, returnPeriod, fy, gstin, arn, g1.PortalJSON)
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO gst_periods (tenant_id, return_period, financial_year, gstin, status, gstr3b_arn, gstr3b_filed_at, gstr3b_json)
			VALUES ($1, $2, $3, $4, 'FILED', $5, now(), $6)
			ON CONFLICT (tenant_id, return_period)
			DO UPDATE SET status = 'FILED', gstr3b_arn = EXCLUDED.gstr3b_arn, gstr3b_filed_at = now(), gstr3b_json = EXCLUDED.gstr3b_json, updated_at = now()
		`, tenantID, returnPeriod, fy, gstin, arn, g3bJSON)
		return err
	})
	if err != nil {
		return GSTR3BSummary{}, err
	}
	return s.PrepareGSTR3B(ctx, tenantID, returnPeriod)
}

func parseReturnPeriod(rp string) (time.Time, time.Time, string, error) {
	rp = strings.TrimSpace(rp)
	if len(rp) != 6 {
		return time.Time{}, time.Time{}, "", errors.New("return_period must be MMYYYY (e.g. 112026)")
	}
	var m, y int
	if _, err := fmt.Sscanf(rp, "%02d%04d", &m, &y); err != nil || m < 1 || m > 12 {
		return time.Time{}, time.Time{}, "", fmt.Errorf("invalid return_period %q", rp)
	}
	start := time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, -1)
	return start, end, platformdb.IndianFY(start), nil
}
