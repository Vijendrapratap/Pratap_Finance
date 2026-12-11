package ledger

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestComputeLineGST_IntraStateEquality(t *testing.T) {
	// 0.25% GST on ₹100.00 -> halfRate 0.125% -> 0.13 CGST + 0.13 SGST = 0.26 GST, never uneven halves.
	res, err := ComputeLineGST(
		decimal.NewFromInt(1),
		decimal.NewFromInt(100),
		decimal.Zero,
		decimal.NewFromInt(1),
		decimal.RequireFromString("0.25"),
		SupplyIntraState,
		false,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.CGSTINR.Equal(res.SGSTINR) {
		t.Fatalf("CGST (%s) != SGST (%s)", res.CGSTINR, res.SGSTINR)
	}
	if !res.TotalINR.Equal(res.TaxableINR.Add(res.CGSTINR).Add(res.SGSTINR)) {
		t.Fatalf("total %s does not equal taxable + cgst + sgst", res.TotalINR)
	}
}

func TestComputeLineGST_InclusiveZeroDrift(t *testing.T) {
	gross := decimal.RequireFromString("100.00")
	res, err := ComputeLineGST(
		decimal.NewFromInt(1),
		gross,
		decimal.Zero,
		decimal.NewFromInt(1),
		decimal.NewFromInt(18),
		SupplyIntraState,
		true,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.TotalINR.Equal(gross) {
		t.Fatalf("inclusive total = %s, want %s", res.TotalINR, gross)
	}
	if !res.CGSTINR.Equal(res.SGSTINR) {
		t.Fatalf("CGST (%s) != SGST (%s)", res.CGSTINR, res.SGSTINR)
	}
	if !res.TaxableINR.Add(res.CGSTINR).Add(res.SGSTINR).Equal(gross) {
		t.Fatalf("components %s + %s + %s != %s", res.TaxableINR, res.CGSTINR, res.SGSTINR, gross)
	}
}

func TestComputeLineGST_ExportLUT(t *testing.T) {
	res, err := ComputeLineGST(
		decimal.NewFromInt(1),
		decimal.NewFromInt(5000),
		decimal.Zero,
		decimal.RequireFromString("84.50"),
		decimal.NewFromInt(18),
		SupplyExportLUT,
		false,
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.CGSTINR.IsZero() || !res.SGSTINR.IsZero() || !res.IGSTINR.IsZero() {
		t.Fatalf("expected zero GST under export LUT, got cgst=%s sgst=%s igst=%s", res.CGSTINR, res.SGSTINR, res.IGSTINR)
	}
	want := decimal.RequireFromString("422500.00")
	if !res.TotalINR.Equal(want) {
		t.Fatalf("got %s, want %s", res.TotalINR, want)
	}
}
