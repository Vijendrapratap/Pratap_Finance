package ledger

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
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/vijendrapratap/finos/internal/ledger/db"
	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
)

// Service provides deterministic double-entry accounting, reporting, and MCA audit verification.
type Service struct {
	pool *pgxpool.Pool
}

// NewService constructs a ledger Service backed by pgxpool.Pool.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// VoucherEntryInput represents one debit or credit line of a voucher.
type VoucherEntryInput struct {
	AccountID     uuid.UUID       `json:"account_id"`
	PartyID       *uuid.UUID      `json:"party_id,omitempty"`
	DebitINR      decimal.Decimal `json:"debit_inr"`
	CreditINR     decimal.Decimal `json:"credit_inr"`
	Currency      string          `json:"currency,omitempty"`
	ForeignAmount decimal.Decimal `json:"foreign_amount,omitempty"`
	FxRate        decimal.Decimal `json:"fx_rate,omitempty"`
	Narration     string          `json:"narration,omitempty"`
}

// PostVoucherRequest specifies a double-entry voucher to validate and post.
type PostVoucherRequest struct {
	TenantID          uuid.UUID           `json:"-"`
	ActorID           uuid.UUID           `json:"-"`
	ActorRole         string              `json:"-"`
	VoucherNumber     string              `json:"voucher_number"`
	VoucherType       string              `json:"voucher_type"`
	VoucherDate       time.Time           `json:"voucher_date"`
	Narration         string              `json:"narration"`
	ReferenceType     string              `json:"reference_type,omitempty"`
	ReferenceID       *uuid.UUID          `json:"reference_id,omitempty"`
	ReversedVoucherID *uuid.UUID          `json:"reversed_voucher_id,omitempty"`
	Entries           []VoucherEntryInput `json:"entries"`
}

// ReverseVoucherRequest specifies a posted voucher to reverse cleanly.
type ReverseVoucherRequest struct {
	TenantID          uuid.UUID
	ActorID           uuid.UUID
	ActorRole         string
	OriginalVoucherID uuid.UUID
	ReversalDate      time.Time
	Reason            string
}

// CreatePartyInput defines master data for creating a customer or vendor party.
type CreatePartyInput struct {
	TenantID         uuid.UUID       `json:"-"`
	ActorID          uuid.UUID       `json:"-"`
	ActorRole        string          `json:"-"`
	PartyType        string          `json:"party_type"`
	LegalName        string          `json:"legal_name"`
	DisplayName      string          `json:"display_name,omitempty"`
	IsForeign        bool            `json:"is_foreign"`
	CountryCode      string          `json:"country_code"`
	Currency         string          `json:"currency"`
	GSTIN            string          `json:"gstin,omitempty"`
	StateCode        string          `json:"state_code,omitempty"`
	PAN              string          `json:"pan,omitempty"`
	PANEnc           []byte          `json:"-"`
	PANHash          string          `json:"-"`
	PANEntityType    string          `json:"-"`
	IsMSME           bool            `json:"is_msme"`
	UdyamNumber      string          `json:"udyam_number,omitempty"`
	MSMECreditDays   int16           `json:"msme_credit_days,omitempty"`
	TaxIDForeign     string          `json:"tax_id_foreign,omitempty"`
	PaymentTermsDays int16           `json:"payment_terms_days,omitempty"`
	Email            string          `json:"email,omitempty"`
	Phone            string          `json:"phone,omitempty"`
	AddressJSON      json.RawMessage `json:"address_jsonb,omitempty"`
}

// AuditVerificationReport summarizes cryptographic verification of the MCA Rule 3(1) audit chain.
type AuditVerificationReport struct {
	TenantID         uuid.UUID `json:"tenant_id"`
	FinancialYear    string    `json:"financial_year,omitempty"`
	Valid            bool      `json:"valid"`
	TotalChecked     int64     `json:"total_checked"`
	FYRecordsChecked int64     `json:"fy_records_checked"`
	FirstSeq         int64     `json:"first_seq"`
	LastSeq          int64     `json:"last_seq"`
	HeadHash         string    `json:"head_hash"`
	FailureSeq       int64     `json:"failure_seq,omitempty"`
	FailureReason    string    `json:"failure_reason,omitempty"`
}

