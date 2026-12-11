package expenses

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/vijendrapratap/finos/internal/ledger"
	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
)

// BillLineInput defines one expense line on a vendor bill.
type BillLineInput struct {
	Description      string          `json:"description"`
	HSNSACCode       string          `json:"hsn_sac_code"`
	Quantity         decimal.Decimal `json:"quantity"`
	UnitPriceForeign decimal.Decimal `json:"unit_price_foreign"`
	GSTRate          decimal.Decimal `json:"gst_rate"`
	ExpenseAccountID uuid.UUID       `json:"expense_account_id"`
}

// CreateBillInput defines a vendor bill or expense invoice creation request.
type CreateBillInput struct {
	TenantID          uuid.UUID       `json:"-"`
	ActorID           uuid.UUID       `json:"-"`
	ActorRole         string          `json:"-"`
	SupplierInvoiceNo string          `json:"supplier_invoice_no"`
	PartyID           uuid.UUID       `json:"party_id"`
	BillDate          time.Time       `json:"bill_date"`
	DueDate           *time.Time      `json:"due_date,omitempty"`
	SupplyType        string          `json:"supply_type,omitempty"`
	Currency          string          `json:"currency,omitempty"`
	FxRate            decimal.Decimal `json:"fx_rate,omitempty"`
	IsRCM             bool            `json:"is_rcm"`
	TDSSection        string          `json:"tds_section,omitempty"`
	TDSRate           decimal.Decimal `json:"tds_rate,omitempty"`
	ITCEligible       *bool           `json:"itc_eligible,omitempty"`
	DocumentID        *uuid.UUID      `json:"document_id,omitempty"`
	Notes             string          `json:"notes,omitempty"`
	PostImmediately   bool            `json:"post_immediately"`
	Lines             []BillLineInput `json:"lines"`
}

// BillLine represents a persisted vendor bill line.
type BillLine struct {
	ID               uuid.UUID       `json:"id"`
	LineNo           int             `json:"line_no"`
	Description      string          `json:"description"`
	HSNSACCode       string          `json:"hsn_sac_code"`
	Quantity         decimal.Decimal `json:"quantity"`
	UnitPriceForeign decimal.Decimal `json:"unit_price_foreign"`
	TaxableINR       decimal.Decimal `json:"taxable_inr"`
	GSTRate          decimal.Decimal `json:"gst_rate"`
	CGSTINR          decimal.Decimal `json:"cgst_inr"`
	SGSTINR          decimal.Decimal `json:"sgst_inr"`
	IGSTINR          decimal.Decimal `json:"igst_inr"`
	LineTotalINR     decimal.Decimal `json:"line_total_inr"`
	ExpenseAccountID uuid.UUID       `json:"expense_account_id"`
}

// Bill represents a vendor bill / expense invoice header.
type Bill struct {
	ID                uuid.UUID       `json:"id"`
	TenantID          uuid.UUID       `json:"tenant_id"`
	BillNumber        string          `json:"bill_number"`
	SupplierInvoiceNo string          `json:"supplier_invoice_no"`
	PartyID           uuid.UUID       `json:"party_id"`
	PartyName         string          `json:"party_name"`
	PartyIsMSME       bool            `json:"party_is_msme"`
	BillDate          string          `json:"bill_date"`
	DueDate           string          `json:"due_date"`
	FinancialYear     string          `json:"financial_year"`
	SupplyType        string          `json:"supply_type"`
	Currency          string          `json:"currency"`
	FxRate            decimal.Decimal `json:"fx_rate"`
	IsRCM             bool            `json:"is_rcm"`
	TDSSection        string          `json:"tds_section"`
	TDSRate           decimal.Decimal `json:"tds_rate"`
	TDSAmountINR      decimal.Decimal `json:"tds_amount_inr"`
	SubtotalINR       decimal.Decimal `json:"subtotal_inr"`
	CGSTINR           decimal.Decimal `json:"cgst_inr"`
	SGSTINR           decimal.Decimal `json:"sgst_inr"`
	IGSTINR           decimal.Decimal `json:"igst_inr"`
	RCMIGSTINR        decimal.Decimal `json:"rcm_igst_inr"`
	TotalINR          decimal.Decimal `json:"total_inr"`
	NetPayableINR     decimal.Decimal `json:"net_payable_inr"`
	AmountPaidINR     decimal.Decimal `json:"amount_paid_inr"`
	Status            string          `json:"status"`
	PaymentStatus     string          `json:"payment_status"`
	ITCEligible       bool            `json:"itc_eligible"`
	Notes             string          `json:"notes"`
	VoucherID         *uuid.UUID      `json:"voucher_id,omitempty"`
	DocumentID        *uuid.UUID      `json:"document_id,omitempty"`
	Lines             []BillLine      `json:"lines,omitempty"`
	CreatedAt         time.Time       `json:"created_at"`
}

