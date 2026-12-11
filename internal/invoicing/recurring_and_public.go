package invoicing

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
)

// RecurringSchedule defines a monthly/periodic SaaS or agency retainer invoice template.
type RecurringSchedule struct {
	ID               uuid.UUID       `json:"id"`
	TenantID         uuid.UUID       `json:"tenant_id"`
	PartyID          uuid.UUID       `json:"party_id"`
	PartyName        string          `json:"party_name"`
	TemplateName     string          `json:"template_name"`
	InvoiceKind      string          `json:"invoice_kind"`
	Currency         string          `json:"currency"`
	FxRate           decimal.Decimal `json:"fx_rate"`
	Description      string          `json:"description"`
	HSNSACCode       string          `json:"hsn_sac_code"`
	UnitPriceForeign decimal.Decimal `json:"unit_price_foreign"`
	GSTRate          decimal.Decimal `json:"gst_rate"`
	IntervalDays     int             `json:"interval_days"`
	NextRunDate      string          `json:"next_run_date"`
	AutoPost         bool            `json:"auto_post"`
	Active           bool            `json:"active"`
	LastInvoiceID    *uuid.UUID      `json:"last_invoice_id,omitempty"`
}

// PublicInvoiceView is returned to unauthenticated clients viewing a shared 90-day invoice link.
type PublicInvoiceView struct {
	CompanyName   string  `json:"company_name"`
	CompanyGSTIN  string  `json:"company_gstin,omitempty"`
	BankName      string  `json:"bank_name,omitempty"`
	BankAccountNo string  `json:"bank_account_no,omitempty"`
	BankIFSC      string  `json:"bank_ifsc,omitempty"`
	Invoice       Invoice `json:"invoice"`
}

// CreateRecurringSchedule stores a recurring retainer/SaaS billing schedule.
func (s *Service) CreateRecurringSchedule(ctx context.Context, tenantID, actorID uuid.UUID, actorRole string, in RecurringSchedule) (RecurringSchedule, error) {
	if in.PartyID == uuid.Nil || strings.TrimSpace(in.TemplateName) == "" || strings.TrimSpace(in.Description) == "" {
		return RecurringSchedule{}, errors.New("party_id, template_name, and description are required")
	}
	if !in.UnitPriceForeign.IsPositive() {
		return RecurringSchedule{}, errors.New("unit_price_foreign must be positive")
	}
	if in.IntervalDays <= 0 {
		in.IntervalDays = 30
	}
	if strings.TrimSpace(in.InvoiceKind) == "" {
		in.InvoiceKind = "TAX_INVOICE"
	}
	if strings.TrimSpace(in.Currency) == "" {
		in.Currency = "INR"
	}
	if !in.FxRate.IsPositive() {
		in.FxRate = decimal.NewFromInt(1)
	}
	if strings.TrimSpace(in.HSNSACCode) == "" {
		in.HSNSACCode = "998314"
	}
	nextDate, err := time.Parse("2006-01-02", strings.TrimSpace(in.NextRunDate))
	if err != nil {
		nextDate = time.Now().UTC()
	}

	var out RecurringSchedule
	err = platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `
			INSERT INTO recurring_invoices (
				tenant_id, party_id, template_name, invoice_kind, currency, fx_rate,
				description, hsn_sac_code, unit_price_foreign, gst_rate, interval_days,
				next_run_date, auto_post
			) VALUES ($1, $2, $3, $4::invoice_kind_enum, $5, $6, $7, $8, $9, $10, $11, $12, $13)
			RETURNING id
		`,
			tenantID, in.PartyID, strings.TrimSpace(in.TemplateName), strings.ToUpper(in.InvoiceKind),
			strings.ToUpper(in.Currency), in.FxRate, strings.TrimSpace(in.Description),
			strings.TrimSpace(in.HSNSACCode), in.UnitPriceForeign, in.GSTRate, in.IntervalDays,
			nextDate, in.AutoPost,
		).Scan(&id); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			SELECT r.id, r.tenant_id, r.party_id, p.legal_name, r.template_name, r.invoice_kind::text,
			       r.currency, r.fx_rate, r.description, r.hsn_sac_code, r.unit_price_foreign,
			       r.gst_rate, r.interval_days, r.next_run_date::text, r.auto_post, r.active, r.last_invoice_id
			FROM recurring_invoices r
			JOIN parties p ON p.id = r.party_id
			WHERE r.tenant_id = $1 AND r.id = $2
		`, tenantID, id).Scan(
			&out.ID, &out.TenantID, &out.PartyID, &out.PartyName, &out.TemplateName, &out.InvoiceKind,
			&out.Currency, &out.FxRate, &out.Description, &out.HSNSACCode, &out.UnitPriceForeign,
			&out.GSTRate, &out.IntervalDays, &out.NextRunDate, &out.AutoPost, &out.Active, &out.LastInvoiceID,
		)
	})
	return out, err
}

// ListRecurringSchedules lists active recurring invoice schedules.
func (s *Service) ListRecurringSchedules(ctx context.Context, tenantID uuid.UUID) ([]RecurringSchedule, error) {
	out := make([]RecurringSchedule, 0)
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT r.id, r.tenant_id, r.party_id, p.legal_name, r.template_name, r.invoice_kind::text,
			       r.currency, r.fx_rate, r.description, r.hsn_sac_code, r.unit_price_foreign,
			       r.gst_rate, r.interval_days, r.next_run_date::text, r.auto_post, r.active, r.last_invoice_id
			FROM recurring_invoices r
			JOIN parties p ON p.id = r.party_id
			WHERE r.tenant_id = $1 AND r.active = TRUE
			ORDER BY r.next_run_date ASC
		`, tenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r RecurringSchedule
			if err := rows.Scan(
				&r.ID, &r.TenantID, &r.PartyID, &r.PartyName, &r.TemplateName, &r.InvoiceKind,
				&r.Currency, &r.FxRate, &r.Description, &r.HSNSACCode, &r.UnitPriceForeign,
				&r.GSTRate, &r.IntervalDays, &r.NextRunDate, &r.AutoPost, &r.Active, &r.LastInvoiceID,
			); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// RunDueRecurringSchedules generates invoices for any active recurring schedule due on or before asOf.