// PostVoucher validates, creates, and posts an immutable double-entry voucher inside an RLS transaction.
func (s *Service) PostVoucher(ctx context.Context, req PostVoucherRequest) (db.Voucher, error) {
	var out db.Voucher
	err := platformdb.WithTenantTx(ctx, s.pool, req.TenantID, req.ActorID, req.ActorRole, func(tx pgx.Tx) error {
		var err error
		out, err = s.PostVoucherTx(ctx, tx, req)
		return err
	})
	return out, err
}

// PostVoucherTx posts a voucher within an existing tenant-scoped pgx.Tx.
func (s *Service) PostVoucherTx(ctx context.Context, tx pgx.Tx, req PostVoucherRequest) (db.Voucher, error) {
	if req.TenantID == uuid.Nil {
		return db.Voucher{}, errors.New("tenant_id is required")
	}
	if strings.TrimSpace(req.VoucherNumber) == "" {
		return db.Voucher{}, errors.New("voucher_number is required")
	}
	if strings.TrimSpace(req.Narration) == "" {
		return db.Voucher{}, errors.New("narration is required")
	}
	if len(req.Entries) < 2 {
		return db.Voucher{}, errors.New("double-entry voucher requires at least 2 entries")
	}

	totalDebit := decimal.Zero
	totalCredit := decimal.Zero
	for i, e := range req.Entries {
		if e.AccountID == uuid.Nil {
			return db.Voucher{}, fmt.Errorf("entry %d: account_id is required", i+1)
		}
		if e.DebitINR.IsNegative() || e.CreditINR.IsNegative() {
			return db.Voucher{}, fmt.Errorf("entry %d: amounts cannot be negative", i+1)
		}
		hasDebit := e.DebitINR.GreaterThan(decimal.Zero)
		hasCredit := e.CreditINR.GreaterThan(decimal.Zero)
		if hasDebit == hasCredit {
			return db.Voucher{}, fmt.Errorf("entry %d: must specify either positive debit_inr or positive credit_inr", i+1)
		}
		totalDebit = totalDebit.Add(e.DebitINR)
		totalCredit = totalCredit.Add(e.CreditINR)
	}
	if !totalDebit.Equal(totalCredit) || !totalDebit.GreaterThan(decimal.Zero) {
		return db.Voucher{}, fmt.Errorf("unbalanced voucher: debit=%s credit=%s", totalDebit.StringFixed(4), totalCredit.StringFixed(4))
	}

	fy := platformdb.IndianFY(req.VoucherDate)
	q := db.New(tx)

	voucherID := uuid.New()
	draft, err := q.CreateDraftVoucher(ctx, db.CreateDraftVoucherParams{
		ID:                voucherID,
		TenantID:          req.TenantID,
		VoucherNumber:     strings.TrimSpace(req.VoucherNumber),
		VoucherType:       db.VoucherTypeEnum(req.VoucherType),
		VoucherDate:       req.VoucherDate,
		FinancialYear:     fy,
		Narration:         strings.TrimSpace(req.Narration),
		ReferenceType:     nullableText(req.ReferenceType),
		ReferenceID:       nullableUUID(req.ReferenceID),
		ReversedVoucherID: nullableUUID(req.ReversedVoucherID),
		CreatedBy:         nullableUUIDVal(req.ActorID),
	})
	if err != nil {
		return db.Voucher{}, fmt.Errorf("create draft voucher: %w", err)
	}

	for idx, e := range req.Entries {
		ccy := strings.ToUpper(strings.TrimSpace(e.Currency))
		if ccy == "" {
			ccy = "INR"
		}
		fx := e.FxRate
		if !fx.GreaterThan(decimal.Zero) {
			fx = decimal.NewFromInt(1)
		}

		_, err := q.InsertLedgerEntry(ctx, db.InsertLedgerEntryParams{
			ID:            uuid.New(),
			TenantID:      req.TenantID,
			VoucherID:     draft.ID,
			LineNo:        int32(idx + 1),
			AccountID:     e.AccountID,
			PartyID:       nullableUUID(e.PartyID),
			DebitInr:      e.DebitINR,
			CreditInr:     e.CreditINR,
			Currency:      ccy,
			ForeignAmount: e.ForeignAmount,
			FxRate:        fx,
			Narration:     nullableText(e.Narration),
		})
		if err != nil {
			return db.Voucher{}, fmt.Errorf("insert ledger entry %d: %w", idx+1, err)
		}
	}

	posted, err := q.MarkVoucherPosted(ctx, db.MarkVoucherPostedParams{
		ID:       draft.ID,
		PostedBy: nullableUUIDVal(req.ActorID),
		TenantID: req.TenantID,
	})
	if err != nil {
		return db.Voucher{}, fmt.Errorf("post voucher: %w", err)
	}
	return posted, nil
}

