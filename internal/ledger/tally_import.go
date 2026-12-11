package ledger

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/shopspring/decimal"
)

// TallyImportMaster represents a normalized party/ledger master parsed from TallyPrime XML or JSON.
type TallyImportMaster struct {
	Name           string          `json:"name"`
	ParentGroup    string          `json:"parent_group"`
	GSTIN          string          `json:"gstin,omitempty"`
	StateName      string          `json:"state_name,omitempty"`
	Email          string          `json:"email,omitempty"`
	Phone          string          `json:"phone,omitempty"`
	UdyamNumber    string          `json:"udyam_number,omitempty"`
	OpeningBalance decimal.Decimal `json:"opening_balance"` // Positive = Debit, Negative = Credit (Tally convention: Dr negative or positive normalized below)
	IsDebit        bool            `json:"is_debit"`
	IsParty        bool            `json:"is_party"`
	PartyType      string          `json:"party_type,omitempty"` // CUSTOMER | VENDOR | BOTH
}

// TallyImportResult holds parsed masters and opening balance diagnostics from a Tally export.
type TallyImportResult struct {
	Format          string              `json:"format"`
	CompanyName     string              `json:"company_name,omitempty"`
	Masters         []TallyImportMaster `json:"masters"`
	TotalDebit      decimal.Decimal     `json:"total_debit"`
	TotalCredit     decimal.Decimal     `json:"total_credit"`
	Balanced        bool                `json:"balanced"`
	ImbalanceAmount decimal.Decimal     `json:"imbalance_amount"`
}

// ParseTallyImport auto-detects TallyPrime XML or JSON and parses masters + opening balances
// using exact decimal arithmetic (zero floats) and control-character sanitization.
func ParseTallyImport(raw []byte) (*TallyImportResult, error) {
	if len(raw) == 0 {
		return nil, errors.New("empty tally import payload")
	}
	if len(raw) > 25<<20 {
		return nil, errors.New("tally import payload exceeds 25MB limit")
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("empty tally import payload")
	}

	if trimmed[0] == '<' {
		return parseTallyXML(trimmed)
	}
	if trimmed[0] == '{' || trimmed[0] == '[' {
		return parseTallyJSON(trimmed)
	}
	return nil, errors.New("unsupported tally import format: expected XML or JSON")
}

type tallyEnvelopeXML struct {
	XMLName xml.Name `xml:"ENVELOPE"`
	Body    struct {
		ImportData struct {
			RequestDesc struct {
				StaticVariables struct {
					CompanyName string `xml:"SVCURRENTCOMPANY"`
				} `xml:"STATICVARIABLES"`
			} `xml:"REQUESTDESC"`
			RequestData struct {
				Messages []struct {
					Ledger *tallyLedgerXML `xml:"LEDGER"`
				} `xml:"TALLYMESSAGE"`
			} `xml:"REQUESTDATA"`
		} `xml:"IMPORTDATA"`
	} `xml:"BODY"`
}

type tallyLedgerXML struct {
	NameAttr       string `xml:"NAME,attr"`
	Name           string `xml:"NAME"`
	Parent         string `xml:"PARENT"`
	PartyGSTIN     string `xml:"PARTYGSTIN"`
	StateName      string `xml:"LEDSTATENAME"`
	Email          string `xml:"EMAIL"`
	Phone          string `xml:"LEDGERPHONE"`
	UdyamNumber    string `xml:"UDYAMREGNUMBER"`
	MSMEEnterprise string `xml:"TYPEOFENTERPRISE"`
	OpeningBalance string `xml:"OPENINGBALANCE"`
}

func parseTallyXML(raw []byte) (*TallyImportResult, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = true

	var env tallyEnvelopeXML
	if err := dec.Decode(&env); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse tally XML: %w", err)
	}

	res := &TallyImportResult{
		Format:      "TALLY_XML",
		CompanyName: sanitizeControl(env.Body.ImportData.RequestDesc.StaticVariables.CompanyName),
		TotalDebit:  decimal.Zero,
		TotalCredit: decimal.Zero,
	}

	for _, msg := range env.Body.ImportData.RequestData.Messages {
		if msg.Ledger == nil {
			continue
		}
		l := msg.Ledger
		name := sanitizeControl(firstNonEmpty(l.Name, l.NameAttr))
		if name == "" {
			continue
		}
		parent := sanitizeControl(l.Parent)
		amt, isDebit, err := parseTallyBalance(sanitizeControl(l.OpeningBalance))
		if err != nil {
			return nil, fmt.Errorf("ledger %q opening balance: %w", name, err)
		}

		isParty, partyType := classifyTallyGroup(parent)
		master := TallyImportMaster{
			Name:           name,
			ParentGroup:    parent,
			GSTIN:          strings.ToUpper(sanitizeControl(l.PartyGSTIN)),
			StateName:      sanitizeControl(l.StateName),
			Email:          sanitizeControl(l.Email),
			Phone:          sanitizeControl(l.Phone),
			UdyamNumber:    strings.ToUpper(sanitizeControl(l.UdyamNumber)),
			OpeningBalance: amt,
			IsDebit:        isDebit,
			IsParty:        isParty,
			PartyType:      partyType,
		}
		if amt.GreaterThan(decimal.Zero) {
			if isDebit {
				res.TotalDebit = res.TotalDebit.Add(amt)
			} else {
				res.TotalCredit = res.TotalCredit.Add(amt)
			}
		}
		res.Masters = append(res.Masters, master)
	}

	res.ImbalanceAmount = res.TotalDebit.Sub(res.TotalCredit).Abs()
	res.Balanced = res.ImbalanceAmount.IsZero()
	return res, nil
}

