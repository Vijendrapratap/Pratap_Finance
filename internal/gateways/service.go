package gateways

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/vijendrapratap/finos/internal/expenses"
	"github.com/vijendrapratap/finos/internal/invoicing"
	"github.com/vijendrapratap/finos/internal/ledger"
	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
)

// BankAccount represents a linked bank current account or FX payment gateway (Skydo, Wise, PayPal).
type BankAccount struct {
	ID                  uuid.UUID `json:"id"`
	TenantID            uuid.UUID `json:"tenant_id"`
	AccountID           uuid.UUID `json:"account_id"`
	AccountCode         string    `json:"account_code"`
	ProviderName        string    `json:"provider_name"`
	AccountLabel        string    `json:"account_label"`
	AccountNumberMasked string    `json:"account_number_masked"`
	IFSCOrSwift         string    `json:"ifsc_or_swift"`
	Currency            string    `json:"currency"`
	IsGateway           bool      `json:"is_gateway"`
}

// MatchCandidate is a deterministic suggestion linking a bank line to an open invoice or bill.
type MatchCandidate struct {
	EntityType string          `json:"entity_type"` // INVOICE or BILL
	EntityID   uuid.UUID       `json:"entity_id"`
	DocNumber  string          `json:"doc_number"`
	PartyName  string          `json:"party_name"`
	OpenINR    decimal.Decimal `json:"open_inr"`
	Confidence string          `json:"confidence"` // HIGH or MEDIUM
	Reason     string          `json:"reason"`
}

// BankTransaction represents one imported bank or gateway statement line.
type BankTransaction struct {
	ID                uuid.UUID        `json:"id"`
	BankAccountID     uuid.UUID        `json:"bank_account_id"`
	ProviderName      string           `json:"provider_name"`
	LedgerAccountID   uuid.UUID        `json:"ledger_account_id"`
	TxDate            string           `json:"tx_date"`
	Description       string           `json:"description"`
	ReferenceNo       string           `json:"reference_no"`
	DebitINR          decimal.Decimal  `json:"debit_inr"`
	CreditINR         decimal.Decimal  `json:"credit_inr"`
	ForeignAmount     decimal.Decimal  `json:"foreign_amount"`
	Currency          string           `json:"currency"`
	GatewayFeeINR     decimal.Decimal  `json:"gateway_fee_inr"`
	Status            string           `json:"status"`
	MatchedEntityType string           `json:"matched_entity_type,omitempty"`
	MatchedEntityID   *uuid.UUID       `json:"matched_entity_id,omitempty"`
	VoucherID         *uuid.UUID       `json:"voucher_id,omitempty"`
	Suggestions       []MatchCandidate `json:"suggestions,omitempty"`
}

// ReconcileInput resolves an UNMATCHED bank transaction into the double-entry ledger.
type ReconcileInput struct {
	TenantID         uuid.UUID       `json:"-"`
	ActorID          uuid.UUID       `json:"-"`
	ActorRole        string          `json:"-"`
	TransactionID    uuid.UUID       `json:"-"`
	MatchType        string          `json:"match_type"` // INVOICE, BILL, EXPENSE_ACCOUNT, IGNORE
	TargetID         *uuid.UUID      `json:"target_id,omitempty"`
	ExpenseAccountID *uuid.UUID      `json:"expense_account_id,omitempty"`
	GatewayFeeINR    decimal.Decimal `json:"gateway_fee_inr,omitempty"`
	Narration        string          `json:"narration,omitempty"`
}

// Service manages bank/gateway accounts, CSV statement ingestion, and smart reconciliation.
type Service struct {
	pool      *pgxpool.Pool
	ledger    *ledger.Service
	invoicing *invoicing.Service
	expenses  *expenses.Service
}

// NewService constructs a banking/gateways Service.
func NewService(pool *pgxpool.Pool, l *ledger.Service, inv *invoicing.Service, exp *expenses.Service) *Service {
	return &Service{pool: pool, ledger: l, invoicing: inv, expenses: exp}
}