// ReverseVoucher creates and posts an offsetting REVERSAL voucher and marks the original REVERSED.
func (s *Service) ReverseVoucher(ctx context.Context, req ReverseVoucherRequest) (db.Voucher, error) {
	var out db.Voucher
	err := platformdb.WithTenantTx(ctx, s.pool, req.TenantID, req.ActorID, req.ActorRole, func(tx pgx.Tx) error {
		var err error
		out, err = s.ReverseVoucherTx(ctx, tx, req)
		return err
	})
	return out, err
}

// ReverseVoucherTx reverses a posted voucher inside an existing transaction.
func (s *Service) ReverseVoucherTx(ctx context.Context, tx pgx.Tx, req ReverseVoucherRequest) (db.Voucher, error) {
	q := db.New(tx)
	orig, err := q.GetVoucherByID(ctx, db.GetVoucherByIDParams{
		TenantID: req.TenantID,
		ID:       req.OriginalVoucherID,
	})
	if err != nil {
		return db.Voucher{}, fmt.Errorf("load original voucher: %w", err)
	}
	if orig.Status != db.VoucherStatusEnumPOSTED {
		return db.Voucher{}, fmt.Errorf("only POSTED vouchers can be reversed (status=%s)", orig.Status)
	}

	entries, err := q.ListLedgerEntriesByVoucher(ctx, db.ListLedgerEntriesByVoucherParams{
		TenantID:  req.TenantID,
		VoucherID: orig.ID,
	})
	if err != nil {
		return db.Voucher{}, fmt.Errorf("load original entries: %w", err)
	}

	revEntries := make([]VoucherEntryInput, 0, len(entries))
	for _, e := range entries {
		var partyPtr *uuid.UUID
		if e.PartyID.Valid {
			p := uuid.UUID(e.PartyID.Bytes)
			partyPtr = &p
		}
		revEntries = append(revEntries, VoucherEntryInput{
			AccountID:     e.AccountID,
			PartyID:       partyPtr,
			DebitINR:      e.CreditInr,
			CreditINR:     e.DebitInr,
			Currency:      e.Currency,
			ForeignAmount: e.ForeignAmount,
			FxRate:        e.FxRate,
			Narration:     "Reversal: " + e.Narration.String,
		})
	}

	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "Statutory reversal"
	}

	rev, err := s.PostVoucherTx(ctx, tx, PostVoucherRequest{
		TenantID:          req.TenantID,
		ActorID:           req.ActorID,
		ActorRole:         req.ActorRole,
		VoucherNumber:     fmt.Sprintf("REV/%s", orig.VoucherNumber),
		VoucherType:       string(db.VoucherTypeEnumREVERSAL),
		VoucherDate:       req.ReversalDate,
		Narration:         fmt.Sprintf("Reversal of %s: %s", orig.VoucherNumber, reason),
		ReferenceType:     "VOUCHER_REVERSAL",
		ReferenceID:       &orig.ID,
		ReversedVoucherID: &orig.ID,
		Entries:           revEntries,
	})
	if err != nil {
		return db.Voucher{}, err
	}

	if _, err := q.MarkVoucherReversed(ctx, db.MarkVoucherReversedParams{
		ID:       orig.ID,
		TenantID: req.TenantID,
	}); err != nil {
		return db.Voucher{}, fmt.Errorf("mark original voucher reversed: %w", err)
	}
	return rev, nil
}

