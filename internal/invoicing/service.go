package invoicing

import (
	"context"
	"crypto/rand"
	"encoding/base64"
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

// ItemService represents a reusable product or SAC-coded service in the catalog.
type ItemService struct {
	ID           uuid.UUID       `json:"id"`
	TenantID     uuid.UUID       `json:"tenant_id"`
	Code         string          `json:"code"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	Kind         string          `json:"kind"`
	HSNSACCode   string          `json:"hsn_sac_code"`
	GSTRate      decimal.Decimal `json:"gst_rate"`
	Unit         string          `json:"unit"`
	DefaultPrice decimal.Decimal `json:"default_price"`
	Currency     string          `json:"currency"`
	Active       bool            `json:"active"`
}

// InvoiceLineInput defines one line when creating a sales invoice.
type InvoiceLineInput struct {
	ItemID           *uuid.UUID      `json:"item_id,omitempty"`
	Description      string          `json:"description"`
	HSNSACCode       string          `json:"hsn_sac_code"`
	Quantity         decimal.Decimal `json:"quantity"`
	UnitPriceForeign decimal.Decimal `json:"unit_price_foreign"`
	DiscountPct      decimal.Decimal `json:"discount_pct"`
	GSTRate          decimal.Decimal `json:"gst_rate"`
	AccountID        uuid.UUID       `json:"account_id"`
}

// CreateInvoiceInput defines an invoice creation request.
type CreateInvoiceInput struct {
	TenantID           uuid.UUID          `json:"-"`
	ActorID            uuid.UUID          `json:"-"`
	ActorRole          string             `json:"-"`
	InvoiceKind        string             `json:"invoice_kind"`
	SupplyType         string             `json:"supply_type,omitempty"`
	PartyID            uuid.UUID          `json:"party_id"`
	InvoiceDate        time.Time          `json:"invoice_date"`
	DueDate            *time.Time         `json:"due_date,omitempty"`
	PlaceOfSupplyState string             `json:"place_of_supply_state,omitempty"`
	Currency           string             `json:"currency,omitempty"`
	FxRate             decimal.Decimal    `json:"fx_rate,omitempty"`
	LUTARN             string             `json:"lut_arn,omitempty"`
	IsGSTInclusive     bool               `json:"is_gst_inclusive"`
	Notes              string             `json:"notes,omitempty"`
	PostImmediately    bool               `json:"post_immediately"`
	Lines              []InvoiceLineInput `json:"lines"`
}

// InvoiceLine represents a persisted invoice line.
type InvoiceLine struct {
	ID               uuid.UUID       `json:"id"`
	LineNo           int             `json:"line_no"`
	ItemID           *uuid.UUID      `json:"item_id,omitempty"`
	Description      string          `json:"description"`
	HSNSACCode       string          `json:"hsn_sac_code"`
	Quantity         decimal.Decimal `json:"quantity"`
	UnitPriceForeign decimal.Decimal `json:"unit_price_foreign"`
	DiscountPct      decimal.Decimal `json:"discount_pct"`
	TaxableINR       decimal.Decimal `json:"taxable_inr"`
	GSTRate          decimal.Decimal `json:"gst_rate"`
	CGSTINR          decimal.Decimal `json:"cgst_inr"`
	SGSTINR          decimal.Decimal `json:"sgst_inr"`
	IGSTINR          decimal.Decimal `json:"igst_inr"`
	LineTotalINR     decimal.Decimal `json:"line_total_inr"`
	AccountID        uuid.UUID       `json:"account_id"`
}

// Invoice represents a persisted sales invoice header and optional lines.
type Invoice struct {
	ID                 uuid.UUID       `json:"id"`
	TenantID           uuid.UUID       `json:"tenant_id"`
	InvoiceNumber      string          `json:"invoice_number"`
	InvoiceKind        string          `json:"invoice_kind"`
	SupplyType         string          `json:"supply_type"`
	PartyID            uuid.UUID       `json:"party_id"`
	PartyName          string          `json:"party_name"`
	PartyGSTIN         string          `json:"party_gstin,omitempty"`
	InvoiceDate        string          `json:"invoice_date"`
	DueDate            string          `json:"due_date"`
	FinancialYear      string          `json:"financial_year"`
	PlaceOfSupplyState string          `json:"place_of_supply_state,omitempty"`
	Currency           string          `json:"currency"`
	FxRate             decimal.Decimal `json:"fx_rate"`
	LUTARN             string          `json:"lut_arn,omitempty"`
	IsGSTInclusive     bool            `json:"is_gst_inclusive"`
	SubtotalForeign    decimal.Decimal `json:"subtotal_foreign"`
	SubtotalINR        decimal.Decimal `json:"subtotal_inr"`
	CGSTINR            decimal.Decimal `json:"cgst_inr"`
	SGSTINR            decimal.Decimal `json:"sgst_inr"`
	IGSTINR            decimal.Decimal `json:"igst_inr"`
	TotalForeign       decimal.Decimal `json:"total_foreign"`
	TotalINR           decimal.Decimal `json:"total_inr"`
	AmountPaidINR      decimal.Decimal `json:"amount_paid_inr"`
	Status             string          `json:"status"`
	PaymentStatus      string          `json:"payment_status"`
	IRN                string          `json:"irn,omitempty"`
	AckNo              string          `json:"ack_no,omitempty"`
	PublicShareToken   string          `json:"public_share_token,omitempty"`
	Notes              string          `json:"notes"`
	VoucherID          *uuid.UUID      `json:"voucher_id,omitempty"`
	UPIID              string          `json:"upi_id,omitempty"`
	Lines              []InvoiceLine   `json:"lines,omitempty"`
	CreatedAt          time.Time       `json:"created_at"`
}

// RecordReceiptInput records a customer payment against a posted invoice.
type RecordReceiptInput struct {
	TenantID      uuid.UUID       `json:"-"`
	ActorID       uuid.UUID       `json:"-"`
	ActorRole     string          `json:"-"`
	InvoiceID     uuid.UUID       `json:"-"`
	ReceiptDate   time.Time       `json:"receipt_date"`
	BankAccountID uuid.UUID       `json:"bank_account_id"`
	AmountINR     decimal.Decimal `json:"amount_inr"`
	GatewayFeeINR decimal.Decimal `json:"gateway_fee_inr"`
	FXGainLossINR decimal.Decimal `json:"fx_gain_loss_inr"` // positive = realized gain, negative = realized loss
	Reference     string          `json:"reference"`
}

// Service manages sales invoices, SAC items, and customer receipts backed by the immutable ledger.
type Service struct {
	pool   *pgxpool.Pool
	ledger *ledger.Service
}

// NewService constructs an invoicing Service.
func NewService(pool *pgxpool.Pool, ledgerSvc *ledger.Service) *Service {
	return &Service{pool: pool, ledger: ledgerSvc}
}

// ListItems lists active HSN/SAC items for the tenant.
func (s *Service) ListItems(ctx context.Context, tenantID uuid.UUID) ([]ItemService, error) {
	out := make([]ItemService, 0)
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, tenant_id, code, name, description, kind, hsn_sac_code,
			       gst_rate, unit, default_price, currency, active
			FROM items_services
			WHERE tenant_id = $1 AND active = TRUE
			ORDER BY code ASC
		`, tenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var it ItemService
			if err := rows.Scan(
				&it.ID, &it.TenantID, &it.Code, &it.Name, &it.Description, &it.Kind,
				&it.HSNSACCode, &it.GSTRate, &it.Unit, &it.DefaultPrice, &it.Currency, &it.Active,
			); err != nil {
				return err
			}
			out = append(out, it)
		}
		return rows.Err()
	})
	return out, err
}

