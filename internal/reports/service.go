package reports

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
)

// StatementLine represents one account row inside Balance Sheet or Profit & Loss.
type StatementLine struct {
	AccountID        uuid.UUID       `json:"account_id"`
	Code             string          `json:"code"`
	Name             string          `json:"name"`
	AccountType      string          `json:"account_type"`
	ScheduleIIIGroup string          `json:"schedule_iii_group"`
	AmountINR        decimal.Decimal `json:"amount_inr"`
	PlainExplanation string          `json:"plain_explanation"`
}

// StatementSection groups statement lines under a Schedule III & Founder-friendly heading.
type StatementSection struct {
	Key          string          `json:"key"`
	FounderTitle string          `json:"founder_title"`
	CATitle      string          `json:"ca_title"`
	TotalINR     decimal.Decimal `json:"total_inr"`
	Lines        []StatementLine `json:"lines"`
}

// FinancialStatements bundles Schedule III Balance Sheet, P&L, Cash Flow, and Startup Metrics.
type FinancialStatements struct {
	FinancialYear           string             `json:"financial_year"`
	AsOfDate                string             `json:"as_of_date"`
	BalanceSheetBalanced    bool               `json:"balance_sheet_balanced"`
	TotalAssetsINR          decimal.Decimal    `json:"total_assets_inr"`
	TotalLiabilitiesINR     decimal.Decimal    `json:"total_liabilities_inr"`
	TotalEquityINR          decimal.Decimal    `json:"total_equity_inr"`
	TotalLiabAndEquityINR   decimal.Decimal    `json:"total_liab_and_equity_inr"`
	Assets                  []StatementSection `json:"assets"`
	Liabilities             []StatementSection `json:"liabilities"`
	Equity                  []StatementSection `json:"equity"`
	TotalIncomeINR          decimal.Decimal    `json:"total_income_inr"`
	TotalExpenseINR         decimal.Decimal    `json:"total_expense_inr"`
	NetProfitINR            decimal.Decimal    `json:"net_profit_inr"`
	NetMarginPct            decimal.Decimal    `json:"net_margin_pct"`
	ProfitAndLoss           []StatementSection `json:"profit_and_loss"`
	CashOpeningINR          decimal.Decimal    `json:"cash_opening_inr"`
	CashOperatingINR        decimal.Decimal    `json:"cash_operating_inr"`
	CashInvestingINR        decimal.Decimal    `json:"cash_investing_inr"`
	CashFinancingINR        decimal.Decimal    `json:"cash_financing_inr"`
	CashClosingINR          decimal.Decimal    `json:"cash_closing_inr"`
	MonthlyAvgExpenseINR    decimal.Decimal    `json:"monthly_avg_expense_inr"`
	EstimatedRunwayMonths   string             `json:"estimated_runway_months"`
	FounderPlainSummary     string             `json:"founder_plain_summary"`
}

// FieldDiff shows a single field change between old and new record snapshots.
type FieldDiff struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// ActivityItem represents a human-readable entry derived from MCA Rule 3(1) audit_logs.
type ActivityItem struct {
	ChainSeq   int64       `json:"chain_seq"`
	OccurredAt time.Time   `json:"occurred_at"`
	ActorName  string      `json:"actor_name"`
	ActorRole  string      `json:"actor_role"`
	Action     string      `json:"action"`
	TableName  string      `json:"table_name"`
	RecordID   string      `json:"record_id"`
	Summary    string      `json:"summary"`
	Changes    []FieldDiff `json:"changes"`
	RowHash    string      `json:"row_hash"`
}

// Service computes Schedule III financial statements and human-readable activity logs.
type Service struct {
	pool *pgxpool.Pool
}