// CreateParty creates a customer or vendor master inside a tenant RLS transaction.
func (s *Service) CreateParty(ctx context.Context, in CreatePartyInput) (db.Party, error) {
	if strings.TrimSpace(in.LegalName) == "" {
		return db.Party{}, errors.New("legal_name is required")
	}
	if in.PartyType == "" {
		in.PartyType = string(db.PartyTypeEnumBOTH)
	}
	if in.CountryCode == "" {
		in.CountryCode = "IN"
	}
	if in.Currency == "" {
		in.Currency = "INR"
	}
	if in.MSMECreditDays == 0 {
		in.MSMECreditDays = 45
	}
	if in.PaymentTermsDays == 0 {
		in.PaymentTermsDays = 30
	}
	addr := in.AddressJSON
	if len(addr) == 0 {
		addr = json.RawMessage(`{}`)
	}

	var out db.Party
	err := platformdb.WithTenantTx(ctx, s.pool, in.TenantID, in.ActorID, in.ActorRole, func(tx pgx.Tx) error {
		var err error
		out, err = db.New(tx).CreateParty(ctx, db.CreatePartyParams{
			TenantID:         in.TenantID,
			PartyType:        db.PartyTypeEnum(in.PartyType),
			LegalName:        strings.TrimSpace(in.LegalName),
			DisplayName:      nullableText(in.DisplayName),
			IsForeign:        in.IsForeign,
			CountryCode:      strings.ToUpper(in.CountryCode),
			Currency:         strings.ToUpper(in.Currency),
			Gstin:            nullableText(strings.ToUpper(in.GSTIN)),
			StateCode:        nullableText(in.StateCode),
			PanEnc:           in.PANEnc,
			PanHash:          nullableText(in.PANHash),
			PanEntityType:    nullableText(in.PANEntityType),
			IsMsme:           in.IsMSME,
			UdyamNumber:      nullableText(strings.ToUpper(in.UdyamNumber)),
			MsmeCreditDays:   in.MSMECreditDays,
			TaxIDForeign:     nullableText(in.TaxIDForeign),
			PaymentTermsDays: in.PaymentTermsDays,
			Email:            nullableText(in.Email),
			Phone:            nullableText(in.Phone),
			AddressJsonb:     addr,
		})
		return err
	})
	return out, err
}

// ListAccounts returns active Chart of Accounts rows for the tenant.
func (s *Service) ListAccounts(ctx context.Context, tenantID uuid.UUID) ([]db.Account, error) {
	var rows []db.Account
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		var err error
		rows, err = db.New(tx).ListAccounts(ctx, tenantID)
		return err
	})
	return rows, err
}

// ListParties returns active party masters for the tenant.
func (s *Service) ListParties(ctx context.Context, tenantID uuid.UUID) ([]db.Party, error) {
	var rows []db.Party
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		var err error
		rows, err = db.New(tx).ListParties(ctx, tenantID)
		return err
	})
	return rows, err
}

// GetTrialBalance returns Schedule III grouped Trial Balance totals for the specified Indian FY.
func (s *Service) GetTrialBalance(ctx context.Context, tenantID uuid.UUID, fy string) ([]db.GetTrialBalanceRow, error) {
	if _, _, err := platformdb.IndianFYBounds(fy); err != nil {
		return nil, err
	}
	var rows []db.GetTrialBalanceRow
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		var err error
		rows, err = db.New(tx).GetTrialBalance(ctx, db.GetTrialBalanceParams{
			TenantID:      tenantID,
			FinancialYear: fy,
		})
		return err
	})
	return rows, err
}

// GetPartyLedger returns a khata-style statement with running INR balance for a party.
func (s *Service) GetPartyLedger(ctx context.Context, tenantID, partyID uuid.UUID, from, to time.Time) ([]db.GetPartyLedgerRow, error) {
	var rows []db.GetPartyLedgerRow
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		var err error
		rows, err = db.New(tx).GetPartyLedger(ctx, db.GetPartyLedgerParams{
			TenantID:      tenantID,
			PartyID:       pgtype.UUID{Bytes: partyID, Valid: true},
			VoucherDate:   from,
			VoucherDate_2: to,
		})
		return err
	})
	return rows, err
}

// GetAgeingReport returns 0-15 / 16-30 / 31-45 / 46-90 / 90+ day AR/AP ageing buckets.
func (s *Service) GetAgeingReport(ctx context.Context, tenantID uuid.UUID, asOf time.Time, accountPrefixes []string) ([]db.GetAgeingReportRow, error) {
	if len(accountPrefixes) == 0 {
		accountPrefixes = []string{"11%", "20%"}
	}
	var rows []db.GetAgeingReportRow
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		var err error
		rows, err = db.New(tx).GetAgeingReport(ctx, db.GetAgeingReportParams{
			TenantID: tenantID,
			Column2:  asOf,
			Column3:  accountPrefixes,
		})
		return err
	})
	return rows, err
}

