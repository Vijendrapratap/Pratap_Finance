package payroll

import (
	"bytes"
	"context"
	"encoding/csv"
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

// Employee represents a full-time team member on payroll.
type Employee struct {
	ID            uuid.UUID       `json:"id"`
	TenantID      uuid.UUID       `json:"tenant_id"`
	EmpCode       string          `json:"emp_code"`
	FullName      string          `json:"full_name"`
	Designation   string          `json:"designation"`
	Email         string          `json:"email"`
	PAN           string          `json:"pan,omitempty"`
	PANEnc        []byte          `json:"-"`
	PANHash       string          `json:"-"`
	UANNumber     string          `json:"uan_number"`
	PFEnabled     bool            `json:"pf_enabled"`
	PTState       string          `json:"pt_state"`
	TaxRegime     string          `json:"tax_regime"`
	AnnualCTCINR  decimal.Decimal `json:"annual_ctc_inr"`
	BasicPct      decimal.Decimal `json:"basic_pct"`
	HRAPct        decimal.Decimal `json:"hra_pct"`
	BankAccountNo string          `json:"bank_account_no"`
	BankIFSC      string          `json:"bank_ifsc"`
	Active        bool            `json:"active"`
}

// PayrollItem is one employee's monthly salary breakup & deductions.
type PayrollItem struct {
	ID                  uuid.UUID       `json:"id"`
	EmployeeID          uuid.UUID       `json:"employee_id"`
	EmpCode             string          `json:"emp_code"`
	FullName            string          `json:"full_name"`
	BasicINR            decimal.Decimal `json:"basic_inr"`
	HRAINR              decimal.Decimal `json:"hra_inr"`
	SpecialAllowanceINR decimal.Decimal `json:"special_allowance_inr"`
	GrossINR            decimal.Decimal `json:"gross_inr"`
	EmployeePFINR       decimal.Decimal `json:"employee_pf_inr"`
	EmployerPFINR       decimal.Decimal `json:"employer_pf_inr"`
	PTINR               decimal.Decimal `json:"pt_inr"`
	TDS192INR           decimal.Decimal `json:"tds_192_inr"`
	NetPayINR           decimal.Decimal `json:"net_pay_inr"`
}

// PayrollRun represents a monthly payroll batch.
type PayrollRun struct {
	ID            uuid.UUID       `json:"id"`
	TenantID      uuid.UUID       `json:"tenant_id"`
	PayMonth      string          `json:"pay_month"`
	FinancialYear string          `json:"financial_year"`
	RunDate       string          `json:"run_date"`
	Status        string          `json:"status"`
	TotalGrossINR decimal.Decimal `json:"total_gross_inr"`
	TotalPFINR    decimal.Decimal `json:"total_pf_inr"`
	TotalPTINR    decimal.Decimal `json:"total_pt_inr"`
	TotalTDSINR   decimal.Decimal `json:"total_tds_inr"`
	TotalNetINR   decimal.Decimal `json:"total_net_inr"`
	VoucherID     *uuid.UUID      `json:"voucher_id,omitempty"`
	Items         []PayrollItem   `json:"items,omitempty"`
}

// TDSSectionSummary shows posted TDS liabilities by section (192, 194C, 194I, 194J, 195).
type TDSSectionSummary struct {
	Section    string          `json:"section"`
	Code       string          `json:"code"`
	Name       string          `json:"name"`
	PayableINR decimal.Decimal `json:"payable_inr"`
}

// Service manages employee masters, monthly salary/TDS runs, and statutory postings.
type Service struct {
	pool   *pgxpool.Pool
	ledger *ledger.Service
}

// NewService constructs a payroll Service.
func NewService(pool *pgxpool.Pool, l *ledger.Service) *Service {
	return &Service{pool: pool, ledger: l}
}

// CreateEmployee adds an employee to the tenant payroll directory.
func (s *Service) CreateEmployee(ctx context.Context, tenantID, actorID uuid.UUID, actorRole string, in Employee) (Employee, error) {
	if strings.TrimSpace(in.EmpCode) == "" || strings.TrimSpace(in.FullName) == "" {
		return Employee{}, errors.New("emp_code and full_name are required")
	}
	if !in.AnnualCTCINR.IsPositive() {
		return Employee{}, errors.New("annual_ctc_inr must be positive")
	}
	if !in.BasicPct.IsPositive() {
		in.BasicPct = decimal.NewFromInt(50)
	}
	if in.HRAPct.IsNegative() || in.HRAPct.IsZero() {
		in.HRAPct = decimal.NewFromInt(40)
	}
	if strings.TrimSpace(in.PTState) == "" {
		in.PTState = "27"
	}
	if strings.TrimSpace(in.TaxRegime) == "" {
		in.TaxRegime = "NEW"
	}
	if strings.TrimSpace(in.Designation) == "" {
		in.Designation = "Software Engineer"
	}

	var out Employee
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		var panHash *string
		if in.PANHash != "" {
			panHash = &in.PANHash
		}
		return tx.QueryRow(ctx, `
			INSERT INTO employees (
				tenant_id, emp_code, full_name, designation, email,
				pan_enc, pan_hash, uan_number, pf_enabled, pt_state,
				tax_regime, annual_ctc_inr, basic_pct, hra_pct,
				bank_account_no, bank_ifsc
			) VALUES (
				$1, $2, $3, $4, $5,
				$6, $7, $8, $9, $10,
				$11::tax_regime_enum, $12, $13, $14,
				$15, $16
			)
			RETURNING id, tenant_id, emp_code, full_name, designation, email,
			          uan_number, pf_enabled, pt_state, tax_regime::text,
			          annual_ctc_inr, basic_pct, hra_pct, bank_account_no, bank_ifsc, active
		`,
			tenantID, strings.ToUpper(strings.TrimSpace(in.EmpCode)), strings.TrimSpace(in.FullName),
			strings.TrimSpace(in.Designation), strings.TrimSpace(in.Email),
			in.PANEnc, panHash, strings.TrimSpace(in.UANNumber), in.PFEnabled, strings.ToUpper(strings.TrimSpace(in.PTState)),
			strings.ToUpper(strings.TrimSpace(in.TaxRegime)), in.AnnualCTCINR, in.BasicPct, in.HRAPct,
			strings.TrimSpace(in.BankAccountNo), strings.ToUpper(strings.TrimSpace(in.BankIFSC)),
		).Scan(
			&out.ID, &out.TenantID, &out.EmpCode, &out.FullName, &out.Designation, &out.Email,
			&out.UANNumber, &out.PFEnabled, &out.PTState, &out.TaxRegime,
			&out.AnnualCTCINR, &out.BasicPct, &out.HRAPct, &out.BankAccountNo, &out.BankIFSC, &out.Active,
		)
	})
	return out, err
}