// CreateItem creates a reusable HSN/SAC item or service.
func (s *Service) CreateItem(ctx context.Context, tenantID, actorID uuid.UUID, actorRole string, it ItemService) (ItemService, error) {
	if strings.TrimSpace(it.Code) == "" || strings.TrimSpace(it.Name) == "" {
		return ItemService{}, errors.New("code and name are required")
	}
	if strings.TrimSpace(it.Kind) == "" {
		it.Kind = "SERVICE"
	}
	if strings.TrimSpace(it.HSNSACCode) == "" {
		it.HSNSACCode = "998314"
	}
	if strings.TrimSpace(it.Unit) == "" {
		it.Unit = "UNIT"
	}
	if strings.TrimSpace(it.Currency) == "" {
		it.Currency = "INR"
	}
	var out ItemService
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO items_services (
				tenant_id, code, name, description, kind, hsn_sac_code,
				gst_rate, unit, default_price, currency
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			RETURNING id, tenant_id, code, name, description, kind, hsn_sac_code,
			          gst_rate, unit, default_price, currency, active
		`,
			tenantID, strings.ToUpper(strings.TrimSpace(it.Code)), strings.TrimSpace(it.Name),
			strings.TrimSpace(it.Description), strings.ToUpper(it.Kind), strings.TrimSpace(it.HSNSACCode),
			it.GSTRate, strings.TrimSpace(it.Unit), it.DefaultPrice, strings.ToUpper(it.Currency),
		).Scan(
			&out.ID, &out.TenantID, &out.Code, &out.Name, &out.Description, &out.Kind,
			&out.HSNSACCode, &out.GSTRate, &out.Unit, &out.DefaultPrice, &out.Currency, &out.Active,
		)
	})
	return out, err
}

// CreateInvoice creates a GST or Export LUT invoice and optionally posts it to the double-entry ledger.
func (s *Service) CreateInvoice(ctx context.Context, in CreateInvoiceInput) (Invoice, error) {
	if in.TenantID == uuid.Nil {
		return Invoice{}, errors.New("tenant_id is required")
	}
	if in.PartyID == uuid.Nil {
		return Invoice{}, errors.New("party_id is required")
	}
	if len(in.Lines) == 0 {
		return Invoice{}, errors.New("at least one invoice line is required")
	}
	if in.InvoiceDate.IsZero() {
		in.InvoiceDate = time.Now().UTC()
	}
	kind := strings.ToUpper(strings.TrimSpace(in.InvoiceKind))
	if kind == "" {
		kind = "TAX_INVOICE"
	}
	fxRate := in.FxRate
	if !fxRate.IsPositive() {
		fxRate = decimal.NewFromInt(1)
	}

	var out Invoice
	err := platformdb.WithTenantTx(ctx, s.pool, in.TenantID, in.ActorID, in.ActorRole, func(tx pgx.Tx) error {
		var tenantState, tenantLUT string
		err := tx.QueryRow(ctx, `
			SELECT COALESCE(state_code, ''), COALESCE(active_lut_arn, '')
			FROM tenants WHERE id = $1
		`, in.TenantID).Scan(&tenantState, &tenantLUT)
		if err != nil {
			return fmt.Errorf("load tenant: %w", err)
		}

		var partyState, partyCurrency string
		var isForeign bool
		var paymentDays int16
		err = tx.QueryRow(ctx, `
			SELECT COALESCE(state_code, ''), currency, is_foreign, payment_terms_days
			FROM parties WHERE tenant_id = $1 AND id = $2
		`, in.TenantID, in.PartyID).Scan(&partyState, &partyCurrency, &isForeign, &paymentDays)
		if err != nil {
			return fmt.Errorf("load party: %w", err)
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

		lutARN := strings.TrimSpace(in.LUTARN)
		if lutARN == "" && isForeign {
			lutARN = tenantLUT
		}

		supplyType := strings.ToUpper(strings.TrimSpace(in.SupplyType))
		if supplyType == "" {
			if kind == "EXPORT_LUT" {
				supplyType = ledger.SupplyExportLUT
			} else {
				supplyType = ledger.ResolveSupplyType(tenantState, partyState, isForeign, lutARN != "")
			}
		}

		posState := strings.TrimSpace(in.PlaceOfSupplyState)
		if posState == "" {
			posState = partyState
		}

		dueDate := in.InvoiceDate.AddDate(0, 0, int(paymentDays))
		if in.DueDate != nil && !in.DueDate.IsZero() {
			dueDate = *in.DueDate
		}
		fy := platformdb.IndianFY(in.InvoiceDate)

		docType, prefix := "INVOICE", "INV"
		switch kind {
		case "EXPORT_LUT":
			docType, prefix = "EXPORT_INVOICE", "EXP"
		case "CREDIT_NOTE":
			docType, prefix = "CREDIT_NOTE", "CN"
		case "DEBIT_NOTE":
			docType, prefix = "DEBIT_NOTE", "DN"
		case "PROFORMA":
			docType, prefix = "PROFORMA", "QT"
		}
		invNo, err := ledger.NextDocNumberTx(ctx, tx, in.TenantID, fy, docType, prefix)
		if err != nil {
			return err
		}

		// Resolve default revenue account if any line leaves AccountID empty
		defaultRevCode := "4020"
		if isForeign || supplyType == ledger.SupplyExportLUT {
			defaultRevCode = "4010"
		}
		var defaultRevID uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE tenant_id = $1 AND code = $2`, in.TenantID, defaultRevCode).Scan(&defaultRevID); err != nil {
			return fmt.Errorf("default revenue account %s not found: %w", defaultRevCode, err)
		}

		subtotalINR := decimal.Zero
		cgstTotal := decimal.Zero
		sgstTotal := decimal.Zero
		igstTotal := decimal.Zero
		totalINR := decimal.Zero
		computedLines := make([]InvoiceLine, 0, len(in.Lines))

		for i, l := range in.Lines {
			if strings.TrimSpace(l.Description) == "" {
				return fmt.Errorf("line %d: description is required", i+1)
			}
			qty := l.Quantity
			if !qty.IsPositive() {
				qty = decimal.NewFromInt(1)
			}
			accID := l.AccountID
			if accID == uuid.Nil {
				accID = defaultRevID
			}
			sac := strings.TrimSpace(l.HSNSACCode)
			if sac == "" {
				sac = "998314"
			}
			tax, err := ledger.ComputeLineGST(qty, l.UnitPriceForeign, l.DiscountPct, fxRate, l.GSTRate, supplyType, in.IsGSTInclusive)
			if err != nil {
				return fmt.Errorf("line %d: %w", i+1, err)
			}
			subtotalINR = subtotalINR.Add(tax.TaxableINR)
			cgstTotal = cgstTotal.Add(tax.CGSTINR)
			sgstTotal = sgstTotal.Add(tax.SGSTINR)
			igstTotal = igstTotal.Add(tax.IGSTINR)
			totalINR = totalINR.Add(tax.TotalINR)

			computedLines = append(computedLines, InvoiceLine{
				ID:               uuid.New(),
				LineNo:           i + 1,
				ItemID:           l.ItemID,
				Description:      strings.TrimSpace(l.Description),
				HSNSACCode:       sac,
				Quantity:         qty,
				UnitPriceForeign: l.UnitPriceForeign,
				DiscountPct:      l.DiscountPct,
				TaxableINR:       tax.TaxableINR,
				GSTRate:          l.GSTRate,
				CGSTINR:          tax.CGSTINR,
				SGSTINR:          tax.SGSTINR,
				IGSTINR:          tax.IGSTINR,
				LineTotalINR:     tax.TotalINR,
				AccountID:        accID,
			})
		}

		subtotalForeign := subtotalINR.Div(fxRate).Round(2)
		totalForeign := totalINR.Div(fxRate).Round(2)
		shareTok := randomToken(18)
		invID := uuid.New()
		var createdBy *uuid.UUID
		if in.ActorID != uuid.Nil {
			createdBy = &in.ActorID
		}

		_, err = tx.Exec(ctx, `
			INSERT INTO invoices (
				id, tenant_id, invoice_number, invoice_kind, supply_type, party_id,
				invoice_date, due_date, financial_year, place_of_supply_state,
				currency, fx_rate, lut_arn, is_gst_inclusive,
				subtotal_foreign, subtotal_inr, cgst_inr, sgst_inr, igst_inr,
				total_foreign, total_inr, status, payment_status,
				public_share_token, public_share_expires_at, notes, created_by
			) VALUES (
				$1, $2, $3, $4::invoice_kind_enum, $5::supply_type_enum, $6,
				$7, $8, $9, $10,
				$11, $12, $13, $14,
				$15, $16, $17, $18, $19,
				$20, $21, 'DRAFT', 'UNPAID',
				$22, now() + interval '90 days', $23, $24
			)
		`,
			invID, in.TenantID, invNo, kind, supplyType, in.PartyID,
			in.InvoiceDate, dueDate, fy, nullIfEmpty(posState),
			currency, fxRate, nullIfEmpty(lutARN), in.IsGSTInclusive,
			subtotalForeign, subtotalINR, cgstTotal, sgstTotal, igstTotal,
			totalForeign, totalINR, shareTok, strings.TrimSpace(in.Notes), createdBy,
		)
		if err != nil {
			return fmt.Errorf("insert invoice: %w", err)
		}

		for _, cl := range computedLines {
			_, err := tx.Exec(ctx, `
				INSERT INTO invoice_lines (
					id, tenant_id, invoice_id, line_no, item_id, description, hsn_sac_code,
					quantity, unit_price_foreign, discount_pct, taxable_inr, gst_rate,
					cgst_inr, sgst_inr, igst_inr, line_total_inr, account_id
				) VALUES (
					$1, $2, $3, $4, $5, $6, $7,
					$8, $9, $10, $11, $12,
					$13, $14, $15, $16, $17
				)
			`,
				cl.ID, in.TenantID, invID, cl.LineNo, cl.ItemID, cl.Description, cl.HSNSACCode,
				cl.Quantity, cl.UnitPriceForeign, cl.DiscountPct, cl.TaxableINR, cl.GSTRate,
				cl.CGSTINR, cl.SGSTINR, cl.IGSTINR, cl.LineTotalINR, cl.AccountID,
			)
			if err != nil {
				return fmt.Errorf("insert invoice line %d: %w", cl.LineNo, err)
			}
		}

		if in.PostImmediately && kind != "PROFORMA" {
			if err := s.postInvoiceTx(ctx, tx, in.TenantID, in.ActorID, in.ActorRole, invID); err != nil {
				return err
			}
		}

		out, err = s.getInvoiceTx(ctx, tx, in.TenantID, invID)
		return err
	})
	return out, err
}