// CreateBankAccount registers a bank or gateway clearing account.
func (s *Service) CreateBankAccount(ctx context.Context, tenantID, actorID uuid.UUID, actorRole string, in BankAccount) (BankAccount, error) {
	if strings.TrimSpace(in.ProviderName) == "" || strings.TrimSpace(in.AccountLabel) == "" {
		return BankAccount{}, errors.New("provider_name and account_label are required")
	}
	if strings.TrimSpace(in.Currency) == "" {
		in.Currency = "INR"
	}
	var out BankAccount
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		accID := in.AccountID
		if accID == uuid.Nil {
			code := "1010"
			if in.IsGateway {
				code = "1023"
			}
			if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE tenant_id = $1 AND code = $2`, tenantID, code).Scan(&accID); err != nil {
				return fmt.Errorf("default ledger account %s not found: %w", code, err)
			}
		}
		var code string
		if err := tx.QueryRow(ctx, `SELECT code FROM accounts WHERE tenant_id = $1 AND id = $2`, tenantID, accID).Scan(&code); err != nil {
			return fmt.Errorf("invalid account_id: %w", err)
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO bank_accounts (
				tenant_id, account_id, provider_name, account_label,
				account_number_masked, ifsc_or_swift, currency, is_gateway
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			RETURNING id, tenant_id, account_id, provider_name, account_label,
			          account_number_masked, ifsc_or_swift, currency, is_gateway
		`,
			tenantID, accID, strings.TrimSpace(in.ProviderName), strings.TrimSpace(in.AccountLabel),
			strings.TrimSpace(in.AccountNumberMasked), strings.TrimSpace(in.IFSCOrSwift),
			strings.ToUpper(strings.TrimSpace(in.Currency)), in.IsGateway,
		).Scan(
			&out.ID, &out.TenantID, &out.AccountID, &out.ProviderName, &out.AccountLabel,
			&out.AccountNumberMasked, &out.IFSCOrSwift, &out.Currency, &out.IsGateway,
		)
		out.AccountCode = code
		return err
	})
	return out, err
}