// ListEmployees lists active employees for the tenant.
func (s *Service) ListEmployees(ctx context.Context, tenantID uuid.UUID) ([]Employee, error) {
	out := make([]Employee, 0)
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, tenant_id, emp_code, full_name, designation, email,
			       uan_number, pf_enabled, pt_state, tax_regime::text,
			       annual_ctc_inr, basic_pct, hra_pct, bank_account_no, bank_ifsc, active
			FROM employees
			WHERE tenant_id = $1 AND active = TRUE
			ORDER BY emp_code ASC
		`, tenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e Employee
			if err := rows.Scan(
				&e.ID, &e.TenantID, &e.EmpCode, &e.FullName, &e.Designation, &e.Email,
				&e.UANNumber, &e.PFEnabled, &e.PTState, &e.TaxRegime,
				&e.AnnualCTCINR, &e.BasicPct, &e.HRAPct, &e.BankAccountNo, &e.BankIFSC, &e.Active,
			); err != nil {
				return err
			}
			out = append(out, e)
		}
		return rows.Err()
	})
	return out, err
}

// ComputeEmployeeMonth deterministically computes monthly salary, EPF, PT, and Sec 192 TDS.
func ComputeEmployeeMonth(emp Employee) PayrollItem {
	twelve := decimal.NewFromInt(12)
	hundred := decimal.NewFromInt(100)

	gross := emp.AnnualCTCINR.Div(twelve).Round(2)
	basic := gross.Mul(emp.BasicPct).Div(hundred).Round(2)
	hra := basic.Mul(emp.HRAPct).Div(hundred).Round(2)
	special := gross.Sub(basic).Sub(hra)
	if special.IsNegative() {
		special = decimal.Zero
	}

	empPF := decimal.Zero
	if emp.PFEnabled {
		pfWage := decimal.Min(basic, decimal.NewFromInt(15000))
		empPF = pfWage.Mul(decimal.NewFromInt(12)).Div(hundred).Round(2)
	}
	employerPF := empPF

	pt := decimal.Zero
	if gross.GreaterThan(decimal.NewFromInt(10000)) {
		pt = decimal.NewFromInt(200)
	}

	monthlyTDS := computeAnnualNewRegimeTax(emp.AnnualCTCINR).Div(twelve).Round(2)
	netPay := gross.Sub(empPF).Sub(pt).Sub(monthlyTDS)

	return PayrollItem{
		ID:                  uuid.New(),
		EmployeeID:          emp.ID,
		EmpCode:             emp.EmpCode,
		FullName:            emp.FullName,
		BasicINR:            basic,
		HRAINR:              hra,
		SpecialAllowanceINR: special,
		GrossINR:            gross,
		EmployeePFINR:       empPF,
		EmployerPFINR:       employerPF,
		PTINR:               pt,
		TDS192INR:           monthlyTDS,
		NetPayINR:           netPay,
	}
}

// computeAnnualNewRegimeTax applies FY 2026-27 Indian New Tax Regime slabs + ₹75k std deduction + Sec 87A rebate + 4% cess.
func computeAnnualNewRegimeTax(annualCTC decimal.Decimal) decimal.Decimal {
	stdDed := decimal.NewFromInt(75000)
	taxable := annualCTC.Sub(stdDed)
	if !taxable.IsPositive() {
		return decimal.Zero
	}
	// Sec 87A rebate: zero tax if taxable income <= ₹12,00,000 under New Regime
	if taxable.LessThanOrEqual(decimal.NewFromInt(1200000)) {
		return decimal.Zero
	}

	type slab struct {
		limit decimal.Decimal
		rate  decimal.Decimal
	}
	slabs := []slab{
		{decimal.NewFromInt(400000), decimal.Zero},
		{decimal.NewFromInt(800000), decimal.RequireFromString("0.05")},
		{decimal.NewFromInt(1200000), decimal.RequireFromString("0.10")},
		{decimal.NewFromInt(1600000), decimal.RequireFromString("0.15")},
		{decimal.NewFromInt(2000000), decimal.RequireFromString("0.20")},
		{decimal.NewFromInt(2400000), decimal.RequireFromString("0.25")},
	}
	tax := decimal.Zero
	prev := decimal.Zero
	for _, s := range slabs {
		if taxable.LessThanOrEqual(prev) {
			break
		}
		upper := decimal.Min(taxable, s.limit)
		if upper.GreaterThan(prev) {
			tax = tax.Add(upper.Sub(prev).Mul(s.rate))
		}
		prev = s.limit
	}
	if taxable.GreaterThan(decimal.NewFromInt(2400000)) {
		tax = tax.Add(taxable.Sub(decimal.NewFromInt(2400000)).Mul(decimal.RequireFromString("0.30")))
	}
	// 4% Health & Education Cess
	return tax.Mul(decimal.RequireFromString("1.04")).Round(0)
}

// RunPayroll calculates a monthly payroll batch and optionally posts the salary journal voucher.
func (s *Service) RunPayroll(ctx context.Context, tenantID, actorID uuid.UUID, actorRole, payMonth string, postNow bool) (PayrollRun, error) {
	t, err := time.Parse("2006-01", strings.TrimSpace(payMonth))
	if err != nil {
		return PayrollRun{}, errors.New("pay_month must be YYYY-MM (e.g. 2026-11)")
	}
	runDate := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC)
	fy := platformdb.IndianFY(runDate)

	var out PayrollRun
	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, tenant_id, emp_code, full_name, designation, email,
			       uan_number, pf_enabled, pt_state, tax_regime::text,
			       annual_ctc_inr, basic_pct, hra_pct, bank_account_no, bank_ifsc, active
			FROM employees
			WHERE tenant_id = $1 AND active = TRUE
			ORDER BY emp_code ASC
		`, tenantID)
		if err != nil {
			return err
		}
		var emps []Employee
		for rows.Next() {
			var e Employee
			if err := rows.Scan(
				&e.ID, &e.TenantID, &e.EmpCode, &e.FullName, &e.Designation, &e.Email,
				&e.UANNumber, &e.PFEnabled, &e.PTState, &e.TaxRegime,
				&e.AnnualCTCINR, &e.BasicPct, &e.HRAPct, &e.BankAccountNo, &e.BankIFSC, &e.Active,
			); err != nil {
				rows.Close()
				return err
			}
			emps = append(emps, e)
		}
		rows.Close()
		if len(emps) == 0 {
			return errors.New("no active employees found for payroll run")
		}

		items := make([]PayrollItem, 0, len(emps))
		totGross, totPF, totPT, totTDS, totNet := decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero, decimal.Zero
		for _, emp := range emps {
			it := ComputeEmployeeMonth(emp)
			items = append(items, it)
			totGross = totGross.Add(it.GrossINR)
			totPF = totPF.Add(it.EmployeePFINR)
			totPT = totPT.Add(it.PTINR)
			totTDS = totTDS.Add(it.TDS192INR)
			totNet = totNet.Add(it.NetPayINR)
		}

		runID := uuid.New()
		var createdBy *uuid.UUID
		if actorID != uuid.Nil {
			createdBy = &actorID
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO payroll_runs (
				id, tenant_id, pay_month, financial_year, run_date, status,
				total_gross_inr, total_pf_inr, total_pt_inr, total_tds_inr, total_net_inr, created_by
			) VALUES ($1, $2, $3, $4, $5, 'DRAFT', $6, $7, $8, $9, $10, $11)
		`, runID, tenantID, payMonth, fy, runDate, totGross, totPF, totPT, totTDS, totNet, createdBy)
		if err != nil {
			return fmt.Errorf("insert payroll run: %w", err)
		}

		for _, it := range items {
			if _, err := tx.Exec(ctx, `
				INSERT INTO payroll_items (
					id, tenant_id, payroll_run_id, employee_id,
					basic_inr, hra_inr, special_allowance_inr, gross_inr,
					employee_pf_inr, employer_pf_inr, pt_inr, tds_192_inr, net_pay_inr
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
			`,
				it.ID, tenantID, runID, it.EmployeeID,
				it.BasicINR, it.HRAINR, it.SpecialAllowanceINR, it.GrossINR,
				it.EmployeePFINR, it.EmployerPFINR, it.PTINR, it.TDS192INR, it.NetPayINR,
			); err != nil {
				return fmt.Errorf("insert payroll item: %w", err)
			}
		}

		if postNow {
			if err := s.postPayrollTx(ctx, tx, tenantID, actorID, actorRole, runID); err != nil {
				return err
			}
		}

		out, err = s.getPayrollRunTx(ctx, tx, tenantID, runID)
		return err
	})
	return out, err
}

func (s *Service) postPayrollTx(ctx context.Context, tx pgx.Tx, tenantID, actorID uuid.UUID, actorRole string, runID uuid.UUID) error {
	if _, err := tx.Exec(ctx, `SELECT fn_seed_payroll_accounts($1)`, tenantID); err != nil {
		return fmt.Errorf("seed payroll accounts: %w", err)
	}

	var payMonth, fy, status string
	var runDate time.Time
	var gross, pf, pt, tds, net decimal.Decimal
	if err := tx.QueryRow(ctx, `
		SELECT pay_month, financial_year, run_date, status::text,
		       total_gross_inr, total_pf_inr, total_pt_inr, total_tds_inr, total_net_inr
		FROM payroll_runs WHERE tenant_id = $1 AND id = $2 FOR UPDATE
	`, tenantID, runID).Scan(&payMonth, &fy, &runDate, &status, &gross, &pf, &pt, &tds, &net); err != nil {
		return err
	}
	if status != "DRAFT" {
		return fmt.Errorf("payroll run %s is already %s", payMonth, status)
	}

	rows, err := tx.Query(ctx, `SELECT code, id FROM accounts WHERE tenant_id = $1 AND active = TRUE`, tenantID)
	if err != nil {
		return err
	}
	accMap := make(map[string]uuid.UUID)
	for rows.Next() {
		var code string
		var id uuid.UUID
		if err := rows.Scan(&code, &id); err != nil {
			rows.Close()
			return err
		}
		accMap[code] = id
	}
	rows.Close()

	entries := []ledger.VoucherEntryInput{
		{
			AccountID: accMap["5030"], DebitINR: gross, Currency: "INR",
			Narration: fmt.Sprintf("Monthly payroll gross %s", payMonth),
		},
		{
			AccountID: accMap["2320"], CreditINR: net, Currency: "INR",
			Narration: fmt.Sprintf("Net salaries payable %s", payMonth),
		},
	}
	statutoryPFPT := pf.Add(pt)
	if statutoryPFPT.IsPositive() {
		entries = append(entries, ledger.VoucherEntryInput{
			AccountID: accMap["2330"], CreditINR: statutoryPFPT, Currency: "INR",
			Narration: fmt.Sprintf("EPF & PT payable %s", payMonth),
		})
	}
	if tds.IsPositive() {
		entries = append(entries, ledger.VoucherEntryInput{
			AccountID: accMap["2210"], CreditINR: tds, Currency: "INR",
			Narration: fmt.Sprintf("TDS Sec 192 payable %s", payMonth),
		})
	}

	vNo, err := ledger.NextDocNumberTx(ctx, tx, tenantID, fy, "PAYROLL", "PR")
	if err != nil {
		return err
	}
	v, err := s.ledger.PostVoucherTx(ctx, tx, ledger.PostVoucherRequest{
		TenantID:      tenantID,
		ActorID:       actorID,
		ActorRole:     actorRole,
		VoucherNumber: vNo,
		VoucherType:   "JOURNAL",
		VoucherDate:   runDate,
		Narration:     fmt.Sprintf("Payroll batch %s (%s)", payMonth, vNo),
		ReferenceType: "PAYROLL_RUN",
		ReferenceID:   &runID,
		Entries:       entries,
	})
	if err != nil {
		return err
	}

	var postedBy *uuid.UUID
	if actorID != uuid.Nil {
		postedBy = &actorID
	}
	_, err = tx.Exec(ctx, `
		UPDATE payroll_runs SET status = 'POSTED', voucher_id = $3, posted_by = $4, posted_at = now(), updated_at = now()
		WHERE tenant_id = $1 AND id = $2
	`, tenantID, runID, v.ID, postedBy)
	return err
}

// ListPayrollRuns returns payroll batches for a tenant.
func (s *Service) ListPayrollRuns(ctx context.Context, tenantID uuid.UUID) ([]PayrollRun, error) {
	out := make([]PayrollRun, 0)
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, tenant_id, pay_month, financial_year, run_date::text, status::text,
			       total_gross_inr, total_pf_inr, total_pt_inr, total_tds_inr, total_net_inr, voucher_id
			FROM payroll_runs
			WHERE tenant_id = $1
			ORDER BY pay_month DESC
			LIMIT 36
		`, tenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var pr PayrollRun
			if err := rows.Scan(
				&pr.ID, &pr.TenantID, &pr.PayMonth, &pr.FinancialYear, &pr.RunDate, &pr.Status,
				&pr.TotalGrossINR, &pr.TotalPFINR, &pr.TotalPTINR, &pr.TotalTDSINR, &pr.TotalNetINR, &pr.VoucherID,
			); err != nil {
				return err
			}
			out = append(out, pr)
		}
		return rows.Err()
	})
	return out, err
}