// VerifyAuditHashChain cryptographically verifies the tenant's MCA Rule 3(1) SHA-256 chain from genesis.
func (s *Service) VerifyAuditHashChain(ctx context.Context, tenantID uuid.UUID, fy string) (AuditVerificationReport, error) {
	var report AuditVerificationReport
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "AUDITOR", func(tx pgx.Tx) error {
		var err error
		report, err = VerifyAuditHashChainTx(ctx, tx, tenantID, fy)
		return err
	})
	return report, err
}

// VerifyAuditHashChainTx verifies the MCA Rule 3(1) SHA-256 chain within an existing transaction.
func VerifyAuditHashChainTx(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, fy string) (AuditVerificationReport, error) {
	var fyStart, fyEnd time.Time
	var filterFY bool
	if fy != "" {
		var err error
		fyStart, fyEnd, err = platformdb.IndianFYBounds(fy)
		if err != nil {
			return AuditVerificationReport{}, err
		}
		filterFY = true
	}

	rows, err := db.New(tx).ListAuditLogsForVerification(ctx, tenantID)
	if err != nil {
		return AuditVerificationReport{}, fmt.Errorf("query audit logs: %w", err)
	}

	report := AuditVerificationReport{
		TenantID:      tenantID,
		FinancialYear: fy,
		Valid:         true,
		HeadHash:      strings.Repeat("0", 64),
	}
	if len(rows) == 0 {
		return report, nil
	}

	expectedSeq := int64(1)
	expectedPrev := strings.Repeat("0", 64)
	report.FirstSeq = rows[0].ChainSeq

	for _, row := range rows {
		report.TotalChecked++
		if row.ChainSeq != expectedSeq {
			report.Valid = false
			report.FailureSeq = row.ChainSeq
			report.FailureReason = fmt.Sprintf("sequence gap: expected %d, got %d", expectedSeq, row.ChainSeq)
			return report, nil
		}
		if row.PrevHash != expectedPrev {
			report.Valid = false
			report.FailureSeq = row.ChainSeq
			report.FailureReason = fmt.Sprintf("broken prev_hash link at seq %d", row.ChainSeq)
			return report, nil
		}

		actorStr := ""
		if row.ActorUserID.Valid {
			actorStr = uuid.UUID(row.ActorUserID.Bytes).String()
		}

		canonical := strings.Join([]string{
			row.TenantID.String(),
			fmt.Sprintf("%d", row.ChainSeq),
			actorStr,
			row.ActorRole,
			row.Action,
			row.TableName,
			row.RecordID,
			row.OldDataText,
			row.NewDataText,
			row.OccurredAtUtc,
			row.PrevHash,
		}, "|")

		sum := sha256.Sum256([]byte(canonical))
		computed := hex.EncodeToString(sum[:])
		if computed != row.RowHash {
			report.Valid = false
			report.FailureSeq = row.ChainSeq
			report.FailureReason = fmt.Sprintf("hash mismatch at seq %d: expected %s, computed %s", row.ChainSeq, row.RowHash, computed)
			return report, nil
		}

		if filterFY {
			if ts, parseErr := time.Parse("2006-01-02T15:04:05.999999Z", row.OccurredAtUtc); parseErr == nil {
				if !ts.Before(fyStart) && !ts.After(fyEnd) {
					report.FYRecordsChecked++
				}
			}
		} else {
			report.FYRecordsChecked++
		}

		expectedPrev = row.RowHash
		expectedSeq++
		report.LastSeq = row.ChainSeq
		report.HeadHash = row.RowHash
	}

	return report, nil
}

func nullableText(s string) pgtype.Text {
	t := strings.TrimSpace(s)
	if t == "" {
		return pgtype.Text{}
	}
	return pgtype.Text{String: t, Valid: true}
}

func nullableUUID(id *uuid.UUID) pgtype.UUID {
	if id == nil || *id == uuid.Nil {
		return pgtype.UUID{}
	}
	return pgtype.UUID{Bytes: *id, Valid: true}
}

func nullableUUIDVal(id uuid.UUID) pgtype.UUID {
	if id == uuid.Nil {
		return pgtype.UUID{}
	}
	return pgtype.UUID{Bytes: id, Valid: true}
}