// PostInvoice posts a DRAFT invoice to the double-entry ledger atomically.
func (s *Service) PostInvoice(ctx context.Context, tenantID, actorID uuid.UUID, actorRole string, invoiceID uuid.UUID) (Invoice, error) {
	var out Invoice
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		if err := s.postInvoiceTx(ctx, tx, tenantID, actorID, actorRole, invoiceID); err != nil {
			return err
		}
		var err error
		out, err = s.getInvoiceTx(ctx, tx, tenantID, invoiceID)
		return err
	})
	return out, err
}

func (s *Service) postInvoiceTx(ctx context.Context, tx pgx.Tx, tenantID, actorID uuid.UUID, actorRole string, invoiceID uuid.UUID) error {
	var invNo, kind, supplyType, currency, fy, partyName string
	var status string
	var partyID uuid.UUID
	var invDate time.Time
	var fxRate, subtotalINR, cgstINR, sgstINR, igstINR, totalINR, totalForeign decimal.Decimal
	var isForeign bool

	err := tx.QueryRow(ctx, `
		SELECT i.invoice_number, i.invoice_kind::text, i.supply_type::text, i.party_id,
		       p.legal_name, p.is_foreign, i.invoice_date, i.financial_year,
		       i.currency, i.fx_rate, i.subtotal_inr, i.cgst_inr, i.sgst_inr, i.igst_inr,
		       i.total_inr, i.total_foreign, i.status::text
		FROM invoices i
		JOIN parties p ON p.id = i.party_id
		WHERE i.tenant_id = $1 AND i.id = $2
		FOR UPDATE OF i
	`, tenantID, invoiceID).Scan(
		&invNo, &kind, &supplyType, &partyID,
		&partyName, &isForeign, &invDate, &fy,
		&currency, &fxRate, &subtotalINR, &cgstINR, &sgstINR, &igstINR,
		&totalINR, &totalForeign, &status,
	)
	if err != nil {
		return fmt.Errorf("load invoice for posting: %w", err)
	}
	if status != "DRAFT" {
		return fmt.Errorf("invoice %s is already %s", invNo, status)
	}
	if kind == "PROFORMA" {
		return errors.New("proforma quotations cannot be posted to the ledger")
	}
	if !totalINR.IsPositive() {
		return errors.New("invoice total must be positive to post")
	}

	accMap, err := loadAccountIDsByCode(ctx, tx, tenantID)
	if err != nil {
		return err
	}

	arCode := "1120"
	if isForeign || supplyType == ledger.SupplyExportLUT {
		arCode = "1110"
	}
	arAccID, ok := accMap[arCode]
	if !ok {
		return fmt.Errorf("missing AR account %s", arCode)
	}

	rows, err := tx.Query(ctx, `
		SELECT account_id, SUM(taxable_inr)
		FROM invoice_lines
		WHERE tenant_id = $1 AND invoice_id = $2
		GROUP BY account_id
	`, tenantID, invoiceID)
	if err != nil {
		return err
	}
	type revSplit struct {
		accID  uuid.UUID
		amount decimal.Decimal
	}
	var revSplits []revSplit
	for rows.Next() {
		var rs revSplit
		if err := rows.Scan(&rs.accID, &rs.amount); err != nil {
			rows.Close()
			return err
		}
		if rs.amount.IsPositive() {
			revSplits = append(revSplits, rs)
		}
	}
	rows.Close()

	isCreditNote := kind == "CREDIT_NOTE"
	vType := "SALES"
	if isCreditNote {
		vType = "CREDIT_NOTE"
	}

	var entries []ledger.VoucherEntryInput
	arEntry := ledger.VoucherEntryInput{
		AccountID:     arAccID,
		PartyID:       &partyID,
		Currency:      currency,
		ForeignAmount: totalForeign,
		FxRate:        fxRate,
		Narration:     fmt.Sprintf("%s %s (%s)", kind, invNo, partyName),
	}
	if isCreditNote {
		arEntry.CreditINR = totalINR
	} else {
		arEntry.DebitINR = totalINR
	}
	entries = append(entries, arEntry)

	for _, rs := range revSplits {
		e := ledger.VoucherEntryInput{
			AccountID: rs.accID,
			Currency:  "INR",
			Narration: fmt.Sprintf("Revenue %s", invNo),
		}
		if isCreditNote {
			e.DebitINR = rs.amount
		} else {
			e.CreditINR = rs.amount
		}
		entries = append(entries, e)
	}

	addTaxLine := func(code string, amt decimal.Decimal, label string) error {
		if !amt.IsPositive() {
			return nil
		}
		id, exists := accMap[code]
		if !exists {
			return fmt.Errorf("missing GST account %s", code)
		}
		e := ledger.VoucherEntryInput{AccountID: id, Currency: "INR", Narration: label + " on " + invNo}
		if isCreditNote {
			e.DebitINR = amt
		} else {
			e.CreditINR = amt
		}
		entries = append(entries, e)
		return nil
	}
	if err := addTaxLine("2110", cgstINR, "Output CGST"); err != nil {
		return err
	}
	if err := addTaxLine("2111", sgstINR, "Output SGST"); err != nil {
		return err
	}
	if err := addTaxLine("2112", igstINR, "Output IGST"); err != nil {
		return err
	}

	v, err := s.ledger.PostVoucherTx(ctx, tx, ledger.PostVoucherRequest{
		TenantID:      tenantID,
		ActorID:       actorID,
		ActorRole:     actorRole,
		VoucherNumber: invNo,
		VoucherType:   vType,
		VoucherDate:   invDate,
		Narration:     fmt.Sprintf("%s %s — %s", kind, invNo, partyName),
		ReferenceType: "INVOICE",
		ReferenceID:   &invoiceID,
		Entries:       entries,
	})
	if err != nil {
		return fmt.Errorf("post invoice voucher: %w", err)
	}

	var postedBy *uuid.UUID
	if actorID != uuid.Nil {
		postedBy = &actorID
	}
	_, err = tx.Exec(ctx, `
		UPDATE invoices
		SET status = 'POSTED', voucher_id = $3, posted_by = $4, posted_at = now(), updated_at = now()
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, invoiceID, v.ID, postedBy)
	return err
}

// RecordReceipt records a customer payment against an invoice and posts a balanced RECEIPT voucher.
func (s *Service) RecordReceipt(ctx context.Context, in RecordReceiptInput) (Invoice, error) {
	if !in.AmountINR.IsPositive() {
		return Invoice{}, errors.New("amount_inr must be positive")
	}
	if in.ReceiptDate.IsZero() {
		in.ReceiptDate = time.Now().UTC()
	}

	var out Invoice
	err := platformdb.WithTenantTx(ctx, s.pool, in.TenantID, in.ActorID, in.ActorRole, func(tx pgx.Tx) error {
		var invNo, supplyType, status, partyName string
		var partyID uuid.UUID
		var totalINR, paidINR decimal.Decimal
		var isForeign bool
		err := tx.QueryRow(ctx, `
			SELECT i.invoice_number, i.supply_type::text, i.status::text, i.party_id,
			       p.legal_name, p.is_foreign, i.total_inr, i.amount_paid_inr
			FROM invoices i
			JOIN parties p ON p.id = i.party_id
			WHERE i.tenant_id = $1 AND i.id = $2
			FOR UPDATE OF i
		`, in.TenantID, in.InvoiceID).Scan(
			&invNo, &supplyType, &status, &partyID,
			&partyName, &isForeign, &totalINR, &paidINR,
		)
		if err != nil {
			return fmt.Errorf("load invoice: %w", err)
		}
		if status != "POSTED" {
			return errors.New("only POSTED invoices can receive payments")
		}
		remaining := totalINR.Sub(paidINR)
		settledAR := in.AmountINR.Add(in.GatewayFeeINR).Sub(in.FXGainLossINR)
		if settledAR.LessThanOrEqual(decimal.Zero) {
			settledAR = in.AmountINR
		}
		if settledAR.GreaterThan(remaining.Add(decimal.RequireFromString("0.05"))) {
			return fmt.Errorf("settlement %s exceeds remaining invoice balance %s", settledAR, remaining)
		}
		if settledAR.GreaterThan(remaining) {
			settledAR = remaining
		}

		accMap, err := loadAccountIDsByCode(ctx, tx, in.TenantID)
		if err != nil {
			return err
		}
		bankID := in.BankAccountID
		if bankID == uuid.Nil {
			bankID = accMap["1010"]
		}
		arCode := "1120"
		if isForeign || supplyType == ledger.SupplyExportLUT {
			arCode = "1110"
		}
		arID := accMap[arCode]
		if bankID == uuid.Nil || arID == uuid.Nil {
			return errors.New("required bank or AR ledger account not configured")
		}

		rctNo, err := ledger.NextDocNumberTx(ctx, tx, in.TenantID, platformdb.IndianFY(in.ReceiptDate), "RECEIPT", "RCT")
		if err != nil {
			return err
		}

		entries := []ledger.VoucherEntryInput{
			{
				AccountID: bankID,
				DebitINR:  in.AmountINR,
				Currency:  "INR",
				Narration: fmt.Sprintf("Receipt %s (%s)", invNo, strings.TrimSpace(in.Reference)),
			},
			{
				AccountID: arID,
				PartyID:   &partyID,
				CreditINR: settledAR,
				Currency:  "INR",
				Narration: fmt.Sprintf("Settlement against %s", invNo),
			},
		}
		if in.GatewayFeeINR.IsPositive() {
			if feeID, ok := accMap["5020"]; ok {
				entries = append(entries, ledger.VoucherEntryInput{
					AccountID: feeID,
					DebitINR:  in.GatewayFeeINR,
					Currency:  "INR",
					Narration: "Gateway / wire fee on " + invNo,
				})
			}
		}
		// Balance FX difference if bank + fee != settledAR
		diff := in.AmountINR.Add(in.GatewayFeeINR).Sub(settledAR)
		if diff.IsPositive() {
			entries = append(entries, ledger.VoucherEntryInput{
				AccountID: accMap["4110"],
				CreditINR: diff,
				Currency:  "INR",
				Narration: "Realized FX Gain (AS 11) on " + invNo,
			})
		} else if diff.IsNegative() {
			entries = append(entries, ledger.VoucherEntryInput{
				AccountID: accMap["5110"],
				DebitINR:  diff.Abs(),
				Currency:  "INR",
				Narration: "Realized FX Loss (AS 11) on " + invNo,
			})
		}

		_, err = s.ledger.PostVoucherTx(ctx, tx, ledger.PostVoucherRequest{
			TenantID:      in.TenantID,
			ActorID:       in.ActorID,
			ActorRole:     in.ActorRole,
			VoucherNumber: rctNo,
			VoucherType:   "RECEIPT",
			VoucherDate:   in.ReceiptDate,
			Narration:     fmt.Sprintf("Receipt %s for %s (%s)", rctNo, invNo, partyName),
			ReferenceType: "INVOICE",
			ReferenceID:   &in.InvoiceID,
			Entries:       entries,
		})
		if err != nil {
			return err
		}

		newPaid := paidINR.Add(settledAR)
		payStatus := "PARTIAL"
		if newPaid.GreaterThanOrEqual(totalINR) {
			newPaid = totalINR
			payStatus = "PAID"
		}
		if _, err := tx.Exec(ctx, `
			UPDATE invoices
			SET amount_paid_inr = $3, payment_status = $4::payment_status_enum, updated_at = now()
			WHERE tenant_id = $1 AND id = $2
		`, in.TenantID, in.InvoiceID, newPaid, payStatus); err != nil {
			return err
		}

		out, err = s.getInvoiceTx(ctx, tx, in.TenantID, in.InvoiceID)
		return err
	})
	return out, err
}

// ListInvoices returns sales invoices for a tenant (optionally filtered by FY).
func (s *Service) ListInvoices(ctx context.Context, tenantID uuid.UUID, fy string) ([]Invoice, error) {
	out := make([]Invoice, 0)
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT i.id, i.tenant_id, i.invoice_number, i.invoice_kind::text, i.supply_type::text,
			       i.party_id, p.legal_name, COALESCE(p.gstin, ''),
			       i.invoice_date::text, i.due_date::text, i.financial_year, COALESCE(i.place_of_supply_state, ''),
			       i.currency, i.fx_rate, COALESCE(i.lut_arn, ''), i.is_gst_inclusive,
			       i.subtotal_foreign, i.subtotal_inr, i.cgst_inr, i.sgst_inr, i.igst_inr,
			       i.total_foreign, i.total_inr, i.amount_paid_inr,
			       i.status::text, i.payment_status::text, COALESCE(i.irn, ''), COALESCE(i.ack_no, ''),
			       COALESCE(i.public_share_token, ''),
			       i.notes, i.voucher_id, COALESCE(tp.upi_id, ''), i.created_at
			FROM invoices i
			JOIN parties p ON p.id = i.party_id
			LEFT JOIN tenant_profiles tp ON tp.tenant_id = i.tenant_id
			WHERE i.tenant_id = $1
			  AND ($2 = '' OR i.financial_year = $2)
			ORDER BY i.invoice_date DESC, i.created_at DESC
			LIMIT 200
		`, tenantID, strings.TrimSpace(fy))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var inv Invoice
			if err := rows.Scan(
				&inv.ID, &inv.TenantID, &inv.InvoiceNumber, &inv.InvoiceKind, &inv.SupplyType,
				&inv.PartyID, &inv.PartyName, &inv.PartyGSTIN,
				&inv.InvoiceDate, &inv.DueDate, &inv.FinancialYear, &inv.PlaceOfSupplyState,
				&inv.Currency, &inv.FxRate, &inv.LUTARN, &inv.IsGSTInclusive,
				&inv.SubtotalForeign, &inv.SubtotalINR, &inv.CGSTINR, &inv.SGSTINR, &inv.IGSTINR,
				&inv.TotalForeign, &inv.TotalINR, &inv.AmountPaidINR,
				&inv.Status, &inv.PaymentStatus, &inv.IRN, &inv.AckNo, &inv.PublicShareToken,
				&inv.Notes, &inv.VoucherID, &inv.UPIID, &inv.CreatedAt,
			); err != nil {
				return err
			}
			out = append(out, inv)
		}
		return rows.Err()
	})
	return out, err
}

