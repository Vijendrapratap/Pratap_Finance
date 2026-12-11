package ledger

import (
	"errors"
	"strings"

	"github.com/shopspring/decimal"
)

// SupplyType constants matching PostgreSQL supply_type_enum.
const (
	SupplyIntraState    = "INTRA_STATE"
	SupplyInterState    = "INTER_STATE"
	SupplyExportLUT     = "EXPORT_LUT"
	SupplyExportWithTax = "EXPORT_WITH_TAX"
	SupplySEZ           = "SEZ"
)

var (
	hundred = decimal.NewFromInt(100)
	two     = decimal.NewFromInt(2)
)

// LineTaxBreakdown holds deterministic paisa-exact GST numbers for an invoice or bill line.
type LineTaxBreakdown struct {
	TaxableINR decimal.Decimal `json:"taxable_inr"`
	CGSTINR    decimal.Decimal `json:"cgst_inr"`
	SGSTINR    decimal.Decimal `json:"sgst_inr"`
	IGSTINR    decimal.Decimal `json:"igst_inr"`
	TotalINR   decimal.Decimal `json:"total_inr"`
}

// ComputeLineGST computes exact Indian GST with strict CGST == SGST equality and zero inclusive-GST drift.
func ComputeLineGST(
	qty, unitPriceForeign, discountPct, fxRate, gstRate decimal.Decimal,
	supplyType string,
	gstInclusive bool,
) (LineTaxBreakdown, error) {
	if !qty.IsPositive() {
		return LineTaxBreakdown{}, errors.New("quantity must be positive")
	}
	if unitPriceForeign.IsNegative() {
		return LineTaxBreakdown{}, errors.New("unit price cannot be negative")
	}
	if discountPct.IsNegative() || discountPct.GreaterThan(hundred) {
		return LineTaxBreakdown{}, errors.New("discount_pct must be between 0 and 100")
	}
	if !fxRate.IsPositive() {
		fxRate = decimal.NewFromInt(1)
	}
	if gstRate.IsNegative() || gstRate.GreaterThan(decimal.NewFromInt(28)) {
		return LineTaxBreakdown{}, errors.New("gst_rate must be between 0 and 28")
	}

	grossForeign := qty.Mul(unitPriceForeign)
	if discountPct.IsPositive() {
		factor := hundred.Sub(discountPct).Div(hundred)
		grossForeign = grossForeign.Mul(factor)
	}
	grossINR := grossForeign.Mul(fxRate).Round(2)

	// Zero-rated under Export LUT or 0% rate
	if supplyType == SupplyExportLUT || gstRate.IsZero() {
		return LineTaxBreakdown{
			TaxableINR: grossINR,
			CGSTINR:    decimal.Zero,
			SGSTINR:    decimal.Zero,
			IGSTINR:    decimal.Zero,
			TotalINR:   grossINR,
		}, nil
	}

	switch supplyType {
	case SupplyIntraState:
		halfRate := gstRate.Div(two)
		if gstInclusive {
			divisor := decimal.NewFromInt(1).Add(gstRate.Div(hundred))
			estTaxable := grossINR.Div(divisor).Round(2)
			cgst := estTaxable.Mul(halfRate).Div(hundred).Round(2)
			sgst := cgst
			taxable := grossINR.Sub(cgst).Sub(sgst)
			return LineTaxBreakdown{
				TaxableINR: taxable,
				CGSTINR:    cgst,
				SGSTINR:    sgst,
				IGSTINR:    decimal.Zero,
				TotalINR:   grossINR,
			}, nil
		}
		taxable := grossINR
		cgst := taxable.Mul(halfRate).Div(hundred).Round(2)
		sgst := cgst
		return LineTaxBreakdown{
			TaxableINR: taxable,
			CGSTINR:    cgst,
			SGSTINR:    sgst,
			IGSTINR:    decimal.Zero,
			TotalINR:   taxable.Add(cgst).Add(sgst),
		}, nil

	case SupplyInterState, SupplyExportWithTax, SupplySEZ:
		if gstInclusive {
			divisor := decimal.NewFromInt(1).Add(gstRate.Div(hundred))
			estTaxable := grossINR.Div(divisor).Round(2)
			igst := estTaxable.Mul(gstRate).Div(hundred).Round(2)
			taxable := grossINR.Sub(igst)
			return LineTaxBreakdown{
				TaxableINR: taxable,
				CGSTINR:    decimal.Zero,
				SGSTINR:    decimal.Zero,
				IGSTINR:    igst,
				TotalINR:   grossINR,
			}, nil
		}
		taxable := grossINR
		igst := taxable.Mul(gstRate).Div(hundred).Round(2)
		return LineTaxBreakdown{
			TaxableINR: taxable,
			CGSTINR:    decimal.Zero,
			SGSTINR:    decimal.Zero,
			IGSTINR:    igst,
			TotalINR:   taxable.Add(igst),
		}, nil

	default:
		return LineTaxBreakdown{}, errors.New("unsupported supply_type: " + supplyType)
	}
}

// ResolveSupplyType infers Indian GST supply type from tenant state, party state/foreign flag, and LUT status.
func ResolveSupplyType(tenantState, partyState string, isForeign, hasLUT bool) string {
	if isForeign {
		if hasLUT {
			return SupplyExportLUT
		}
		return SupplyExportWithTax
	}
	ts := strings.TrimSpace(strings.ToUpper(tenantState))
	ps := strings.TrimSpace(strings.ToUpper(partyState))
	if ts != "" && ps != "" && ts != ps {
		return SupplyInterState
	}
	return SupplyIntraState
}
