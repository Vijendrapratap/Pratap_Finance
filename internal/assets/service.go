package assets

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

// FixedAsset represents a capitalized hardware, server, GPU, or software asset.
type FixedAsset struct {
	ID                 uuid.UUID       `json:"id"`
	TenantID           uuid.UUID       `json:"tenant_id"`
	AssetCode          string          `json:"asset_code"`
	Name               string          `json:"name"`
	Category           string          `json:"category"`
	AssetAccountID     uuid.UUID       `json:"asset_account_id"`
	PurchaseDate       string          `json:"purchase_date"`
	CostINR            decimal.Decimal `json:"cost_inr"`
	SalvageValueINR    decimal.Decimal `json:"salvage_value_inr"`
	UsefulLifeMonths   int             `json:"useful_life_months"`
	DepreciationMethod string          `json:"depreciation_method"`
	AccumulatedDepINR  decimal.Decimal `json:"accumulated_dep_inr"`
	NetBookValueINR    decimal.Decimal `json:"net_book_value_inr"`
	LastDepDate        string          `json:"last_dep_date,omitempty"`
	Active             bool            `json:"active"`
}

// RegisterAssetInput creates a fixed asset record.
type RegisterAssetInput struct {
	TenantID           uuid.UUID       `json:"-"`
	ActorID            uuid.UUID       `json:"-"`
	ActorRole          string          `json:"-"`
	AssetCode          string          `json:"asset_code"`
	Name               string          `json:"name"`
	Category           string          `json:"category"`
	PurchaseDate       time.Time       `json:"purchase_date"`
	CostINR            decimal.Decimal `json:"cost_inr"`
	SalvageValueINR    decimal.Decimal `json:"salvage_value_inr"`
	UsefulLifeMonths   int             `json:"useful_life_months"`
	DepreciationMethod string          `json:"depreciation_method"`
	PostPurchaseEntry  bool            `json:"post_purchase_entry"`
}

// DepreciationRunResult summarizes a monthly depreciation posting.
type DepreciationRunResult struct {
	AsOfDate       string          `json:"as_of_date"`
	AssetsUpdated  int             `json:"assets_updated"`
	TotalDepINR    decimal.Decimal `json:"total_dep_inr"`
	VoucherNumber  string          `json:"voucher_number,omitempty"`
}

// Service manages fixed assets and deterministic Companies Act depreciation postings.
type Service struct {
	pool   *pgxpool.Pool
	ledger *ledger.Service
}

// NewService constructs an assets Service.
func NewService(pool *pgxpool.Pool, l *ledger.Service) *Service {
	return &Service{pool: pool, ledger: l}
}