// NewService constructs a reports Service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// GetFinancialStatements builds Balance Sheet, Profit & Loss, Cash Flow, and Founder Insights for a FY.
func (s *Service) GetFinancialStatements(ctx context.Context, tenantID uuid.UUID, fy string) (FinancialStatements, error) {
	if fy == "" {
		fy = platformdb.IndianFY(time.Now())
	}
	fyStart, fyEnd, err := platformdb.IndianFYBounds(fy)
	if err != nil {
		return FinancialStatements{}, err
	}

	out := FinancialStatements{
		FinancialYear: fy,
		AsOfDate:      fyEnd.Format("2006-01-02"),
	}

	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		// 1. Cumulative balances as of fyEnd for Balance Sheet (and cumulative retained earnings check)
		rows, err := tx.Query(ctx, `
			SELECT
				a.id, a.code, a.name, a.account_type::text, a.normal_balance::text, a.schedule_iii_group,
				COALESCE(SUM(CASE WHEN v.id IS NOT NULL THEN le.debit_inr ELSE 0 END), 0)::numeric(19,4) AS cum_debit,
				COALESCE(SUM(CASE WHEN v.id IS NOT NULL THEN le.credit_inr ELSE 0 END), 0)::numeric(19,4) AS cum_credit,
				COALESCE(SUM(CASE WHEN v.id IS NOT NULL AND v.financial_year = $2 THEN le.debit_inr ELSE 0 END), 0)::numeric(19,4) AS fy_debit,
				COALESCE(SUM(CASE WHEN v.id IS NOT NULL AND v.financial_year = $2 THEN le.credit_inr ELSE 0 END), 0)::numeric(19,4) AS fy_credit
			FROM accounts a
			LEFT JOIN ledger_entries le ON le.account_id = a.id AND le.tenant_id = a.tenant_id
			LEFT JOIN vouchers v ON v.id = le.voucher_id AND v.status IN ('POSTED', 'REVERSED') AND v.voucher_date <= $3::date
			WHERE a.tenant_id = $1 AND a.active = TRUE
			GROUP BY a.id, a.code, a.name, a.account_type, a.normal_balance, a.schedule_iii_group
			ORDER BY a.code ASC
		`, tenantID, fy, fyEnd)
		if err != nil {
			return err
		}
		defer rows.Close()

		assetCash := StatementSection{Key: "CASH", FounderTitle: "Cash, Bank & Payment Gateways", CATitle: "Cash and Cash Equivalents"}
		assetAR := StatementSection{Key: "AR", FounderTitle: "Money Clients Owe You", CATitle: "Trade Receivables"}
		assetOther := StatementSection{Key: "OTHER_CA", FounderTitle: "GST Input Credit & Prepaids", CATitle: "Other Current Assets"}
		assetFixed := StatementSection{Key: "PPE", FounderTitle: "Laptops, Servers & Equipment", CATitle: "Property, Plant & Intangible Assets"}

		liabAP := StatementSection{Key: "AP", FounderTitle: "Bills You Owe Vendors", CATitle: "Trade Payables"}
		liabTax := StatementSection{Key: "STATUTORY", FounderTitle: "GST, RCM & TDS Set Aside for Govt", CATitle: "Other Current & Statutory Liabilities"}

		equityCap := StatementSection{Key: "EQUITY", FounderTitle: "Share Capital & Reserves", CATitle: "Shareholders' Funds"}

		pnlIncome := StatementSection{Key: "INCOME", FounderTitle: "Revenue & Other Income", CATitle: "Revenue from Operations & Other Income"}
		pnlExpense := StatementSection{Key: "EXPENSE", FounderTitle: "Cloud, Payroll & Operating Costs", CATitle: "Operating Expenses"}

		cumNetSurplus := decimal.Zero
		fyIncome := decimal.Zero
		fyExpense := decimal.Zero

		for rows.Next() {
			var id uuid.UUID
			var code, name, accType, normBal, schGroup string
			var cumDr, cumCr, fyDr, fyCr decimal.Decimal
			if err := rows.Scan(&id, &code, &name, &accType, &normBal, &schGroup, &cumDr, &cumCr, &fyDr, &fyCr); err != nil {
				return err
			}

			cumNet := cumDr.Sub(cumCr)
			if normBal == "CREDIT" {
				cumNet = cumCr.Sub(cumDr)
			}
			fyNet := fyDr.Sub(fyCr)
			if normBal == "CREDIT" {
				fyNet = fyCr.Sub(fyDr)
			}

			switch accType {
			case "ASSET":
				// Contra-asset (e.g. Accumulated Depreciation 1590 has CREDIT normal balance) reduces asset value
				signedVal := cumNet
				if normBal == "CREDIT" {
					signedVal = cumNet.Neg()
				}
				if signedVal.IsZero() {
					continue
				}
				line := StatementLine{
					AccountID: id, Code: code, Name: name, AccountType: accType,
					ScheduleIIIGroup: schGroup, AmountINR: signedVal,
					PlainExplanation: explainAccount(code, name, signedVal),
				}
				switch {
				case strings.HasPrefix(code, "10"):
					assetCash.Lines = append(assetCash.Lines, line)
					assetCash.TotalINR = assetCash.TotalINR.Add(signedVal)
				case strings.HasPrefix(code, "11"):
					assetAR.Lines = append(assetAR.Lines, line)
					assetAR.TotalINR = assetAR.TotalINR.Add(signedVal)
				case strings.HasPrefix(code, "15"):
					assetFixed.Lines = append(assetFixed.Lines, line)
					assetFixed.TotalINR = assetFixed.TotalINR.Add(signedVal)
				default:
					assetOther.Lines = append(assetOther.Lines, line)
					assetOther.TotalINR = assetOther.TotalINR.Add(signedVal)
				}
			case "LIABILITY":
				if cumNet.IsZero() {
					continue
				}
				line := StatementLine{
					AccountID: id, Code: code, Name: name, AccountType: accType,
					ScheduleIIIGroup: schGroup, AmountINR: cumNet,
					PlainExplanation: explainAccount(code, name, cumNet),
				}
				if strings.HasPrefix(code, "20") {
					liabAP.Lines = append(liabAP.Lines, line)
					liabAP.TotalINR = liabAP.TotalINR.Add(cumNet)
				} else {
					liabTax.Lines = append(liabTax.Lines, line)
					liabTax.TotalINR = liabTax.TotalINR.Add(cumNet)
				}
			case "EQUITY":
				if cumNet.IsZero() {
					continue
				}
				line := StatementLine{
					AccountID: id, Code: code, Name: name, AccountType: accType,
					ScheduleIIIGroup: schGroup, AmountINR: cumNet,
					PlainExplanation: explainAccount(code, name, cumNet),
				}
				equityCap.Lines = append(equityCap.Lines, line)
				equityCap.TotalINR = equityCap.TotalINR.Add(cumNet)
			case "INCOME":
				cumNetSurplus = cumNetSurplus.Add(cumCr.Sub(cumDr))
				if !fyNet.IsZero() {
					fyIncome = fyIncome.Add(fyNet)
					pnlIncome.Lines = append(pnlIncome.Lines, StatementLine{
						AccountID: id, Code: code, Name: name, AccountType: accType,
						ScheduleIIIGroup: schGroup, AmountINR: fyNet,
						PlainExplanation: explainAccount(code, name, fyNet),
					})
					pnlIncome.TotalINR = pnlIncome.TotalINR.Add(fyNet)
				}
			case "EXPENSE":
				cumNetSurplus = cumNetSurplus.Sub(cumDr.Sub(cumCr))
				if !fyNet.IsZero() {
					fyExpense = fyExpense.Add(fyNet)
					pnlExpense.Lines = append(pnlExpense.Lines, StatementLine{
						AccountID: id, Code: code, Name: name, AccountType: accType,
						ScheduleIIIGroup: schGroup, AmountINR: fyNet,
						PlainExplanation: explainAccount(code, name, fyNet),
					})
					pnlExpense.TotalINR = pnlExpense.TotalINR.Add(fyNet)
				}
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}

		if !cumNetSurplus.IsZero() {
			equityCap.Lines = append(equityCap.Lines, StatementLine{
				Code:             "SURPLUS",
				Name:             "Current & Accumulated Profit / (Loss)",
				AccountType:      "EQUITY",
				ScheduleIIIGroup: "SHAREHOLDERS_FUNDS_RESERVES_AND_SURPLUS",
				AmountINR:        cumNetSurplus,
				PlainExplanation: "Net profit earned across posted periods that belongs to shareholders.",
			})
			equityCap.TotalINR = equityCap.TotalINR.Add(cumNetSurplus)
		}

		out.Assets = nonEmptySections(assetCash, assetAR, assetOther, assetFixed)
		out.Liabilities = nonEmptySections(liabAP, liabTax)
		out.Equity = nonEmptySections(equityCap)

		out.TotalAssetsINR = assetCash.TotalINR.Add(assetAR.TotalINR).Add(assetOther.TotalINR).Add(assetFixed.TotalINR)
		out.TotalLiabilitiesINR = liabAP.TotalINR.Add(liabTax.TotalINR)
		out.TotalEquityINR = equityCap.TotalINR
		out.TotalLiabAndEquityINR = out.TotalLiabilitiesINR.Add(out.TotalEquityINR)
		out.BalanceSheetBalanced = out.TotalAssetsINR.Equal(out.TotalLiabAndEquityINR)

		out.TotalIncomeINR = fyIncome
		out.TotalExpenseINR = fyExpense
		out.NetProfitINR = fyIncome.Sub(fyExpense)
		if fyIncome.IsPositive() {
			out.NetMarginPct = out.NetProfitINR.Div(fyIncome).Mul(decimal.NewFromInt(100)).Round(2)
		}
		out.ProfitAndLoss = nonEmptySections(pnlIncome, pnlExpense)

		// 2. Cash Flow Statement (Direct Cash Movement across 101x & 102x accounts)
		var openingCash, closingCash, operatingCF, investingCF, financingCF decimal.Decimal
		err = tx.QueryRow(ctx, `
			SELECT
				COALESCE(SUM(CASE WHEN v.voucher_date < $2::date THEN le.debit_inr - le.credit_inr ELSE 0 END), 0)::numeric(19,4),
				COALESCE(SUM(CASE WHEN v.voucher_date <= $3::date THEN le.debit_inr - le.credit_inr ELSE 0 END), 0)::numeric(19,4)
			FROM ledger_entries le
			JOIN vouchers v ON v.id = le.voucher_id
			JOIN accounts a ON a.id = le.account_id
			WHERE le.tenant_id = $1
			  AND v.status IN ('POSTED', 'REVERSED')
			  AND (a.code LIKE '101%' OR a.code LIKE '102%')
		`, tenantID, fyStart, fyEnd).Scan(&openingCash, &closingCash)
		if err != nil {
			return err
		}

		cfRows, err := tx.Query(ctx, `
			WITH cash_vouchers AS (
				SELECT DISTINCT v.id AS voucher_id
				FROM ledger_entries le
				JOIN vouchers v ON v.id = le.voucher_id
				JOIN accounts a ON a.id = le.account_id
				WHERE le.tenant_id = $1
				  AND v.status IN ('POSTED', 'REVERSED')
				  AND v.financial_year = $2
				  AND (a.code LIKE '101%' OR a.code LIKE '102%')
			)
			SELECT
				a.account_type::text,
				a.code,
				COALESCE(SUM(le.credit_inr - le.debit_inr), 0)::numeric(19,4) AS cash_impact
			FROM ledger_entries le
			JOIN cash_vouchers cv ON cv.voucher_id = le.voucher_id
			JOIN accounts a ON a.id = le.account_id
			WHERE le.tenant_id = $1
			  AND NOT (a.code LIKE '101%' OR a.code LIKE '102%')
			GROUP BY a.account_type, a.code
		`, tenantID, fy)
		if err != nil {
			return err
		}
		defer cfRows.Close()
		for cfRows.Next() {
			var accType, code string
			var impact decimal.Decimal
			if err := cfRows.Scan(&accType, &code, &impact); err != nil {
				return err
			}
			switch {
			case strings.HasPrefix(code, "15"):
				investingCF = investingCF.Add(impact)
			case accType == "EQUITY":
				financingCF = financingCF.Add(impact)
			default:
				operatingCF = operatingCF.Add(impact)
			}
		}

		out.CashOpeningINR = openingCash
		out.CashOperatingINR = operatingCF
		out.CashInvestingINR = investingCF
		out.CashFinancingINR = financingCF
		out.CashClosingINR = closingCash

		// 3. Startup Runway & Plain-English Summary
		monthsElapsed := countMonthsInFY(fyStart, time.Now())
		if fyExpense.IsPositive() {
			out.MonthlyAvgExpenseINR = fyExpense.Div(decimal.NewFromInt(int64(monthsElapsed))).Round(2)
		}
		netMonthlyBurn := fyExpense.Sub(fyIncome).Div(decimal.NewFromInt(int64(monthsElapsed)))
		if netMonthlyBurn.IsPositive() && assetCash.TotalINR.IsPositive() {
			out.EstimatedRunwayMonths = assetCash.TotalINR.Div(netMonthlyBurn).Round(1).String() + " months"
		} else if out.NetProfitINR.IsPositive() {
			out.EstimatedRunwayMonths = "Profitable (positive net cash margin)"
		} else {
			out.EstimatedRunwayMonths = "—"
		}

		out.FounderPlainSummary = fmt.Sprintf(
			"In FY %s, the company earned ₹%s and spent ₹%s (net %s ₹%s). Cash & gateway balances stand at ₹%s against ₹%s in liabilities.",
			fy,
			fyIncome.Round(2).StringFixed(2),
			fyExpense.Round(2).StringFixed(2),
			ternary(out.NetProfitINR.IsNegative(), "loss", "profit"),
			out.NetProfitINR.Abs().Round(2).StringFixed(2),
			assetCash.TotalINR.Round(2).StringFixed(2),
			out.TotalLiabilitiesINR.Round(2).StringFixed(2),
		)
		return cfRows.Err()
	})

	return out, err
}