// ListBankAccounts lists active bank and gateway accounts for a tenant.
func (s *Service) ListBankAccounts(ctx context.Context, tenantID uuid.UUID) ([]BankAccount, error) {
	out := make([]BankAccount, 0)
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT ba.id, ba.tenant_id, ba.account_id, a.code, ba.provider_name, ba.account_label,
			       ba.account_number_masked, ba.ifsc_or_swift, ba.currency, ba.is_gateway
			FROM bank_accounts ba
			JOIN accounts a ON a.id = ba.account_id
			WHERE ba.tenant_id = $1 AND ba.active = TRUE
			ORDER BY ba.is_gateway ASC, ba.provider_name ASC
		`, tenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var b BankAccount
			if err := rows.Scan(
				&b.ID, &b.TenantID, &b.AccountID, &b.AccountCode, &b.ProviderName, &b.AccountLabel,
				&b.AccountNumberMasked, &b.IFSCOrSwift, &b.Currency, &b.IsGateway,
			); err != nil {
				return err
			}
			out = append(out, b)
		}
		return rows.Err()
	})
	return out, err
}

// ImportCSVStatement parses bank or gateway CSV rows (date,description,reference,debit,credit[,fee,currency,foreign_amount]).
func (s *Service) ImportCSVStatement(ctx context.Context, tenantID, actorID uuid.UUID, actorRole string, bankAccountID uuid.UUID, raw []byte) ([]BankTransaction, error) {
	r := csv.NewReader(bytes.NewReader(raw))
	r.TrimLeadingSpace = true
	r.FieldsPerRecord = -1

	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("read CSV header: %w", err)
	}
	colIdx := make(map[string]int)
	for i, h := range header {
		colIdx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	pick := func(row []string, keys ...string) string {
		for _, k := range keys {
			if idx, ok := colIdx[k]; ok && idx < len(row) {
				return strings.TrimSpace(row[idx])
			}
		}
		return ""
	}

	imported := make([]BankTransaction, 0)
	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		var provider string
		var ledgerAccID uuid.UUID
		if err := tx.QueryRow(ctx, `
			SELECT provider_name, account_id FROM bank_accounts WHERE tenant_id = $1 AND id = $2
		`, tenantID, bankAccountID).Scan(&provider, &ledgerAccID); err != nil {
			return fmt.Errorf("bank_account_id not found: %w", err)
		}

		for {
			row, err := r.Read()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return fmt.Errorf("parse CSV row: %w", err)
			}
			if len(row) == 0 {
				continue
			}

			dateStr := pick(row, "date", "tx_date", "transaction_date", "value_date")
			txDate, ok := parseFlexibleDate(dateStr)
			if !ok {
				return fmt.Errorf("invalid date %q in CSV", dateStr)
			}
			desc := pick(row, "description", "narration", "particulars", "memo")
			if desc == "" {
				desc = "Bank entry"
			}
			ref := pick(row, "reference", "reference_no", "utr", "ref")
			debit := parseMoneyOrZero(pick(row, "debit", "debit_inr", "withdrawal"))
			credit := parseMoneyOrZero(pick(row, "credit", "credit_inr", "deposit"))
			if (debit.IsPositive() && credit.IsPositive()) || (!debit.IsPositive() && !credit.IsPositive()) {
				return fmt.Errorf("row %q must have either positive debit or positive credit", desc)
			}
			fee := parseMoneyOrZero(pick(row, "fee", "gateway_fee", "gateway_fee_inr"))
			curr := strings.ToUpper(pick(row, "currency"))
			if curr == "" {
				curr = "INR"
			}
			foreignAmt := parseMoneyOrZero(pick(row, "foreign_amount"))

			var bt BankTransaction
			err = tx.QueryRow(ctx, `
				INSERT INTO bank_transactions (
					tenant_id, bank_account_id, tx_date, description, reference_no,
					debit_inr, credit_inr, foreign_amount, currency, gateway_fee_inr, status
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 'UNMATCHED')
				RETURNING id, bank_account_id, tx_date::text, description, reference_no,
				          debit_inr, credit_inr, foreign_amount, currency, gateway_fee_inr, status::text
			`, tenantID, bankAccountID, txDate, desc, ref, debit, credit, foreignAmt, curr, fee).Scan(
				&bt.ID, &bt.BankAccountID, &bt.TxDate, &bt.Description, &bt.ReferenceNo,
				&bt.DebitINR, &bt.CreditINR, &bt.ForeignAmount, &bt.Currency, &bt.GatewayFeeINR, &bt.Status,
			)
			if err != nil {
				return fmt.Errorf("insert bank transaction: %w", err)
			}
			bt.ProviderName = provider
			bt.LedgerAccountID = ledgerAccID
			imported = append(imported, bt)
		}
		return nil
	})
	return imported, err
}

// ListTransactions returns bank transactions enriched with deterministic match suggestions for UNMATCHED rows.
func (s *Service) ListTransactions(ctx context.Context, tenantID uuid.UUID, status string) ([]BankTransaction, error) {
	out := make([]BankTransaction, 0)
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT bt.id, bt.bank_account_id, ba.provider_name, ba.account_id,
			       bt.tx_date::text, bt.description, bt.reference_no,
			       bt.debit_inr, bt.credit_inr, bt.foreign_amount, bt.currency, bt.gateway_fee_inr,
			       bt.status::text, COALESCE(bt.matched_entity_type, ''), bt.matched_entity_id, bt.voucher_id
			FROM bank_transactions bt
			JOIN bank_accounts ba ON ba.id = bt.bank_account_id
			WHERE bt.tenant_id = $1
			  AND ($2 = '' OR bt.status::text = $2)
			ORDER BY bt.tx_date DESC, bt.created_at DESC
			LIMIT 200
		`, tenantID, strings.ToUpper(strings.TrimSpace(status)))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var bt BankTransaction
			if err := rows.Scan(
				&bt.ID, &bt.BankAccountID, &bt.ProviderName, &bt.LedgerAccountID,
				&bt.TxDate, &bt.Description, &bt.ReferenceNo,
				&bt.DebitINR, &bt.CreditINR, &bt.ForeignAmount, &bt.Currency, &bt.GatewayFeeINR,
				&bt.Status, &bt.MatchedEntityType, &bt.MatchedEntityID, &bt.VoucherID,
			); err != nil {
				return err
			}
			out = append(out, bt)
		}
		if err := rows.Err(); err != nil {
			return err
		}

		// Load open invoices and bills once to compute smart match suggestions
		type openDoc struct {
			id      uuid.UUID
			docNo   string
			party   string
			openINR decimal.Decimal
		}
		var openInvoices, openBills []openDoc

		invRows, err := tx.Query(ctx, `
			SELECT i.id, i.invoice_number, p.legal_name, (i.total_inr - i.amount_paid_inr)::numeric(19,4)
			FROM invoices i
			JOIN parties p ON p.id = i.party_id
			WHERE i.tenant_id = $1 AND i.status = 'POSTED' AND i.payment_status <> 'PAID'
		`, tenantID)
		if err == nil {
			for invRows.Next() {
				var d openDoc
				if invRows.Scan(&d.id, &d.docNo, &d.party, &d.openINR) == nil {
					openInvoices = append(openInvoices, d)
				}
			}
			invRows.Close()
		}

		billRows, err := tx.Query(ctx, `
			SELECT b.id, b.bill_number, p.legal_name, (b.net_payable_inr - b.amount_paid_inr)::numeric(19,4)
			FROM bills b
			JOIN parties p ON p.id = b.party_id
			WHERE b.tenant_id = $1 AND b.status = 'POSTED' AND b.payment_status <> 'PAID'
		`, tenantID)
		if err == nil {
			for billRows.Next() {
				var d openDoc
				if billRows.Scan(&d.id, &d.docNo, &d.party, &d.openINR) == nil {
					openBills = append(openBills, d)
				}
			}
			billRows.Close()
		}

		for idx := range out {
			if out[idx].Status != "UNMATCHED" {
				continue
			}
			hay := strings.ToLower(out[idx].Description + " " + out[idx].ReferenceNo)
			if out[idx].CreditINR.IsPositive() {
				settled := out[idx].CreditINR.Add(out[idx].GatewayFeeINR)
				for _, inv := range openInvoices {
					diff := settled.Sub(inv.openINR).Abs()
					refMatch := strings.Contains(hay, strings.ToLower(inv.docNo)) || strings.Contains(hay, strings.ToLower(strings.Split(inv.party, " ")[0]))
					if diff.LessThanOrEqual(decimal.NewFromInt(500)) || refMatch {
						conf := "MEDIUM"
						reason := "Amount within ₹500 tolerance"
						if diff.LessThanOrEqual(decimal.NewFromInt(1)) || (refMatch && diff.LessThanOrEqual(decimal.NewFromInt(5000))) {
							conf = "HIGH"
							reason = "Exact settlement & reference/party match"
						}
						out[idx].Suggestions = append(out[idx].Suggestions, MatchCandidate{
							EntityType: "INVOICE", EntityID: inv.id, DocNumber: inv.docNo,
							PartyName: inv.party, OpenINR: inv.openINR, Confidence: conf, Reason: reason,
						})
					}
				}
			} else if out[idx].DebitINR.IsPositive() {
				for _, bill := range openBills {
					diff := out[idx].DebitINR.Sub(bill.openINR).Abs()
					refMatch := strings.Contains(hay, strings.ToLower(bill.docNo)) || strings.Contains(hay, strings.ToLower(strings.Split(bill.party, " ")[0]))
					if diff.LessThanOrEqual(decimal.NewFromInt(100)) || refMatch {
						conf := "MEDIUM"
						reason := "Amount near open vendor bill"
						if diff.LessThanOrEqual(decimal.NewFromInt(1)) || refMatch {
							conf = "HIGH"
							reason = "Exact vendor payable match"
						}
						out[idx].Suggestions = append(out[idx].Suggestions, MatchCandidate{
							EntityType: "BILL", EntityID: bill.id, DocNumber: bill.docNo,
							PartyName: bill.party, OpenINR: bill.openINR, Confidence: conf, Reason: reason,
						})
					}
				}
			}
		}
		return nil
	})
	return out, err
}