// ExportNEFTCSV generates a bank payout CSV for a payroll batch.
func (s *Service) ExportNEFTCSV(ctx context.Context, tenantID, runID uuid.UUID) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"EmpCode", "EmployeeName", "AccountNo", "IFSC", "NetPayINR"})

	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT e.emp_code, e.full_name, e.bank_account_no, e.bank_ifsc, pi.net_pay_inr
			FROM payroll_items pi
			JOIN employees e ON e.id = pi.employee_id
			WHERE pi.tenant_id = $1 AND pi.payroll_run_id = $2
			ORDER BY e.emp_code ASC
		`, tenantID, runID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var code, name, accNo, ifsc string
			var net decimal.Decimal
			if err := rows.Scan(&code, &name, &accNo, &ifsc, &net); err != nil {
				return err
			}
			_ = w.Write([]string{code, name, accNo, ifsc, net.StringFixed(2)})
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// GetTDSSummary returns current TDS payable balances across Sec 192, 194C, 194I, 194J, 195.
func (s *Service) GetTDSSummary(ctx context.Context, tenantID uuid.UUID, fy string) ([]TDSSectionSummary, error) {
	if fy == "" {
		fy = platformdb.IndianFY(time.Now())
	}
	out := make([]TDSSectionSummary, 0)
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT a.code, a.name,
			       COALESCE(SUM(CASE WHEN v.id IS NOT NULL THEN le.credit_inr - le.debit_inr ELSE 0 END), 0)::numeric(19,4)
			FROM accounts a
			LEFT JOIN ledger_entries le ON le.account_id = a.id AND le.tenant_id = a.tenant_id
			LEFT JOIN vouchers v ON v.id = le.voucher_id AND v.status IN ('POSTED', 'REVERSED') AND v.financial_year = $2
			WHERE a.tenant_id = $1 AND a.code LIKE '22%'
			GROUP BY a.code, a.name
			ORDER BY a.code ASC
		`, tenantID, fy)
		if err != nil {
			return err
		}
		defer rows.Close()
		secByCode := map[string]string{
			"2210": "192 (Salary)",
			"2220": "194C (Contractors)",
			"2230": "194I (Rent)",
			"2240": "194J (Prof/Tech)",
			"2250": "195 (Foreign)",
		}
		for rows.Next() {
			var code, name string
			var amt decimal.Decimal
			if err := rows.Scan(&code, &name, &amt); err != nil {
				return err
			}
			out = append(out, TDSSectionSummary{
				Section:    secByCode[code],
				Code:       code,
				Name:       name,
				PayableINR: amt,
			})
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) getPayrollRunTx(ctx context.Context, tx pgx.Tx, tenantID, runID uuid.UUID) (PayrollRun, error) {
	var pr PayrollRun
	err := tx.QueryRow(ctx, `
		SELECT id, tenant_id, pay_month, financial_year, run_date::text, status::text,
		       total_gross_inr, total_pf_inr, total_pt_inr, total_tds_inr, total_net_inr, voucher_id
		FROM payroll_runs WHERE tenant_id = $1 AND id = $2
	`, tenantID, runID).Scan(
		&pr.ID, &pr.TenantID, &pr.PayMonth, &pr.FinancialYear, &pr.RunDate, &pr.Status,
		&pr.TotalGrossINR, &pr.TotalPFINR, &pr.TotalPTINR, &pr.TotalTDSINR, &pr.TotalNetINR, &pr.VoucherID,
	)
	if err != nil {
		return PayrollRun{}, err
	}
	rows, err := tx.Query(ctx, `
		SELECT pi.id, pi.employee_id, e.emp_code, e.full_name,
		       pi.basic_inr, pi.hra_inr, pi.special_allowance_inr, pi.gross_inr,
		       pi.employee_pf_inr, pi.employer_pf_inr, pi.pt_inr, pi.tds_192_inr, pi.net_pay_inr
		FROM payroll_items pi
		JOIN employees e ON e.id = pi.employee_id
		WHERE pi.tenant_id = $1 AND pi.payroll_run_id = $2
		ORDER BY e.emp_code ASC
	`, tenantID, runID)
	if err != nil {
		return PayrollRun{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var it PayrollItem
		if err := rows.Scan(
			&it.ID, &it.EmployeeID, &it.EmpCode, &it.FullName,
			&it.BasicINR, &it.HRAINR, &it.SpecialAllowanceINR, &it.GrossINR,
			&it.EmployeePFINR, &it.EmployerPFINR, &it.PTINR, &it.TDS192INR, &it.NetPayINR,
		); err != nil {
			return PayrollRun{}, err
		}
		pr.Items = append(pr.Items, it)
	}
	return pr, rows.Err()
}