// ListActivity returns a human-readable activity timeline derived from tamper-evident audit_logs.
func (s *Service) ListActivity(ctx context.Context, tenantID uuid.UUID, tableFilter string, limit int) ([]ActivityItem, error) {
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	out := make([]ActivityItem, 0)
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT al.chain_seq, al.occurred_at, COALESCE(u.full_name, u.email, 'System'),
			       al.actor_role, al.action, al.table_name, al.record_id,
			       al.old_data, al.new_data, al.row_hash
			FROM audit_logs al
			LEFT JOIN users u ON u.id = al.actor_user_id
			WHERE al.tenant_id = $1
			  AND ($2 = '' OR al.table_name = $2)
			ORDER BY al.chain_seq DESC
			LIMIT $3
		`, tenantID, strings.TrimSpace(tableFilter), limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item ActivityItem
			var oldRaw, newRaw []byte
			if err := rows.Scan(
				&item.ChainSeq, &item.OccurredAt, &item.ActorName,
				&item.ActorRole, &item.Action, &item.TableName, &item.RecordID,
				&oldRaw, &newRaw, &item.RowHash,
			); err != nil {
				return err
			}
			oldMap := decodeJSONMap(oldRaw)
			newMap := decodeJSONMap(newRaw)
			item.Changes = diffJSONMaps(oldMap, newMap)
			item.Summary = summarizeAuditEvent(item.Action, item.TableName, oldMap, newMap)
			out = append(out, item)
		}
		return rows.Err()
	})
	return out, err
}

func nonEmptySections(sections ...StatementSection) []StatementSection {
	out := make([]StatementSection, 0, len(sections))
	for _, s := range sections {
		if len(s.Lines) > 0 {
			out = append(out, s)
		}
	}
	return out
}

func explainAccount(code, name string, amt decimal.Decimal) string {
	switch {
	case strings.HasPrefix(code, "101"):
		return "Liquid INR cash available in current bank accounts."
	case strings.HasPrefix(code, "102"):
		return "Export or card receipts still clearing through payment gateways before bank settlement."
	case strings.HasPrefix(code, "11"):
		return "Unpaid customer invoices waiting to be collected."
	case strings.HasPrefix(code, "121"):
		return "GST paid on eligible business purchases that reduces your monthly GST payable."
	case strings.HasPrefix(code, "159"):
		return "Cumulative depreciation reducing fixed asset book value."
	case strings.HasPrefix(code, "15"):
		return "Long-term hardware, GPUs, servers, or software capitalized on the balance sheet."
	case strings.HasPrefix(code, "2015"):
		return "Vendor bills owed to Udyam-registered MSMEs (must be settled within 45 days under Sec 43B(h))."
	case strings.HasPrefix(code, "20"):
		return "Approved vendor bills waiting to be paid."
	case strings.HasPrefix(code, "211") || strings.HasPrefix(code, "212"):
		return "GST collected or self-assessed under RCM that belongs to the government."
	case strings.HasPrefix(code, "22"):
		return "TDS deducted from salaries or vendor bills, due for deposit by the 7th of next month."
	case strings.HasPrefix(code, "30"):
		return "Capital invested by founders/shareholders and retained surplus."
	case strings.HasPrefix(code, "401"):
		return "Zero-rated export revenue billed to international clients under LUT."
	case strings.HasPrefix(code, "402"):
		return "Domestic client revenue billed with GST."
	case strings.HasPrefix(code, "501"):
		return "Cloud hosting, AI APIs, and international SaaS subscriptions."
	case strings.HasPrefix(code, "503"):
		return "Employee salaries and director remuneration."
	case strings.HasPrefix(code, "504"):
		return "Retainers and fees paid to consultants, CAs, and freelancers."
	default:
		return fmt.Sprintf("%s balance of ₹%s.", name, amt.Round(2).StringFixed(2))
	}
}

func countMonthsInFY(fyStart, now time.Time) int {
	if now.Before(fyStart) {
		return 1
	}
	y1, m1, _ := fyStart.Date()
	y2, m2, _ := now.Date()
	diff := (y2-y1)*12 + int(m2-m1) + 1
	if diff < 1 {
		return 1
	}
	if diff > 12 {
		return 12
	}
	return diff
}

func ternary(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

func decodeJSONMap(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return m
}

var ignoredAuditFields = map[string]bool{
	"updated_at": true, "created_at": true, "pan_enc": true, "tan_enc": true,
	"password_hash": true, "totp_secret_enc": true, "public_share_token": true,
}

func diffJSONMaps(oldMap, newMap map[string]any) []FieldDiff {
	if oldMap == nil || newMap == nil {
		return nil
	}
	diffs := make([]FieldDiff, 0)
	keys := make([]string, 0, len(newMap))
	for k := range newMap {
		if !ignoredAuditFields[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		ov := fmt.Sprint(oldMap[k])
		nv := fmt.Sprint(newMap[k])
		if ov != nv {
			diffs = append(diffs, FieldDiff{Field: k, Before: ov, After: nv})
		}
	}
	return diffs
}

func summarizeAuditEvent(action, table string, oldMap, newMap map[string]any) string {
	m := newMap
	if m == nil {
		m = oldMap
	}
	pick := func(k string) string {
		if m == nil {
			return ""
		}
		if v, ok := m[k]; ok && v != nil {
			return fmt.Sprint(v)
		}
		return ""
	}
	switch table {
	case "invoices":
		return fmt.Sprintf("%s invoice %s (%s · ₹%s)", verb(action), pick("invoice_number"), pick("status"), pick("total_inr"))
	case "bills":
		return fmt.Sprintf("%s vendor bill %s (ref %s · ₹%s)", verb(action), pick("bill_number"), pick("supplier_invoice_no"), pick("total_inr"))
	case "documents":
		return fmt.Sprintf("%s document %s (%s)", verb(action), pick("file_name"), pick("doc_category"))
	case "vouchers":
		return fmt.Sprintf("%s %s voucher %s — %s", verb(action), pick("voucher_type"), pick("voucher_number"), pick("narration"))
	case "parties":
		return fmt.Sprintf("%s party %s", verb(action), pick("legal_name"))
	case "items_services":
		return fmt.Sprintf("%s catalog item %s (%s)", verb(action), pick("code"), pick("hsn_sac_code"))
	default:
		return fmt.Sprintf("%s record in %s", verb(action), table)
	}
}

func verb(action string) string {
	switch action {
	case "INSERT":
		return "Created"
	case "UPDATE":
		return "Updated"
	case "DELETE":
		return "Deleted"
	default:
		return action
	}
}