// ReconcileTransaction matches a bank line to an invoice, bill, or direct expense ledger entry.
func (s *Service) ReconcileTransaction(ctx context.Context, in ReconcileInput) (BankTransaction, error) {
	if in.TransactionID == uuid.Nil {
		return BankTransaction{}, errors.New("transaction_id is required")
	}
	matchType := strings.ToUpper(strings.TrimSpace(in.MatchType))

	var txDate time.Time
	var bankLedgerAccID uuid.UUID
	var desc, ref, status string
	var debitINR, creditINR, feeINR decimal.Decimal

	err := platformdb.WithTenantTx(ctx, s.pool, in.TenantID, in.ActorID, in.ActorRole, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT bt.tx_date, ba.account_id, bt.description, bt.reference_no,
			       bt.debit_inr, bt.credit_inr, bt.gateway_fee_inr, bt.status::text
			FROM bank_transactions bt
			JOIN bank_accounts ba ON ba.id = bt.bank_account_id
			WHERE bt.tenant_id = $1 AND bt.id = $2
			FOR UPDATE OF bt
		`, in.TenantID, in.TransactionID).Scan(
			&txDate, &bankLedgerAccID, &desc, &ref, &debitINR, &creditINR, &feeINR, &status,
		)
	})
	if err != nil {
		return BankTransaction{}, fmt.Errorf("load bank transaction: %w", err)
	}
	if status != "UNMATCHED" {
		return BankTransaction{}, fmt.Errorf("transaction is already %s", status)
	}
	if in.GatewayFeeINR.IsPositive() {
		feeINR = in.GatewayFeeINR
	}

	var matchedVoucherID *uuid.UUID
	switch matchType {
	case "IGNORE":
		// Mark ignored without ledger voucher
	case "INVOICE":
		if in.TargetID == nil || *in.TargetID == uuid.Nil {
			return BankTransaction{}, errors.New("target_id (invoice_id) required for INVOICE match")
		}
		if !creditINR.IsPositive() {
			return BankTransaction{}, errors.New("cannot match debit outflow to a sales invoice")
		}
		fxGainLoss := decimal.Zero
		if targetInv, getErr := s.invoicing.GetInvoice(ctx, in.TenantID, *in.TargetID); getErr == nil && targetInv.Currency != "INR" {
			remaining := targetInv.TotalINR.Sub(targetInv.AmountPaidINR)
			diff := creditINR.Add(feeINR).Sub(remaining)
			if remaining.IsPositive() && diff.Abs().LessThanOrEqual(remaining.Mul(decimal.RequireFromString("0.20"))) {
				fxGainLoss = diff
			}
		}
		inv, err := s.invoicing.RecordReceipt(ctx, invoicing.RecordReceiptInput{
			TenantID: in.TenantID, ActorID: in.ActorID, ActorRole: in.ActorRole,
			InvoiceID: *in.TargetID, ReceiptDate: txDate, BankAccountID: bankLedgerAccID,
			AmountINR: creditINR, GatewayFeeINR: feeINR, FXGainLossINR: fxGainLoss, Reference: ref,
		})
		if err != nil {
			return BankTransaction{}, err
		}
		matchedVoucherID = inv.VoucherID
	case "BILL":
		if in.TargetID == nil || *in.TargetID == uuid.Nil {
			return BankTransaction{}, errors.New("target_id (bill_id) required for BILL match")
		}
		if !debitINR.IsPositive() {
			return BankTransaction{}, errors.New("cannot match credit inflow to a vendor bill")
		}
		bill, err := s.expenses.RecordPayment(ctx, expenses.RecordBillPaymentInput{
			TenantID: in.TenantID, ActorID: in.ActorID, ActorRole: in.ActorRole,
			BillID: *in.TargetID, PaymentDate: txDate, BankAccountID: bankLedgerAccID,
			AmountINR: debitINR, Reference: ref,
		})
		if err != nil {
			return BankTransaction{}, err
		}
		matchedVoucherID = bill.VoucherID
	case "EXPENSE_ACCOUNT":
		if in.ExpenseAccountID == nil || *in.ExpenseAccountID == uuid.Nil {
			return BankTransaction{}, errors.New("expense_account_id is required")
		}
		amt := debitINR
		vType := "PAYMENT"
		var entries []ledger.VoucherEntryInput
		narr := strings.TrimSpace(in.Narration)
		if narr == "" {
			narr = desc
		}
		if creditINR.IsPositive() {
			amt = creditINR
			vType = "RECEIPT"
			entries = []ledger.VoucherEntryInput{
				{AccountID: bankLedgerAccID, DebitINR: amt, Currency: "INR", Narration: narr},
				{AccountID: *in.ExpenseAccountID, CreditINR: amt, Currency: "INR", Narration: narr},
			}
		} else {
			entries = []ledger.VoucherEntryInput{
				{AccountID: *in.ExpenseAccountID, DebitINR: amt, Currency: "INR", Narration: narr},
				{AccountID: bankLedgerAccID, CreditINR: amt, Currency: "INR", Narration: narr},
			}
		}
		var vID uuid.UUID
		err := platformdb.WithTenantTx(ctx, s.pool, in.TenantID, in.ActorID, in.ActorRole, func(tx pgx.Tx) error {
			vNo, err := ledger.NextDocNumberTx(ctx, tx, in.TenantID, platformdb.IndianFY(txDate), "RECON", "REC")
			if err != nil {
				return err
			}
			v, err := s.ledger.PostVoucherTx(ctx, tx, ledger.PostVoucherRequest{
				TenantID: in.TenantID, ActorID: in.ActorID, ActorRole: in.ActorRole,
				VoucherNumber: vNo, VoucherType: vType, VoucherDate: txDate,
				Narration: narr, ReferenceType: "BANK_TX", ReferenceID: &in.TransactionID, Entries: entries,
			})
			if err != nil {
				return err
			}
			vID = v.ID
			return nil
		})
		if err != nil {
			return BankTransaction{}, err
		}
		matchedVoucherID = &vID
	default:
		return BankTransaction{}, fmt.Errorf("unsupported match_type %q", matchType)
	}

	var out BankTransaction
	newStatus := "MATCHED"
	if matchType == "IGNORE" {
		newStatus = "IGNORED"
	}
	err = platformdb.WithTenantTx(ctx, s.pool, in.TenantID, in.ActorID, in.ActorRole, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			UPDATE bank_transactions
			SET status = $3::bank_tx_status_enum,
			    matched_entity_type = $4,
			    matched_entity_id = $5,
			    voucher_id = COALESCE($6, voucher_id),
			    updated_at = now()
			WHERE tenant_id = $1 AND id = $2
			RETURNING id, bank_account_id, tx_date::text, description, reference_no,
			          debit_inr, credit_inr, foreign_amount, currency, gateway_fee_inr,
			          status::text, COALESCE(matched_entity_type, ''), matched_entity_id, voucher_id
		`, in.TenantID, in.TransactionID, newStatus, matchType, in.TargetID, matchedVoucherID).Scan(
			&out.ID, &out.BankAccountID, &out.TxDate, &out.Description, &out.ReferenceNo,
			&out.DebitINR, &out.CreditINR, &out.ForeignAmount, &out.Currency, &out.GatewayFeeINR,
			&out.Status, &out.MatchedEntityType, &out.MatchedEntityID, &out.VoucherID,
		)
	})
	return out, err
}

func parseFlexibleDate(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	for _, layout := range []string{"2006-01-02", "02-01-2006", "02/01/2006", "2006/01/02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func parseMoneyOrZero(raw string) decimal.Decimal {
	clean := strings.ReplaceAll(strings.TrimSpace(raw), ",", "")
	if clean == "" {
		return decimal.Zero
	}
	d, err := decimal.NewFromString(clean)
	if err != nil || d.IsNegative() {
		return decimal.Zero
	}
	return d.Round(2)
}
