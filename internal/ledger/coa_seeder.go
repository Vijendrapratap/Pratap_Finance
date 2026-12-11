package ledger

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// COASeedAccount defines a standard Indian Startup Chart of Accounts entry mapped to Schedule III.
type COASeedAccount struct {
	Code             string
	Name             string
	AccountType      string
	NormalBalance    string
	ScheduleIIIGroup string
	Currency         string
}

// DefaultIndianStartupCOA returns the canonical Chart of Accounts for an Indian OPC / Pvt Ltd startup.
func DefaultIndianStartupCOA() []COASeedAccount {
	return []COASeedAccount{
		// Assets - Bank & Payment Gateways
		{Code: "1010", Name: "Primary Current Bank Account", AccountType: "ASSET", NormalBalance: "DEBIT", ScheduleIIIGroup: "CURRENT_ASSETS_CASH_AND_CASH_EQUIVALENTS", Currency: "INR"},
		{Code: "1021", Name: "PayPal Clearing Account", AccountType: "ASSET", NormalBalance: "DEBIT", ScheduleIIIGroup: "CURRENT_ASSETS_CASH_AND_CASH_EQUIVALENTS", Currency: "USD"},
		{Code: "1022", Name: "Payoneer Clearing Account", AccountType: "ASSET", NormalBalance: "DEBIT", ScheduleIIIGroup: "CURRENT_ASSETS_CASH_AND_CASH_EQUIVALENTS", Currency: "USD"},
		{Code: "1023", Name: "Skydo Clearing Account", AccountType: "ASSET", NormalBalance: "DEBIT", ScheduleIIIGroup: "CURRENT_ASSETS_CASH_AND_CASH_EQUIVALENTS", Currency: "USD"},
		{Code: "1024", Name: "Wise Clearing Account", AccountType: "ASSET", NormalBalance: "DEBIT", ScheduleIIIGroup: "CURRENT_ASSETS_CASH_AND_CASH_EQUIVALENTS", Currency: "USD"},

		// Assets - Receivables, ITC & Prepaids
		{Code: "1110", Name: "Accounts Receivable - Export", AccountType: "ASSET", NormalBalance: "DEBIT", ScheduleIIIGroup: "CURRENT_ASSETS_TRADE_RECEIVABLES", Currency: "INR"},
		{Code: "1120", Name: "Accounts Receivable - Domestic", AccountType: "ASSET", NormalBalance: "DEBIT", ScheduleIIIGroup: "CURRENT_ASSETS_TRADE_RECEIVABLES", Currency: "INR"},
		{Code: "1210", Name: "GST Input ITC - CGST", AccountType: "ASSET", NormalBalance: "DEBIT", ScheduleIIIGroup: "OTHER_CURRENT_ASSETS", Currency: "INR"},
		{Code: "1211", Name: "GST Input ITC - SGST", AccountType: "ASSET", NormalBalance: "DEBIT", ScheduleIIIGroup: "OTHER_CURRENT_ASSETS", Currency: "INR"},
		{Code: "1212", Name: "GST Input ITC - IGST", AccountType: "ASSET", NormalBalance: "DEBIT", ScheduleIIIGroup: "OTHER_CURRENT_ASSETS", Currency: "INR"},
		{Code: "1215", Name: "Prepaid Expenses", AccountType: "ASSET", NormalBalance: "DEBIT", ScheduleIIIGroup: "OTHER_CURRENT_ASSETS", Currency: "INR"},

		// Assets - Fixed Assets & Accumulated Depreciation
		{Code: "1510", Name: "Computers, Servers & GPUs", AccountType: "ASSET", NormalBalance: "DEBIT", ScheduleIIIGroup: "PROPERTY_PLANT_AND_EQUIPMENT", Currency: "INR"},
		{Code: "1520", Name: "Software & Intangibles", AccountType: "ASSET", NormalBalance: "DEBIT", ScheduleIIIGroup: "INTANGIBLE_ASSETS", Currency: "INR"},
		{Code: "1530", Name: "Office Equipment & Furniture", AccountType: "ASSET", NormalBalance: "DEBIT", ScheduleIIIGroup: "PROPERTY_PLANT_AND_EQUIPMENT", Currency: "INR"},
		{Code: "1590", Name: "Accumulated Depreciation", AccountType: "ASSET", NormalBalance: "CREDIT", ScheduleIIIGroup: "PROPERTY_PLANT_AND_EQUIPMENT", Currency: "INR"},

		// Liabilities - Payables, GST Output, RCM & TDS
		{Code: "2010", Name: "Accounts Payable - Domestic", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "CURRENT_LIABILITIES_TRADE_PAYABLES", Currency: "INR"},
		{Code: "2015", Name: "Accounts Payable - MSME (Udyam)", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "CURRENT_LIABILITIES_TRADE_PAYABLES", Currency: "INR"},
		{Code: "2020", Name: "Accounts Payable - Foreign", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "CURRENT_LIABILITIES_TRADE_PAYABLES", Currency: "INR"},
		{Code: "2110", Name: "GST Output - CGST", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "OTHER_CURRENT_LIABILITIES", Currency: "INR"},
		{Code: "2111", Name: "GST Output - SGST", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "OTHER_CURRENT_LIABILITIES", Currency: "INR"},
		{Code: "2112", Name: "GST Output - IGST", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "OTHER_CURRENT_LIABILITIES", Currency: "INR"},
		{Code: "2120", Name: "RCM IGST Payable (Foreign Services)", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "OTHER_CURRENT_LIABILITIES", Currency: "INR"},
		{Code: "2210", Name: "TDS Payable - Sec 192 (Salary)", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "OTHER_CURRENT_LIABILITIES", Currency: "INR"},
		{Code: "2220", Name: "TDS Payable - Sec 194C (Contractors)", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "OTHER_CURRENT_LIABILITIES", Currency: "INR"},
		{Code: "2230", Name: "TDS Payable - Sec 194I (Rent)", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "OTHER_CURRENT_LIABILITIES", Currency: "INR"},
		{Code: "2240", Name: "TDS Payable - Sec 194J (Professional/Tech)", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "OTHER_CURRENT_LIABILITIES", Currency: "INR"},
		{Code: "2250", Name: "TDS Payable - Sec 195 (Foreign)", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "OTHER_CURRENT_LIABILITIES", Currency: "INR"},
		{Code: "2310", Name: "Director Current Account (Reimbursable)", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "OTHER_CURRENT_LIABILITIES", Currency: "INR"},
		{Code: "2320", Name: "Net Salary Payable", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "OTHER_CURRENT_LIABILITIES", Currency: "INR"},
		{Code: "2330", Name: "PF & Professional Tax Payable", AccountType: "LIABILITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "OTHER_CURRENT_LIABILITIES", Currency: "INR"},

		// Equity
		{Code: "3010", Name: "Paid-Up Share Capital", AccountType: "EQUITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "SHAREHOLDERS_FUNDS_SHARE_CAPITAL", Currency: "INR"},
		{Code: "3020", Name: "Retained Earnings / Opening Balance Offset", AccountType: "EQUITY", NormalBalance: "CREDIT", ScheduleIIIGroup: "SHAREHOLDERS_FUNDS_RESERVES_AND_SURPLUS", Currency: "INR"},

		// Income
		{Code: "4010", Name: "Export Service Revenue (LUT Zero-Rated)", AccountType: "INCOME", NormalBalance: "CREDIT", ScheduleIIIGroup: "REVENUE_FROM_OPERATIONS", Currency: "INR"},
		{Code: "4020", Name: "Domestic Service Revenue", AccountType: "INCOME", NormalBalance: "CREDIT", ScheduleIIIGroup: "REVENUE_FROM_OPERATIONS", Currency: "INR"},
		{Code: "4110", Name: "Realized Forex Gain (AS 11)", AccountType: "INCOME", NormalBalance: "CREDIT", ScheduleIIIGroup: "OTHER_INCOME", Currency: "INR"},
		{Code: "4120", Name: "Unrealized Forex Gain (AS 11)", AccountType: "INCOME", NormalBalance: "CREDIT", ScheduleIIIGroup: "OTHER_INCOME", Currency: "INR"},

		// Expenses
		{Code: "5010", Name: "Foreign SaaS & Cloud Expense", AccountType: "EXPENSE", NormalBalance: "DEBIT", ScheduleIIIGroup: "OTHER_EXPENSES", Currency: "INR"},
		{Code: "5020", Name: "Payment Gateway Fees & FX Charges", AccountType: "EXPENSE", NormalBalance: "DEBIT", ScheduleIIIGroup: "FINANCE_COSTS", Currency: "INR"},
		{Code: "5030", Name: "Salaries & Director Remuneration", AccountType: "EXPENSE", NormalBalance: "DEBIT", ScheduleIIIGroup: "EMPLOYEE_BENEFIT_EXPENSE", Currency: "INR"},
		{Code: "5040", Name: "Consultant & Professional Fees", AccountType: "EXPENSE", NormalBalance: "DEBIT", ScheduleIIIGroup: "OTHER_EXPENSES", Currency: "INR"},
		{Code: "5050", Name: "Depreciation Expense", AccountType: "EXPENSE", NormalBalance: "DEBIT", ScheduleIIIGroup: "DEPRECIATION_AND_AMORTISATION", Currency: "INR"},
		{Code: "5110", Name: "Realized Forex Loss (AS 11)", AccountType: "EXPENSE", NormalBalance: "DEBIT", ScheduleIIIGroup: "OTHER_EXPENSES", Currency: "INR"},
		{Code: "5120", Name: "Unrealized Forex Loss (AS 11)", AccountType: "EXPENSE", NormalBalance: "DEBIT", ScheduleIIIGroup: "OTHER_EXPENSES", Currency: "INR"},
	}
}

// SeedDefaultIndianStartupCOA idempotently inserts the standard Indian startup COA for a tenant.
func SeedDefaultIndianStartupCOA(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) (map[string]uuid.UUID, error) {
	out := make(map[string]uuid.UUID)
	for _, acc := range DefaultIndianStartupCOA() {
		var id uuid.UUID
		err := tx.QueryRow(ctx,
			`INSERT INTO accounts (
				tenant_id, code, name, account_type, normal_balance,
				schedule_iii_group, is_system, currency
			) VALUES ($1, $2, $3, $4::account_type_enum, $5::normal_balance_enum, $6, TRUE, $7)
			ON CONFLICT (tenant_id, code) DO UPDATE
			SET name = EXCLUDED.name,
			    schedule_iii_group = EXCLUDED.schedule_iii_group,
			    updated_at = now()
			RETURNING id`,
			tenantID, acc.Code, acc.Name, acc.AccountType, acc.NormalBalance, acc.ScheduleIIIGroup, acc.Currency,
		).Scan(&id)
		if err != nil {
			return nil, fmt.Errorf("seed account %s (%s): %w", acc.Code, acc.Name, err)
		}
		out[acc.Code] = id
	}
	return out, nil
}