// RecordBillPaymentInput records a vendor payout against a posted bill.
type RecordBillPaymentInput struct {
	TenantID      uuid.UUID       `json:"-"`
	ActorID       uuid.UUID       `json:"-"`
	ActorRole     string          `json:"-"`
	BillID        uuid.UUID       `json:"-"`
	PaymentDate   time.Time       `json:"payment_date"`
	BankAccountID uuid.UUID       `json:"bank_account_id"`
	AmountINR     decimal.Decimal `json:"amount_inr"`
	Reference     string          `json:"reference"`
}

// Service manages vendor bills, RCM/TDS calculations, and AP payments backed by the immutable ledger.
type Service struct {
	pool   *pgxpool.Pool
	ledger *ledger.Service
}

// NewService constructs an expenses Service.
func NewService(pool *pgxpool.Pool, ledgerSvc *ledger.Service) *Service {
	return &Service{pool: pool, ledger: ledgerSvc}
}

// CreateBill creates a vendor bill (with optional Vault document link) and optionally posts it.
func (s *Service) CreateBill(ctx context.Context, in CreateBillInput) (Bill, error) {
	if in.TenantID == uuid.Nil {
		return Bill{}, errors.New("tenant_id is required")
	}
	if in.PartyID == uuid.Nil {
		return Bill{}, errors.New("party_id is required")
	}
	if strings.TrimSpace(in.SupplierInvoiceNo) == "" {
		return Bill{}, errors.New("supplier_invoice_no is required")
	}
	if len(in.Lines) == 0 {
		return Bill{}, errors.New("at least one bill line is required")
	}
	if in.BillDate.IsZero() {
		in.BillDate = time.Now().UTC()
	}
	itcEligible := true
	if in.ITCEligible != nil {
		itcEligible = *in.ITCEligible
	}
	fxRate := in.FxRate
	if !fxRate.IsPositive() {
		fxRate = decimal.NewFromInt(1)
	}
	tdsSec := strings.ToUpper(strings.TrimSpace(in.TDSSection))
	if tdsSec == "" {
		tdsSec = "NONE"
	}

	var out Bill
	err := platformdb.WithTenantTx(ctx, s.pool, in.TenantID, in.ActorID, in.ActorRole, func(tx pgx.Tx) error {
		var tenantState string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(state_code, '') FROM tenants WHERE id = $1`, in.TenantID).Scan(&tenantState); err != nil {
			return fmt.Errorf("load tenant: %w", err)
		}
		var partyState, partyCurrency string
		var isForeign, isMSME bool
		var paymentDays, msmeDays int16
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(state_code, ''), currency, is_foreign, is_msme, payment_terms_days, msme_credit_days
			FROM parties WHERE tenant_id = $1 AND id = $2
		`, in.TenantID, in.PartyID).Scan(&partyState, &partyCurrency, &isForeign, &isMSME, &paymentDays, &msmeDays); err != nil {
			return fmt.Errorf("load vendor party: %w", err)
		}

		currency := strings.ToUpper(strings.TrimSpace(in.Currency))
		if currency == "" {
			currency = partyCurrency
		}
		if currency == "" {
			currency = "INR"
		}
		if currency == "INR" {
			fxRate = decimal.NewFromInt(1)
		}

		isRCM := in.IsRCM || isForeign
		supplyType := strings.ToUpper(strings.TrimSpace(in.SupplyType))
		if supplyType == "" {
			if isForeign {
				supplyType = ledger.SupplyInterState
			} else {
				supplyType = ledger.ResolveSupplyType(tenantState, partyState, false, false)
			}
		}

		effectiveDays := int(paymentDays)
		if isMSME && (effectiveDays == 0 || effectiveDays > int(msmeDays)) {
			effectiveDays = int(msmeDays)
		}
		dueDate := in.BillDate.AddDate(0, 0, effectiveDays)
		if in.DueDate != nil && !in.DueDate.IsZero() {
			dueDate = *in.DueDate
		}
		fy := platformdb.IndianFY(in.BillDate)

		billNo, err := ledger.NextDocNumberTx(ctx, tx, in.TenantID, fy, "BILL", "BILL")
		if err != nil {
			return err
		}

		defaultExpCode := "5040"
		if isForeign {
			defaultExpCode = "5010"
		}
		var defaultExpID uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE tenant_id = $1 AND code = $2`, in.TenantID, defaultExpCode).Scan(&defaultExpID); err != nil {
			return fmt.Errorf("default expense account %s not found: %w", defaultExpCode, err)
		}

		subtotalINR := decimal.Zero
		cgstTotal := decimal.Zero
		sgstTotal := decimal.Zero
		igstTotal := decimal.Zero
		rcmIGST := decimal.Zero
		computed := make([]BillLine, 0, len(in.Lines))

		for i, l := range in.Lines {
			if strings.TrimSpace(l.Description) == "" {
				return fmt.Errorf("line %d: description is required", i+1)
			}
			qty := l.Quantity
			if !qty.IsPositive() {
				qty = decimal.NewFromInt(1)
			}
			expID := l.ExpenseAccountID
			if expID == uuid.Nil {
				expID = defaultExpID
			}
			sac := strings.TrimSpace(l.HSNSACCode)
			if sac == "" {
				sac = "998314"
			}

			// When RCM applies on foreign SaaS, supplier invoice has 0 supplier GST;
			// tenant self-assesses 18% RCM IGST on taxable value.
			calcRate := l.GSTRate
			if isRCM && isForeign {
				calcRate = decimal.Zero
			}
			tax, err := ledger.ComputeLineGST(qty, l.UnitPriceForeign, decimal.Zero, fxRate, calcRate, supplyType, false)
			if err != nil {
				return fmt.Errorf("line %d: %w", i+1, err)
			}
			if isRCM {
				rcmRate := l.GSTRate
				if !rcmRate.IsPositive() {
					rcmRate = decimal.NewFromInt(18)
				}
				rcmIGST = rcmIGST.Add(tax.TaxableINR.Mul(rcmRate).Div(decimal.NewFromInt(100)).Round(2))
			}

			subtotalINR = subtotalINR.Add(tax.TaxableINR)
			cgstTotal = cgstTotal.Add(tax.CGSTINR)
			sgstTotal = sgstTotal.Add(tax.SGSTINR)
			igstTotal = igstTotal.Add(tax.IGSTINR)

			computed = append(computed, BillLine{
				ID:               uuid.New(),
				LineNo:           i + 1,
				Description:      strings.TrimSpace(l.Description),
				HSNSACCode:       sac,
				Quantity:         qty,
				UnitPriceForeign: l.UnitPriceForeign,
				TaxableINR:       tax.TaxableINR,
				GSTRate:          l.GSTRate,
				CGSTINR:          tax.CGSTINR,
				SGSTINR:          tax.SGSTINR,
				IGSTINR:          tax.IGSTINR,
				LineTotalINR:     tax.TotalINR,
				ExpenseAccountID: expID,
			})
		}

		tdsAmt := decimal.Zero
		if tdsSec != "NONE" && in.TDSRate.IsPositive() {
			tdsAmt = subtotalINR.Mul(in.TDSRate).Div(decimal.NewFromInt(100)).Round(2)
		}
		totalINR := subtotalINR.Add(cgstTotal).Add(sgstTotal).Add(igstTotal)
		netPayable := totalINR.Sub(tdsAmt)
		if netPayable.IsNegative() {
			return errors.New("tds_amount cannot exceed total bill amount")
		}

		billID := uuid.New()
		var createdBy *uuid.UUID
		if in.ActorID != uuid.Nil {
			createdBy = &in.ActorID
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO bills (
				id, tenant_id, bill_number, supplier_invoice_no, party_id,
				bill_date, due_date, financial_year, supply_type, currency, fx_rate,
				is_rcm, tds_section, tds_rate, tds_amount_inr,
				subtotal_inr, cgst_inr, sgst_inr, igst_inr, rcm_igst_inr,
				total_inr, net_payable_inr, status, payment_status, itc_eligible,
				notes, document_id, created_by
			) VALUES (
				$1, $2, $3, $4, $5,
				$6, $7, $8, $9::supply_type_enum, $10, $11,
				$12, $13::tds_section_enum, $14, $15,
				$16, $17, $18, $19, $20,
				$21, $22, 'DRAFT', 'UNPAID', $23,
				$24, $25, $26
			)
		`,
			billID, in.TenantID, billNo, strings.TrimSpace(in.SupplierInvoiceNo), in.PartyID,
			in.BillDate, dueDate, fy, supplyType, currency, fxRate,
			isRCM, tdsSec, in.TDSRate, tdsAmt,
			subtotalINR, cgstTotal, sgstTotal, igstTotal, rcmIGST,
			totalINR, netPayable, itcEligible,
			strings.TrimSpace(in.Notes), in.DocumentID, createdBy,
		)
		if err != nil {
			return fmt.Errorf("insert bill: %w", err)
		}

		for _, cl := range computed {
			_, err := tx.Exec(ctx, `
				INSERT INTO bill_lines (
					id, tenant_id, bill_id, line_no, description, hsn_sac_code,
					quantity, unit_price_foreign, taxable_inr, gst_rate,
					cgst_inr, sgst_inr, igst_inr, line_total_inr, expense_account_id
				) VALUES (
					$1, $2, $3, $4, $5, $6,
					$7, $8, $9, $10,
					$11, $12, $13, $14, $15
				)
			`,
				cl.ID, in.TenantID, billID, cl.LineNo, cl.Description, cl.HSNSACCode,
				cl.Quantity, cl.UnitPriceForeign, cl.TaxableINR, cl.GSTRate,
				cl.CGSTINR, cl.SGSTINR, cl.IGSTINR, cl.LineTotalINR, cl.ExpenseAccountID,
			)
			if err != nil {
				return fmt.Errorf("insert bill line %d: %w", cl.LineNo, err)
			}
		}

		if in.DocumentID != nil && *in.DocumentID != uuid.Nil {
			if _, err := tx.Exec(ctx, `
				INSERT INTO document_links (tenant_id, document_id, entity_type, entity_id)
				VALUES ($1, $2, 'BILL', $3)
				ON CONFLICT DO NOTHING
			`, in.TenantID, *in.DocumentID, billID); err != nil {
				return fmt.Errorf("link bill document: %w", err)
			}
		}

		if in.PostImmediately {
			if err := s.postBillTx(ctx, tx, in.TenantID, in.ActorID, in.ActorRole, billID); err != nil {
				return err
			}
		}

		out, err = s.getBillTx(ctx, tx, in.TenantID, billID)
		return err
	})
	return out, err
}