type tallyJSONPayload struct {
	CompanyName string `json:"company_name"`
	Ledgers     []struct {
		Name           string `json:"name"`
		ParentGroup    string `json:"parent_group"`
		GSTIN          string `json:"gstin"`
		StateName      string `json:"state_name"`
		Email          string `json:"email"`
		Phone          string `json:"phone"`
		UdyamNumber    string `json:"udyam_number"`
		OpeningBalance string `json:"opening_balance"` // e.g. "125000.00 Dr" or "-50000.00"
		DrCr           string `json:"dr_cr,omitempty"` // optional "DR" | "CR"
	} `json:"ledgers"`
}

func parseTallyJSON(raw []byte) (*TallyImportResult, error) {
	var payload tallyJSONPayload
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		return nil, fmt.Errorf("parse tally JSON: %w", err)
	}

	res := &TallyImportResult{
		Format:      "TALLY_JSON",
		CompanyName: sanitizeControl(payload.CompanyName),
		TotalDebit:  decimal.Zero,
		TotalCredit: decimal.Zero,
	}

	for _, l := range payload.Ledgers {
		name := sanitizeControl(l.Name)
		if name == "" {
			continue
		}
		balInput := strings.TrimSpace(sanitizeControl(l.OpeningBalance) + " " + sanitizeControl(l.DrCr))
		amt, isDebit, err := parseTallyBalance(balInput)
		if err != nil {
			return nil, fmt.Errorf("ledger %q opening balance: %w", name, err)
		}
		parent := sanitizeControl(l.ParentGroup)
		isParty, partyType := classifyTallyGroup(parent)

		master := TallyImportMaster{
			Name:           name,
			ParentGroup:    parent,
			GSTIN:          strings.ToUpper(sanitizeControl(l.GSTIN)),
			StateName:      sanitizeControl(l.StateName),
			Email:          sanitizeControl(l.Email),
			Phone:          sanitizeControl(l.Phone),
			UdyamNumber:    strings.ToUpper(sanitizeControl(l.UdyamNumber)),
			OpeningBalance: amt,
			IsDebit:        isDebit,
			IsParty:        isParty,
			PartyType:      partyType,
		}
		if amt.GreaterThan(decimal.Zero) {
			if isDebit {
				res.TotalDebit = res.TotalDebit.Add(amt)
			} else {
				res.TotalCredit = res.TotalCredit.Add(amt)
			}
		}
		res.Masters = append(res.Masters, master)
	}

	res.ImbalanceAmount = res.TotalDebit.Sub(res.TotalCredit).Abs()
	res.Balanced = res.ImbalanceAmount.IsZero()
	return res, nil
}

// parseTallyBalance parses Tally opening balance strings like "-45000.00" (Dr in Tally XML),
// "45000.00" (Cr in Tally XML), "45000.00 Dr", or "45000.00 Cr" without using floats.
func parseTallyBalance(raw string) (amount decimal.Decimal, isDebit bool, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return decimal.Zero, true, nil
	}
	upper := strings.ToUpper(s)
	explicitDr := strings.HasSuffix(upper, "DR")
	explicitCr := strings.HasSuffix(upper, "CR")
	if explicitDr || explicitCr {
		s = strings.TrimSpace(s[:len(s)-2])
	}
	s = strings.ReplaceAll(s, ",", "")
	val, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero, false, err
	}
	if val.IsZero() {
		return decimal.Zero, true, nil
	}
	if explicitDr {
		return val.Abs(), true, nil
	}
	if explicitCr {
		return val.Abs(), false, nil
	}
	// Tally XML convention: negative numbers denote Debit balances, positive denote Credit balances.
	if val.IsNegative() {
		return val.Abs(), true, nil
	}
	return val, false, nil
}

func classifyTallyGroup(parent string) (isParty bool, partyType string) {
	p := strings.ToLower(parent)
	switch {
	case strings.Contains(p, "sundry debtor"):
		return true, "CUSTOMER"
	case strings.Contains(p, "sundry creditor"):
		return true, "VENDOR"
	default:
		return false, ""
	}
}

func sanitizeControl(s string) string {
	s = strings.TrimSpace(s)
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