// RegisterAsset adds a fixed asset to the register and optionally posts Dr Asset / Cr Bank.
func (s *Service) RegisterAsset(ctx context.Context, in RegisterAssetInput) (FixedAsset, error) {
	if strings.TrimSpace(in.AssetCode) == "" || strings.TrimSpace(in.Name) == "" {
		return FixedAsset{}, errors.New("asset_code and name are required")
	}
	if !in.CostINR.IsPositive() {
		return FixedAsset{}, errors.New("cost_inr must be positive")
	}
	if in.PurchaseDate.IsZero() {
		in.PurchaseDate = time.Now().UTC()
	}
	cat := strings.ToUpper(strings.TrimSpace(in.Category))
	if cat == "" {
		cat = "COMPUTERS_GPUS"
	}
	if in.UsefulLifeMonths <= 0 {
		in.UsefulLifeMonths = 36
	}
	method := strings.ToUpper(strings.TrimSpace(in.DepreciationMethod))
	if method == "" {
		method = "SLM"
	}

	accCode := "1510"
	switch cat {
	case "SOFTWARE":
		accCode = "1520"
	case "OFFICE_EQUIPMENT":
		accCode = "1530"
	}

	var out FixedAsset
	err := platformdb.WithTenantTx(ctx, s.pool, in.TenantID, in.ActorID, in.ActorRole, func(tx pgx.Tx) error {
		var assetAccID, bankAccID uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE tenant_id = $1 AND code = $2`, in.TenantID, accCode).Scan(&assetAccID); err != nil {
			return fmt.Errorf("asset account %s not found: %w", accCode, err)
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE tenant_id = $1 AND code = '1010'`, in.TenantID).Scan(&bankAccID); err != nil {
			return fmt.Errorf("bank account 1010 not found: %w", err)
		}

		var lastDep *string
		err := tx.QueryRow(ctx, `
			INSERT INTO fixed_assets (
				tenant_id, asset_code, name, category, asset_account_id,
				purchase_date, cost_inr, salvage_value_inr, useful_life_months, depreciation_method
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			RETURNING id, tenant_id, asset_code, name, category, asset_account_id,
			          purchase_date::text, cost_inr, salvage_value_inr, useful_life_months,
			          depreciation_method, accumulated_dep_inr, last_dep_date::text, active
		`,
			in.TenantID, strings.ToUpper(strings.TrimSpace(in.AssetCode)), strings.TrimSpace(in.Name),
			cat, assetAccID, in.PurchaseDate, in.CostINR, in.SalvageValueINR, in.UsefulLifeMonths, method,
		).Scan(
			&out.ID, &out.TenantID, &out.AssetCode, &out.Name, &out.Category, &out.AssetAccountID,
			&out.PurchaseDate, &out.CostINR, &out.SalvageValueINR, &out.UsefulLifeMonths,
			&out.DepreciationMethod, &out.AccumulatedDepINR, &lastDep, &out.Active,
		)
		if err != nil {
			return err
		}
		if lastDep != nil {
			out.LastDepDate = *lastDep
		}
		out.NetBookValueINR = out.CostINR.Sub(out.AccumulatedDepINR)

		if in.PostPurchaseEntry {
			vNo, err := ledger.NextDocNumberTx(ctx, tx, in.TenantID, platformdb.IndianFY(in.PurchaseDate), "ASSET", "FA")
			if err != nil {
				return err
			}
			_, err = s.ledger.PostVoucherTx(ctx, tx, ledger.PostVoucherRequest{
				TenantID: in.TenantID, ActorID: in.ActorID, ActorRole: in.ActorRole,
				VoucherNumber: vNo, VoucherType: "PAYMENT", VoucherDate: in.PurchaseDate,
				Narration: fmt.Sprintf("Capitalized asset %s (%s)", out.AssetCode, out.Name),
				ReferenceType: "FIXED_ASSET", ReferenceID: &out.ID,
				Entries: []ledger.VoucherEntryInput{
					{AccountID: assetAccID, DebitINR: out.CostINR, Currency: "INR", Narration: out.Name},
					{AccountID: bankAccID, CreditINR: out.CostINR, Currency: "INR", Narration: "Asset acquisition " + out.AssetCode},
				},
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// ListAssets lists active fixed assets with current net book value.
func (s *Service) ListAssets(ctx context.Context, tenantID uuid.UUID) ([]FixedAsset, error) {
	out := make([]FixedAsset, 0)
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, tenant_id, asset_code, name, category, asset_account_id,
			       purchase_date::text, cost_inr, salvage_value_inr, useful_life_months,
			       depreciation_method, accumulated_dep_inr, COALESCE(last_dep_date::text, ''), active
			FROM fixed_assets
			WHERE tenant_id = $1 AND active = TRUE
			ORDER BY purchase_date DESC, asset_code ASC
		`, tenantID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a FixedAsset
			if err := rows.Scan(
				&a.ID, &a.TenantID, &a.AssetCode, &a.Name, &a.Category, &a.AssetAccountID,
				&a.PurchaseDate, &a.CostINR, &a.SalvageValueINR, &a.UsefulLifeMonths,
				&a.DepreciationMethod, &a.AccumulatedDepINR, &a.LastDepDate, &a.Active,
			); err != nil {
				return err
			}
			a.NetBookValueINR = a.CostINR.Sub(a.AccumulatedDepINR)
			out = append(out, a)
		}
		return rows.Err()
	})
	return out, err
}

// RunMonthlyDepreciation computes one month's SLM/WDV depreciation and posts Dr 5050 / Cr 1590.
func (s *Service) RunMonthlyDepreciation(ctx context.Context, tenantID, actorID uuid.UUID, actorRole string, asOf time.Time) (DepreciationRunResult, error) {
	if asOf.IsZero() {
		asOf = time.Now().UTC()
	}
	res := DepreciationRunResult{AsOfDate: asOf.Format("2006-01-02")}
	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, actorID, actorRole, func(tx pgx.Tx) error {
		var depExpID, accDepID uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE tenant_id = $1 AND code = '5050'`, tenantID).Scan(&depExpID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM accounts WHERE tenant_id = $1 AND code = '1590'`, tenantID).Scan(&accDepID); err != nil {
			return err
		}

		rows, err := tx.Query(ctx, `
			SELECT id, asset_code, cost_inr, salvage_value_inr, useful_life_months, depreciation_method, accumulated_dep_inr
			FROM fixed_assets
			WHERE tenant_id = $1 AND active = TRUE AND (last_dep_date IS NULL OR last_dep_date < date_trunc('month', $2::date))
			FOR UPDATE
		`, tenantID, asOf)
		if err != nil {
			return err
		}

		type updateRow struct {
			id  uuid.UUID
			dep decimal.Decimal
		}
		var updates []updateRow
		for rows.Next() {
			var id uuid.UUID
			var code, method string
			var cost, salvage, accDep decimal.Decimal
			var life int
			if err := rows.Scan(&id, &code, &cost, &salvage, &life, &method, &accDep); err != nil {
				rows.Close()
				return err
			}
			depreciable := cost.Sub(salvage)
			remaining := depreciable.Sub(accDep)
			if !remaining.IsPositive() {
				continue
			}
			monthly := depreciable.Div(decimal.NewFromInt(int64(life))).Round(2)
			if method == "WDV" {
				nbv := cost.Sub(accDep)
				monthly = nbv.Mul(decimal.RequireFromString("0.40")).Div(decimal.NewFromInt(12)).Round(2)
			}
			if monthly.GreaterThan(remaining) {
				monthly = remaining
			}
			if monthly.IsPositive() {
				updates = append(updates, updateRow{id: id, dep: monthly})
				res.TotalDepINR = res.TotalDepINR.Add(monthly)
			}
		}
		rows.Close()

		if len(updates) == 0 || !res.TotalDepINR.IsPositive() {
			return nil
		}

		for _, u := range updates {
			if _, err := tx.Exec(ctx, `
				UPDATE fixed_assets
				SET accumulated_dep_inr = accumulated_dep_inr + $3, last_dep_date = $4, updated_at = now()
				WHERE tenant_id = $1 AND id = $2
			`, tenantID, u.id, u.dep, asOf); err != nil {
				return err
			}
		}
		res.AssetsUpdated = len(updates)

		vNo, err := ledger.NextDocNumberTx(ctx, tx, tenantID, platformdb.IndianFY(asOf), "DEPRECIATION", "DEP")
		if err != nil {
			return err
		}
		v, err := s.ledger.PostVoucherTx(ctx, tx, ledger.PostVoucherRequest{
			TenantID: tenantID, ActorID: actorID, ActorRole: actorRole,
			VoucherNumber: vNo, VoucherType: "JOURNAL", VoucherDate: asOf,
			Narration: fmt.Sprintf("Monthly depreciation across %d fixed asset(s)", res.AssetsUpdated),
			ReferenceType: "DEPRECIATION",
			Entries: []ledger.VoucherEntryInput{
				{AccountID: depExpID, DebitINR: res.TotalDepINR, Currency: "INR", Narration: "Depreciation expense " + res.AsOfDate},
				{AccountID: accDepID, CreditINR: res.TotalDepINR, Currency: "INR", Narration: "Accumulated depreciation " + res.AsOfDate},
			},
		})
		if err != nil {
			return err
		}
		res.VoucherNumber = v.VoucherNumber
		return nil
	})
	return res, err
}