// ImportTallyOpeningBalances parses a TallyPrime XML/JSON export, upserts party masters,
// and posts a balanced OPENING_BALANCE voucher when opening balances are present and balanced.
func (s *Service) ImportTallyOpeningBalances(
	ctx context.Context,
	tenantID, actorID uuid.UUID,
	actorRole string,
	voucherDate time.Time,
	raw []byte,
) (*TallyImportResult, *db.Voucher, error) {
	parsed, err := ParseTallyImport(raw)
	if err != nil {
		return nil, nil, err
	}
	if !parsed.Balanced {
		return parsed, nil, fmt.Errorf("tally opening balances unbalanced by %s INR", parsed.ImbalanceAmount.StringFixed(4))
	}

	var postedVoucher *db.Voucher
	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		q := db.New(tx)
		accByCode := make(map[string]uuid.UUID)
		accs, err := q.ListAccounts(ctx, tenantID)
		if err != nil {
			return err
		}
		for _, a := range accs {
			accByCode[a.Code] = a.ID
		}

		var entries []VoucherEntryInput
		for _, m := range parsed.Masters {
			var partyID *uuid.UUID
			var targetCode string

			if m.IsParty {
				party, err := q.CreateParty(ctx, db.CreatePartyParams{
					TenantID:         tenantID,
					PartyType:        db.PartyTypeEnum(m.PartyType),
					LegalName:        m.Name,
					CountryCode:      "IN",
					Currency:         "INR",
					Gstin:            nullableText(m.GSTIN),
					IsMsme:           m.UdyamNumber != "",
					UdyamNumber:      nullableText(m.UdyamNumber),
					MsmeCreditDays:   45,
					PaymentTermsDays: 30,
					Email:            nullableText(m.Email),
					Phone:            nullableText(m.Phone),
					AddressJsonb:     json.RawMessage(`{}`),
				})
				if err != nil {
					return fmt.Errorf("create tally party %q: %w", m.Name, err)
				}
				partyID = &party.ID
				if m.PartyType == "CUSTOMER" {
					targetCode = "1120"
				} else if m.UdyamNumber != "" {
					targetCode = "2015"
				} else {
					targetCode = "2010"
				}
			} else {
				targetCode = mapTallyGroupToAccountCode(m.ParentGroup, m.IsDebit)
			}

			accID, ok := accByCode[targetCode]
			if !ok {
				return fmt.Errorf("required COA code %s not found; seed COA first", targetCode)
			}
			if m.OpeningBalance.GreaterThan(decimal.Zero) {
				entry := VoucherEntryInput{
					AccountID: accID,
					PartyID:   partyID,
					Currency:  "INR",
					Narration: "Tally opening balance: " + m.Name,
				}
				if m.IsDebit {
					entry.DebitINR = m.OpeningBalance
				} else {
					entry.CreditINR = m.OpeningBalance
				}
				entries = append(entries, entry)
			}
		}

		if len(entries) >= 2 {
			v, err := s.PostVoucherTx(ctx, tx, PostVoucherRequest{
				TenantID:      tenantID,
				ActorID:       actorID,
				ActorRole:     actorRole,
				VoucherNumber: fmt.Sprintf("OB/%s/0001", platformdb.IndianFY(voucherDate)),
				VoucherType:   string(db.VoucherTypeEnumOPENINGBALANCE),
				VoucherDate:   voucherDate,
				Narration:     "TallyPrime opening balance migration",
				ReferenceType: "TALLY_IMPORT",
				Entries:       entries,
			})
			if err != nil {
				return err
			}
			postedVoucher = &v
		}
		return nil
	})
	if err != nil {
		return parsed, nil, err
	}
	return parsed, postedVoucher, nil
}

func mapTallyGroupToAccountCode(parent string, isDebit bool) string {
	p := strings.ToLower(parent)
	switch {
	case strings.Contains(p, "bank"):
		return "1010"
	case strings.Contains(p, "capital"):
		return "3010"
	case strings.Contains(p, "reserve") || strings.Contains(p, "surplus"):
		return "3020"
	case strings.Contains(p, "fixed asset"):
		return "1510"
	case isDebit:
		return "1010"
	default:
		return "3020"
	}
}