// PostBill posts a DRAFT bill to the immutable double-entry ledger.
func (s *Service) PostBill(ctx context.Context, tenantID, actorID uuid.UUID, actorRole string, billID uuid.UUID) (Bill, error) {
	var out Bill
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		if err := s.postBillTx(ctx, tx, tenantID, actorID, actorRole, billID); err != nil {
			return err
		}
		var err error
		out, err = s.getBillTx(ctx, tx, tenantID, billID)
		return err
	})
	return out, err
}

func (s *Service) postBillTx(ctx context.Context, tx pgx.Tx, tenantID, actorID uuid.UUID, actorRole string, billID uuid.UUID) error {
	var billNo, supInvNo, tdsSec, status, partyName string
	var partyID uuid.UUID
	var billDate time.Time
	var isForeign, isMSME, isRCM, itcEligible bool
	var cgstINR, sgstINR, igstINR, rcmIGST, tdsAmt, netPayable decimal.Decimal

	err := tx.QueryRow(ctx, `
		SELECT b.bill_number, b.supplier_invoice_no, b.party_id, p.legal_name,
		       p.is_foreign, p.is_msme, b.bill_date, b.is_rcm, b.tds_section::text,
		       b.tds_amount_inr, b.cgst_inr, b.sgst_inr, b.igst_inr, b.rcm_igst_inr,
		       b.net_payable_inr, b.itc_eligible, b.status::text
		FROM bills b
		JOIN parties p ON p.id = b.party_id
		WHERE b.tenant_id = $1 AND b.id = $2
		FOR UPDATE OF b
	`, tenantID, billID).Scan(
		&billNo, &supInvNo, &partyID, &partyName,
		&isForeign, &isMSME, &billDate, &isRCM, &tdsSec,
		&tdsAmt, &cgstINR, &sgstINR, &igstINR, &rcmIGST,
		&netPayable, &itcEligible, &status,
	)
	if err != nil {
		return fmt.Errorf("load bill for posting: %w", err)
	}
	if status != "DRAFT" {
		return fmt.Errorf("bill %s is already %s", billNo, status)
	}

	accMap, err := loadAccountIDsByCode(ctx, tx, tenantID)
	if err != nil {
		return err
	}

	rows, err := tx.Query(ctx, `
		SELECT expense_account_id, SUM(taxable_inr)
		FROM bill_lines
		WHERE tenant_id = $1 AND bill_id = $2
		GROUP BY expense_account_id
	`, tenantID, billID)
	if err != nil {
		return err
	}
	type expSplit struct {
		accID  uuid.UUID
		amount decimal.Decimal
	}
	var expSplits []expSplit
	for rows.Next() {
		var es expSplit
		if err := rows.Scan(&es.accID, &es.amount); err != nil {
			rows.Close()
			return err
		}
		if es.amount.IsPositive() {
			expSplits = append(expSplits, es)
		}
	}
	rows.Close()
	if len(expSplits) == 0 {
		return errors.New("bill has no positive expense lines")
	}

	var entries []ledger.VoucherEntryInput
	nonITCExtra := decimal.Zero
	if !itcEligible {
		nonITCExtra = cgstINR.Add(sgstINR).Add(igstINR).Add(rcmIGST)
	}

	for idx, es := range expSplits {
		amt := es.amount
		if idx == 0 && nonITCExtra.IsPositive() {
			amt = amt.Add(nonITCExtra)
		}
		entries = append(entries, ledger.VoucherEntryInput{
			AccountID: es.accID,
			DebitINR:  amt,
			Currency:  "INR",
			Narration: fmt.Sprintf("Expense %s (%s)", supInvNo, partyName),
		})
	}

	if itcEligible {
		if cgstINR.IsPositive() {
			entries = append(entries, ledger.VoucherEntryInput{
				AccountID: accMap["1210"], DebitINR: cgstINR, Currency: "INR", Narration: "ITC CGST " + billNo,
			})
		}
		if sgstINR.IsPositive() {
			entries = append(entries, ledger.VoucherEntryInput{
				AccountID: accMap["1211"], DebitINR: sgstINR, Currency: "INR", Narration: "ITC SGST " + billNo,
			})
		}
		totalInputIGST := igstINR
		if isRCM {
			totalInputIGST = totalInputIGST.Add(rcmIGST)
		}
		if totalInputIGST.IsPositive() {
			entries = append(entries, ledger.VoucherEntryInput{
				AccountID: accMap["1212"], DebitINR: totalInputIGST, Currency: "INR", Narration: "ITC IGST " + billNo,
			})
		}
	}

	apCode := "2010"
	if isForeign {
		apCode = "2020"
	} else if isMSME {
		apCode = "2015"
	}
	entries = append(entries, ledger.VoucherEntryInput{
		AccountID: accMap[apCode],
		PartyID:   &partyID,
		CreditINR: netPayable,
		Currency:  "INR",
		Narration: fmt.Sprintf("Payable to %s (%s)", partyName, supInvNo),
	})

	if tdsAmt.IsPositive() {
		tdsCode := mapTDSSectionToCode(tdsSec)
		entries = append(entries, ledger.VoucherEntryInput{
			AccountID: accMap[tdsCode],
			CreditINR: tdsAmt,
			Currency:  "INR",
			Narration: fmt.Sprintf("TDS %s on %s", tdsSec, supInvNo),
		})
	}

	if isRCM && rcmIGST.IsPositive() {
		entries = append(entries, ledger.VoucherEntryInput{
			AccountID: accMap["2120"],
			CreditINR: rcmIGST,
			Currency:  "INR",
			Narration: "RCM IGST Liability on " + supInvNo,
		})
	}

	v, err := s.ledger.PostVoucherTx(ctx, tx, ledger.PostVoucherRequest{
		TenantID:      tenantID,
		ActorID:       actorID,
		ActorRole:     actorRole,
		VoucherNumber: billNo,
		VoucherType:   "PURCHASE",
		VoucherDate:   billDate,
		Narration:     fmt.Sprintf("Vendor bill %s (%s) — %s", billNo, supInvNo, partyName),
		ReferenceType: "BILL",
		ReferenceID:   &billID,
		Entries:       entries,
	})
	if err != nil {
		return fmt.Errorf("post bill voucher: %w", err)
	}

	var postedBy *uuid.UUID
	if actorID != uuid.Nil {
		postedBy = &actorID
	}
	_, err = tx.Exec(ctx, `
		UPDATE bills
		SET status = 'POSTED', voucher_id = $3, posted_by = $4, posted_at = now(), updated_at = now()
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, billID, v.ID, postedBy)
	return err
}

// RecordPayment records a vendor bill payment and posts a balanced PAYMENT voucher.
func (s *Service) RecordPayment(ctx context.Context, in RecordBillPaymentInput) (Bill, error) {
	if !in.AmountINR.IsPositive() {
		return Bill{}, errors.New("amount_inr must be positive")
	}
	if in.PaymentDate.IsZero() {
		in.PaymentDate = time.Now().UTC()
	}

	var out Bill
	err := platformdb.WithTenantTx(ctx, s.pool, in.TenantID, in.ActorID, in.ActorRole, func(tx pgx.Tx) error {
		var billNo, supInvNo, status, partyName string
		var partyID uuid.UUID
		var netPayable, paidINR decimal.Decimal
		var isForeign, isMSME bool
		err := tx.QueryRow(ctx, `
			SELECT b.bill_number, b.supplier_invoice_no, b.status::text, b.party_id,
			       p.legal_name, p.is_foreign, p.is_msme, b.net_payable_inr, b.amount_paid_inr
			FROM bills b
			JOIN parties p ON p.id = b.party_id
			WHERE b.tenant_id = $1 AND b.id = $2
			FOR UPDATE OF b
		`, in.TenantID, in.BillID).Scan(
			&billNo, &supInvNo, &status, &partyID,
			&partyName, &isForeign, &isMSME, &netPayable, &paidINR,
		)
		if err != nil {
			return fmt.Errorf("load bill: %w", err)
		}
		if status != "POSTED" {
			return errors.New("only POSTED bills can be paid")
		}
		remaining := netPayable.Sub(paidINR)
		if in.AmountINR.GreaterThan(remaining.Add(decimal.RequireFromString("0.05"))) {
			return fmt.Errorf("payment %s exceeds remaining bill balance %s", in.AmountINR, remaining)
		}

		accMap, err := loadAccountIDsByCode(ctx, tx, in.TenantID)
		if err != nil {
			return err
		}
		bankID := in.BankAccountID
		if bankID == uuid.Nil {
			bankID = accMap["1010"]
		}
		apCode := "2010"
		if isForeign {
			apCode = "2020"
		} else if isMSME {
			apCode = "2015"
		}
		apID := accMap[apCode]

		payNo, err := ledger.NextDocNumberTx(ctx, tx, in.TenantID, platformdb.IndianFY(in.PaymentDate), "PAYMENT", "PAY")
		if err != nil {
			return err
		}

		_, err = s.ledger.PostVoucherTx(ctx, tx, ledger.PostVoucherRequest{
			TenantID:      in.TenantID,
			ActorID:       in.ActorID,
			ActorRole:     in.ActorRole,
			VoucherNumber: payNo,
			VoucherType:   "PAYMENT",
			VoucherDate:   in.PaymentDate,
			Narration:     fmt.Sprintf("Payment %s for %s (%s)", payNo, billNo, partyName),
			ReferenceType: "BILL",
			ReferenceID:   &in.BillID,
			Entries: []ledger.VoucherEntryInput{
				{
					AccountID: apID,
					PartyID:   &partyID,
					DebitINR:  in.AmountINR,
					Currency:  "INR",
					Narration: fmt.Sprintf("Paid %s (%s)", supInvNo, strings.TrimSpace(in.Reference)),
				},
				{
					AccountID: bankID,
					CreditINR: in.AmountINR,
					Currency:  "INR",
					Narration: fmt.Sprintf("Payout %s to %s", payNo, partyName),
				},
			},
		})
		if err != nil {
			return err
		}

		newPaid := paidINR.Add(in.AmountINR)
		payStatus := "PARTIAL"
		if newPaid.GreaterThanOrEqual(netPayable) {
			newPaid = netPayable
			payStatus = "PAID"
		}
		if _, err := tx.Exec(ctx, `
			UPDATE bills
			SET amount_paid_inr = $3, payment_status = $4::payment_status_enum, updated_at = now()
			WHERE tenant_id = $1 AND id = $2
		`, in.TenantID, in.BillID, newPaid, payStatus); err != nil {
			return err
		}

		out, err = s.getBillTx(ctx, tx, in.TenantID, in.BillID)
		return err
	})
	return out, err
}

// ListBills lists vendor bills for a tenant (optionally filtered by FY).
func (s *Service) ListBills(ctx context.Context, tenantID uuid.UUID, fy string) ([]Bill, error) {
	out := make([]Bill, 0)
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT b.id, b.tenant_id, b.bill_number, b.supplier_invoice_no,
			       b.party_id, p.legal_name, p.is_msme,
			       b.bill_date::text, b.due_date::text, b.financial_year, b.supply_type::text,
			       b.currency, b.fx_rate, b.is_rcm, b.tds_section::text, b.tds_rate, b.tds_amount_inr,
			       b.subtotal_inr, b.cgst_inr, b.sgst_inr, b.igst_inr, b.rcm_igst_inr,
			       b.total_inr, b.net_payable_inr, b.amount_paid_inr,
			       b.status::text, b.payment_status::text, b.itc_eligible,
			       b.notes, b.voucher_id, b.document_id, b.created_at
			FROM bills b
			JOIN parties p ON p.id = b.party_id
			WHERE b.tenant_id = $1
			  AND ($2 = '' OR b.financial_year = $2)
			ORDER BY b.bill_date DESC, b.created_at DESC
			LIMIT 200
		`, tenantID, strings.TrimSpace(fy))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var b Bill
			if err := rows.Scan(
				&b.ID, &b.TenantID, &b.BillNumber, &b.SupplierInvoiceNo,
				&b.PartyID, &b.PartyName, &b.PartyIsMSME,
				&b.BillDate, &b.DueDate, &b.FinancialYear, &b.SupplyType,
				&b.Currency, &b.FxRate, &b.IsRCM, &b.TDSSection, &b.TDSRate, &b.TDSAmountINR,
				&b.SubtotalINR, &b.CGSTINR, &b.SGSTINR, &b.IGSTINR, &b.RCMIGSTINR,
				&b.TotalINR, &b.NetPayableINR, &b.AmountPaidINR,
				&b.Status, &b.PaymentStatus, &b.ITCEligible,
				&b.Notes, &b.VoucherID, &b.DocumentID, &b.CreatedAt,
			); err != nil {
				return err
			}
			out = append(out, b)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) getBillTx(ctx context.Context, tx pgx.Tx, tenantID, billID uuid.UUID) (Bill, error) {
	var b Bill
	err := tx.QueryRow(ctx, `
		SELECT b.id, b.tenant_id, b.bill_number, b.supplier_invoice_no,
		       b.party_id, p.legal_name, p.is_msme,
		       b.bill_date::text, b.due_date::text, b.financial_year, b.supply_type::text,
		       b.currency, b.fx_rate, b.is_rcm, b.tds_section::text, b.tds_rate, b.tds_amount_inr,
		       b.subtotal_inr, b.cgst_inr, b.sgst_inr, b.igst_inr, b.rcm_igst_inr,
		       b.total_inr, b.net_payable_inr, b.amount_paid_inr,
		       b.status::text, b.payment_status::text, b.itc_eligible,
		       b.notes, b.voucher_id, b.document_id, b.created_at
		FROM bills b
		JOIN parties p ON p.id = b.party_id
		WHERE b.tenant_id = $1 AND b.id = $2
	`, tenantID, billID).Scan(
		&b.ID, &b.TenantID, &b.BillNumber, &b.SupplierInvoiceNo,
		&b.PartyID, &b.PartyName, &b.PartyIsMSME,
		&b.BillDate, &b.DueDate, &b.FinancialYear, &b.SupplyType,
		&b.Currency, &b.FxRate, &b.IsRCM, &b.TDSSection, &b.TDSRate, &b.TDSAmountINR,
		&b.SubtotalINR, &b.CGSTINR, &b.SGSTINR, &b.IGSTINR, &b.RCMIGSTINR,
		&b.TotalINR, &b.NetPayableINR, &b.AmountPaidINR,
		&b.Status, &b.PaymentStatus, &b.ITCEligible,
		&b.Notes, &b.VoucherID, &b.DocumentID, &b.CreatedAt,
	)
	if err != nil {
		return Bill{}, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id, line_no, description, hsn_sac_code, quantity, unit_price_foreign,
		       taxable_inr, gst_rate, cgst_inr, sgst_inr, igst_inr, line_total_inr, expense_account_id
		FROM bill_lines
		WHERE tenant_id = $1 AND bill_id = $2
		ORDER BY line_no ASC
	`, tenantID, billID)
	if err != nil {
		return Bill{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var l BillLine
		if err := rows.Scan(
			&l.ID, &l.LineNo, &l.Description, &l.HSNSACCode, &l.Quantity, &l.UnitPriceForeign,
			&l.TaxableINR, &l.GSTRate, &l.CGSTINR, &l.SGSTINR, &l.IGSTINR, &l.LineTotalINR, &l.ExpenseAccountID,
		); err != nil {
			return Bill{}, err
		}
		b.Lines = append(b.Lines, l)
	}
	return b, rows.Err()
}

func mapTDSSectionToCode(sec string) string {
	switch sec {
	case "192":
		return "2210"
	case "194C":
		return "2220"
	case "194I":
		return "2230"
	case "194J":
		return "2240"
	case "195":
		return "2250"
	default:
		return "2240"
	}
}

func loadAccountIDsByCode(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (map[string]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT code, id FROM accounts WHERE tenant_id = $1 AND active = TRUE`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]uuid.UUID)
	for rows.Next() {
		var code string
		var id uuid.UUID
		if err := rows.Scan(&code, &id); err != nil {
			return nil, err
		}
		out[code] = id
	}
	return out, rows.Err()
}
