package reports

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
)

// ExportTallyXML generates a TallyPrime-compatible XML file containing ledger accounts and posted FY vouchers.
func (s *Service) ExportTallyXML(ctx context.Context, tenantID uuid.UUID, fy string) ([]byte, error) {
	if fy == "" {
		fy = platformdb.IndianFY(time.Now())
	}

	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	buf.WriteString(`<ENVELOPE><HEADER><TALLYREQUEST>Import Data</TALLYREQUEST></HEADER><BODY><IMPORTDATA><REQUESTDESC><REPORTNAME>All Masters</REPORTNAME></REQUESTDESC><REQUESTDATA>`)

	err := platformdb.WithTenantTx(ctx, s.pool, tenantID, uuid.Nil, "READER", func(tx pgx.Tx) error {
		accRows, err := tx.Query(ctx, `
			SELECT code, name, account_type::text FROM accounts WHERE tenant_id = $1 AND active = TRUE ORDER BY code ASC
		`, tenantID)
		if err != nil {
			return err
		}
		for accRows.Next() {
			var code, name, accType string
			if err := accRows.Scan(&code, &name, &accType); err != nil {
				accRows.Close()
				return err
			}
			parent := mapTallyParent(accType, code)
			buf.WriteString(`<TALLYMESSAGE xmlns:UDF="TallyUDF"><LEDGER NAME="` + xmlEscape(name) + `" ACTION="Create">`)
			buf.WriteString(`<NAME>` + xmlEscape(name) + `</NAME><PARENT>` + xmlEscape(parent) + `</PARENT>`)
			buf.WriteString(`</LEDGER></TALLYMESSAGE>`)
		}
		accRows.Close()

		vRows, err := tx.Query(ctx, `
			SELECT v.id, v.voucher_number, v.voucher_type::text, to_char(v.voucher_date, 'YYYYMMDD'), v.narration
			FROM vouchers v
			WHERE v.tenant_id = $1 AND v.financial_year = $2 AND v.status IN ('POSTED', 'REVERSED')
			ORDER BY v.voucher_date ASC, v.voucher_number ASC
		`, tenantID, fy)
		if err != nil {
			return err
		}
		type vHead struct {
			id      uuid.UUID
			num     string
			vType   string
			dateStr string
			narr    string
		}
		var vouchers []vHead
		for vRows.Next() {
			var vh vHead
			if err := vRows.Scan(&vh.id, &vh.num, &vh.vType, &vh.dateStr, &vh.narr); err != nil {
				vRows.Close()
				return err
			}
			vouchers = append(vouchers, vh)
		}
		vRows.Close()

		for _, vh := range vouchers {
			tallyType := mapTallyVoucherType(vh.vType)
			buf.WriteString(`<TALLYMESSAGE xmlns:UDF="TallyUDF"><VOUCHER VCHTYPE="` + xmlEscape(tallyType) + `" ACTION="Create">`)
			buf.WriteString(`<DATE>` + vh.dateStr + `</DATE>`)
			buf.WriteString(`<VOUCHERNUMBER>` + xmlEscape(vh.num) + `</VOUCHERNUMBER>`)
			buf.WriteString(`<VOUCHERTYPENAME>` + xmlEscape(tallyType) + `</VOUCHERTYPENAME>`)
			buf.WriteString(`<NARRATION>` + xmlEscape(vh.narr) + `</NARRATION>`)

			leRows, err := tx.Query(ctx, `
				SELECT a.name, le.debit_inr, le.credit_inr
				FROM ledger_entries le
				JOIN accounts a ON a.id = le.account_id
				WHERE le.tenant_id = $1 AND le.voucher_id = $2
				ORDER BY le.line_no ASC
			`, tenantID, vh.id)
			if err != nil {
				return err
			}
			for leRows.Next() {
				var accName string
				var dr, cr decimal.Decimal
				if err := leRows.Scan(&accName, &dr, &cr); err != nil {
					leRows.Close()
					return err
				}
				isDeemedPositive := "No"
				amtStr := cr.StringFixed(2)
				if dr.IsPositive() {
					isDeemedPositive = "Yes"
					amtStr = "-" + dr.StringFixed(2)
				}
				buf.WriteString(`<ALLLEDGERENTRIES.LIST>`)
				buf.WriteString(`<LEDGERNAME>` + xmlEscape(accName) + `</LEDGERNAME>`)
				buf.WriteString(`<ISDEEMEDPOSITIVE>` + isDeemedPositive + `</ISDEEMEDPOSITIVE>`)
				buf.WriteString(`<AMOUNT>` + amtStr + `</AMOUNT>`)
				buf.WriteString(`</ALLLEDGERENTRIES.LIST>`)
			}
			leRows.Close()
			buf.WriteString(`</VOUCHER></TALLYMESSAGE>`)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	buf.WriteString(`</REQUESTDATA></IMPORTDATA></BODY></ENVELOPE>`)
	return buf.Bytes(), nil
}

func mapTallyParent(accType, code string) string {
	switch accType {
	case "ASSET":
		if strings.HasPrefix(code, "10") {
			return "Bank Accounts"
		}
		if strings.HasPrefix(code, "11") {
			return "Sundry Debtors"
		}
		if strings.HasPrefix(code, "15") {
			return "Fixed Assets"
		}
		return "Current Assets"
	case "LIABILITY":
		if strings.HasPrefix(code, "20") {
			return "Sundry Creditors"
		}
		return "Duties & Taxes"
	case "EQUITY":
		return "Capital Account"
	case "INCOME":
		return "Sales Accounts"
	case "EXPENSE":
		return "Indirect Expenses"
	default:
		return fmt.Sprintf("Primary (%s)", accType)
	}
}

func mapTallyVoucherType(vType string) string {
	switch vType {
	case "SALES":
		return "Sales"
	case "PURCHASE":
		return "Purchase"
	case "RECEIPT":
		return "Receipt"
	case "PAYMENT":
		return "Payment"
	case "CREDIT_NOTE":
		return "Credit Note"
	case "DEBIT_NOTE":
		return "Debit Note"
	case "CONTRA":
		return "Contra"
	default:
		return "Journal"
	}
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