func (s *Service) RunDueRecurringSchedules(ctx context.Context, tenantID, actorID uuid.UUID, actorRole string, asOf time.Time) ([]Invoice, error) {
	if asOf.IsZero() {
		asOf = time.Now().UTC()
	}
	var due []RecurringSchedule
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT r.id, r.party_id, r.template_name, r.invoice_kind::text,
			       r.currency, r.fx_rate, r.description, r.hsn_sac_code, r.unit_price_foreign,
			       r.gst_rate, r.interval_days, r.auto_post
			FROM recurring_invoices r
			WHERE r.tenant_id = $1 AND r.active = TRUE AND r.next_run_date <= $2::date
		`, tenantID, asOf)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r RecurringSchedule
			if err := rows.Scan(
				&r.ID, &r.PartyID, &r.TemplateName, &r.InvoiceKind,
				&r.Currency, &r.FxRate, &r.Description, &r.HSNSACCode, &r.UnitPriceForeign,
				&r.GSTRate, &r.IntervalDays, &r.AutoPost,
			); err != nil {
				return err
			}
			due = append(due, r)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}

	generated := make([]Invoice, 0, len(due))
	for _, r := range due {
		inv, err := s.CreateInvoice(ctx, CreateInvoiceInput{
			TenantID: tenantID, ActorID: actorID, ActorRole: actorRole,
			InvoiceKind: r.InvoiceKind, PartyID: r.PartyID, InvoiceDate: asOf,
			Currency: r.Currency, FxRate: r.FxRate, PostImmediately: r.AutoPost,
			Notes: fmt.Sprintf("Generated from recurring schedule: %s", r.TemplateName),
			Lines: []InvoiceLineInput{{
				Description: r.Description, HSNSACCode: r.HSNSACCode,
				Quantity: decimal.NewFromInt(1), UnitPriceForeign: r.UnitPriceForeign, GSTRate: r.GSTRate,
			}},
		})
		if err != nil {
			return generated, err
		}
		_ = platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `
				UPDATE recurring_invoices
				SET last_invoice_id = $3, next_run_date = $4::date, updated_at = now()
				WHERE tenant_id = $1 AND id = $2
			`, tenantID, r.ID, inv.ID, asOf.AddDate(0, 0, r.IntervalDays))
			return err
		})
		generated = append(generated, inv)
	}
	return generated, nil
}

// SetInvoiceIRN persists an IRP e-invoice IRN and acknowledgement number onto a posted invoice.
func (s *Service) SetInvoiceIRN(ctx context.Context, tenantID, actorID uuid.UUID, actorRole string, invoiceID uuid.UUID, irn, ackNo string) (Invoice, error) {
	var out Invoice
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			UPDATE invoices SET irn = $3, ack_no = $4, updated_at = now()
			WHERE tenant_id = $1 AND id = $2 AND status = 'POSTED'
		`, tenantID, invoiceID, irn, ackNo); err != nil {
			return err
		}
		var err error
		out, err = s.getInvoiceTx(ctx, tx, tenantID, invoiceID)
		return err
	})
	return out, err
}

// GetPublicInvoiceByToken safely resolves an unexpired public share token without bypassing RLS on data rows.
func (s *Service) GetPublicInvoiceByToken(ctx context.Context, token string) (PublicInvoiceView, error) {
	tok := strings.TrimSpace(token)
	if tok == "" {
		return PublicInvoiceView{}, errors.New("token is required")
	}
	var tenantID, invoiceID uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT tenant_id, invoice_id FROM fn_resolve_invoice_token($1)`, tok).Scan(&tenantID, &invoiceID); err != nil {
		return PublicInvoiceView{}, errors.New("invoice link not found or expired")
	}

	var out PublicInvoiceView
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "PUBLIC_LINK", func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			SELECT t.legal_name, COALESCE(t.gstin, ''),
			       COALESCE(tp.bank_name, ''), COALESCE(tp.bank_account_no, ''), COALESCE(tp.bank_ifsc, '')
			FROM tenants t
			LEFT JOIN tenant_profiles tp ON tp.tenant_id = t.id
			WHERE t.id = $1
		`, tenantID).Scan(&out.CompanyName, &out.CompanyGSTIN, &out.BankName, &out.BankAccountNo, &out.BankIFSC); err != nil {
			return err
		}
		var err error
		out.Invoice, err = s.getInvoiceTx(ctx, tx, tenantID, invoiceID)
		return err
	})
	return out, err
}
