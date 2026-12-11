package ledger

import (
	"errors"
	"regexp"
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

const gstinCharset = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

var gstinPattern = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)

// GSTStateNames maps 2-digit Indian GST state codes to state/UT names.
var GSTStateNames = map[string]string{
	"01": "Jammu & Kashmir",
	"02": "Himachal Pradesh",
	"03": "Punjab",
	"04": "Chandigarh",
	"05": "Uttarakhand",
	"06": "Haryana",
	"07": "Delhi",
	"08": "Rajasthan",
	"09": "Uttar Pradesh",
	"10": "Bihar",
	"11": "Sikkim",
	"12": "Arunachal Pradesh",
	"13": "Nagaland",
	"14": "Manipur",
	"15": "Mizoram",
	"16": "Tripura",
	"17": "Meghalaya",
	"18": "Assam",
	"19": "West Bengal",
	"20": "Jharkhand",
	"21": "Odisha",
	"22": "Chhattisgarh",
	"23": "Madhya Pradesh",
	"24": "Gujarat",
	"26": "Dadra & Nagar Haveli and Daman & Diu",
	"27": "Maharashtra",
	"29": "Karnataka",
	"30": "Goa",
	"31": "Lakshadweep",
	"32": "Kerala",
	"33": "Tamil Nadu",
	"34": "Puducherry",
	"35": "Andaman & Nicobar Islands",
	"36": "Telangana",
	"37": "Andhra Pradesh",
	"38": "Ladakh",
	"97": "Other Territory",
}

var panEntityLabels = map[byte]string{
	'P': "Proprietorship / Individual",
	'C': "Private / Public Limited Company",
	'F': "Partnership Firm / LLP",
	'H': "Hindu Undivided Family (HUF)",
	'A': "Association of Persons (AOP)",
	'B': "Body of Individuals (BOI)",
	'G': "Government Agency",
	'J': "Artificial Juridical Person",
	'L': "Local Authority",
	'T': "Trust",
}

// GSTINInfo contains the decoded metadata from a valid 15-character Indian GSTIN.
type GSTINInfo struct {
	GSTIN           string `json:"gstin"`
	StateCode       string `json:"state_code"`
	StateName       string `json:"state_name"`
	PAN             string `json:"pan"`
	EntityTypeCode  string `json:"entity_type_code"`
	EntityTypeLabel string `json:"entity_type_label"`
	RegistrationNo  string `json:"registration_no"`
	CheckDigit      string `json:"check_digit"`
}

// GSTINCheckDigit computes the official mod-36 GSTIN check digit for the first 14 characters.
func GSTINCheckDigit(first14 string) (string, error) {
	s := strings.ToUpper(strings.TrimSpace(first14))
	if len(s) != 14 {
		return "", errors.New("expected 14 characters for check digit calculation")
	}
	sum := 0
	for i := 0; i < 14; i++ {
		idx := strings.IndexByte(gstinCharset, s[i])
		if idx < 0 {
			return "", errors.New("invalid character in GSTIN")
		}
		weight := 1
		if i%2 == 1 {
			weight = 2
		}
		product := idx * weight
		sum += (product / 36) + (product % 36)
	}
	checkIdx := (36 - (sum % 36)) % 36
	return string(gstinCharset[checkIdx]), nil
}

// ValidateGSTIN validates structure, state code, and mod-36 check digit of an Indian GSTIN.
func ValidateGSTIN(input string) (GSTINInfo, error) {
	g := strings.ToUpper(strings.TrimSpace(input))
	if len(g) != 15 {
		return GSTINInfo{}, errors.New("GSTIN must be exactly 15 characters")
	}
	if !gstinPattern.MatchString(g) {
		return GSTINInfo{}, errors.New("GSTIN does not match 2-digit state + 10-char PAN + entity + Z + check digit")
	}
	stateCode := g[:2]
	stateName, ok := GSTStateNames[stateCode]
	if !ok {
		return GSTINInfo{}, errors.New("unknown GST state code: " + stateCode)
	}
	expected, err := GSTINCheckDigit(g[:14])
	if err != nil {
		return GSTINInfo{}, err
	}
	if g[14:15] != expected {
		return GSTINInfo{}, errors.New("GSTIN check digit mismatch: expected " + expected + ", got " + g[14:15])
	}
	pan := g[2:12]
	entCode := pan[3]
	entLabel := panEntityLabels[entCode]
	if entLabel == "" {
		entLabel = "Registered Entity"
	}
	return GSTINInfo{
		GSTIN:           g,
		StateCode:       stateCode,
		StateName:       stateName,
		PAN:             pan,
		EntityTypeCode:  string(entCode),
		EntityTypeLabel: entLabel,
		RegistrationNo:  g[12:13],
		CheckDigit:      expected,
	}, nil
}
