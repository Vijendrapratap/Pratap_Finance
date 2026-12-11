package ledger

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestParseTallyXMLAndJSON(t *testing.T) {
	xmlInput := []byte(`
<ENVELOPE>
  <BODY>
    <IMPORTDATA>
      <REQUESTDESC>
        <STATICVARIABLES>
          <SVCURRENTCOMPANY>Pratap AI OPC Pvt Ltd</SVCURRENTCOMPANY>
        </STATICVARIABLES>
      </REQUESTDESC>
      <REQUESTDATA>
        <TALLYMESSAGE>
          <LEDGER NAME="Acme US LLC">
            <NAME>Acme US LLC</NAME>
            <PARENT>Sundry Debtors</PARENT>
            <OPENINGBALANCE>-125000.50</OPENINGBALANCE>
          </LEDGER>
        </TALLYMESSAGE>
        <TALLYMESSAGE>
          <LEDGER NAME="Zeta MSME Vendors">
            <NAME>Zeta MSME Vendors</NAME>
            <PARENT>Sundry Creditors</PARENT>
            <PARTYGSTIN>09ABCDE1234F1Z5</PARTYGSTIN>
            <UDYAMREGNUMBER>UDYAM-UP-50-0012345</UDYAMREGNUMBER>
            <OPENINGBALANCE>125000.50</OPENINGBALANCE>
          </LEDGER>
        </TALLYMESSAGE>
      </REQUESTDATA>
    </IMPORTDATA>
  </BODY>
</ENVELOPE>`)

	res, err := ParseTallyImport(xmlInput)
	if err != nil {
		t.Fatalf("ParseTallyImport XML: %v", err)
	}
	if !res.Balanced {
		t.Fatalf("expected balanced opening trial, imbalance=%s", res.ImbalanceAmount)
	}
	if len(res.Masters) != 2 {
		t.Fatalf("expected 2 masters, got %d", len(res.Masters))
	}
	if res.Masters[0].PartyType != "CUSTOMER" || !res.Masters[0].IsDebit {
		t.Fatalf("expected Acme US LLC to be CUSTOMER Debit, got %+v", res.Masters[0])
	}
	if res.Masters[1].PartyType != "VENDOR" || res.Masters[1].IsDebit || res.Masters[1].UdyamNumber != "UDYAM-UP-50-0012345" {
		t.Fatalf("unexpected vendor master: %+v", res.Masters[1])
	}
	if !res.TotalDebit.Equal(decimal.RequireFromString("125000.50")) {
		t.Fatalf("unexpected total debit: %s", res.TotalDebit)
	}

	jsonInput := []byte(`{
		"company_name": "Pratap AI OPC",
		"ledgers": [
			{"name": "HDFC Bank", "parent_group": "Bank Accounts", "opening_balance": "50000.00 Dr"},
			{"name": "Share Capital", "parent_group": "Capital Account", "opening_balance": "50000.00 Cr"}
		]
	}`)
	jres, err := ParseTallyImport(jsonInput)
	if err != nil {
		t.Fatalf("ParseTallyImport JSON: %v", err)
	}
	if !jres.Balanced || jres.Format != "TALLY_JSON" {
		t.Fatalf("expected balanced TALLY_JSON, got %+v", jres)
	}
}