// GetInvoice loads a single invoice with all line items.
func (s *Service) GetInvoice(ctx context.Context, tenantID, invoiceID uuid.UUID) (Invoice, error) {
	var out Invoice
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		var err error
		out, err = s.getInvoiceTx(ctx, tx, tenantID, invoiceID)
		return err
	})
	return out, err
}

func (s *Service) getInvoiceTx(ctx context.Context, tx pgx.Tx, tenantID, invoiceID uuid.UUID) (Invoice, error) {
	var inv Invoice
	err := tx.QueryRow(ctx, `
		SELECT i.id, i.tenant_id, i.invoice_number, i.invoice_kind::text, i.supply_type::text,
		       i.party_id, p.legal_name, COALESCE(p.gstin, ''),
		       i.invoice_date::text, i.due_date::text, i.financial_year, COALESCE(i.place_of_supply_state, ''),
		       i.currency, i.fx_rate, COALESCE(i.lut_arn, ''), i.is_gst_inclusive,
		       i.subtotal_foreign, i.subtotal_inr, i.cgst_inr, i.sgst_inr, i.igst_inr,
		       i.total_foreign, i.total_inr, i.amount_paid_inr,
		       i.status::text, i.payment_status::text, COALESCE(i.irn, ''), COALESCE(i.ack_no, ''),
		       COALESCE(i.public_share_token, ''),
		       i.notes, i.voucher_id, COALESCE(tp.upi_id, ''), i.created_at
		FROM invoices i
		JOIN parties p ON p.id = i.party_id
		LEFT JOIN tenant_profiles tp ON tp.tenant_id = i.tenant_id
		WHERE i.tenant_id = $1 AND i.id = $2
	`, tenantID, invoiceID).Scan(
		&inv.ID, &inv.TenantID, &inv.InvoiceNumber, &inv.InvoiceKind, &inv.SupplyType,
		&inv.PartyID, &inv.PartyName, &inv.PartyGSTIN,
		&inv.InvoiceDate, &inv.DueDate, &inv.FinancialYear, &inv.PlaceOfSupplyState,
		&inv.Currency, &inv.FxRate, &inv.LUTARN, &inv.IsGSTInclusive,
		&inv.SubtotalForeign, &inv.SubtotalINR, &inv.CGSTINR, &inv.SGSTINR, &inv.IGSTINR,
		&inv.TotalForeign, &inv.TotalINR, &inv.AmountPaidINR,
		&inv.Status, &inv.PaymentStatus, &inv.IRN, &inv.AckNo, &inv.PublicShareToken,
		&inv.Notes, &inv.VoucherID, &inv.UPIID, &inv.CreatedAt,
	)
	if err != nil {
		return Invoice{}, err
	}
	rows, err := tx.Query(ctx, `
		SELECT id, line_no, item_id, description, hsn_sac_code, quantity,
		       unit_price_foreign, discount_pct, taxable_inr, gst_rate,
		       cgst_inr, sgst_inr, igst_inr, line_total_inr, account_id
		FROM invoice_lines
		WHERE tenant_id = $1 AND invoice_id = $2
		ORDER BY line_no ASC
	`, tenantID, invoiceID)
	if err != nil {
		return Invoice{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var l InvoiceLine
		if err := rows.Scan(
			&l.ID, &l.LineNo, &l.ItemID, &l.Description, &l.HSNSACCode, &l.Quantity,
			&l.UnitPriceForeign, &l.DiscountPct, &l.TaxableINR, &l.GSTRate,
			&l.CGSTINR, &l.SGSTINR, &l.IGSTINR, &l.LineTotalINR, &l.AccountID,
		); err != nil {
			return Invoice{}, err
		}
		inv.Lines = append(inv.Lines, l)
	}
	return inv, rows.Err()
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

func nullIfEmpty(s string) *string {
	t := strings.TrimSpace(s)
	if t == "" {
		return nil
	}
	return &t
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
