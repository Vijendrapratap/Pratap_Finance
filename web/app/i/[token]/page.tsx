"use client";

import { useEffect, useState } from "react";
import { useParams } from "next/navigation";
import { Mark, Money } from "@/components/ui";
import { api } from "@/lib/api";
import { paise } from "@/lib/money";
import type { Invoice } from "@/lib/types";

export default function PublicInvoicePage() {
  const { token } = useParams<{ token: string }>();
  const [data, setData] = useState<{
    company_name: string;
    company_gstin?: string;
    bank_name?: string;
    bank_account_no?: string;
    bank_ifsc?: string;
    invoice: Invoice;
  } | null>(null);
  const [err, setErr] = useState("");

  useEffect(() => {
    if (!token) return;
    api.publicInvoice(token).then(setData).catch((e) => setErr(e instanceof Error ? e.message : "Link unavailable"));
  }, [token]);

  if (err) {
    return (
      <main className="main" style={{ margin: "0 auto" }}>
        <p className="kicker">FinOS Public Invoice</p>
        <h1>Invoice link unavailable</h1>
        <p className="lede">{err}</p>
      </main>
    );
  }

  if (!data) {
    return (
      <main className="main" style={{ margin: "0 auto" }}>
        <p className="lede">Loading invoice…</p>
      </main>
    );
  }

  const inv = data.invoice;
  const remaining = Math.max(0, paise(inv.total_inr) - paise(inv.amount_paid_inr));
  const upiURI =
    inv.upi_id && remaining > 0
      ? `upi://pay?pa=${encodeURIComponent(inv.upi_id)}&pn=${encodeURIComponent(data.company_name)}&am=${(remaining / 100).toFixed(2)}&cu=INR&tn=${encodeURIComponent(inv.invoice_number)}`
      : "";

  return (
    <main className="main" style={{ margin: "0 auto" }}>
      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-end", gap: 16 }}>
        <div>
          <p className="kicker">{data.company_name}{data.company_gstin ? ` · GSTIN ${data.company_gstin}` : ""}</p>
          <h1>Invoice {inv.invoice_number}</h1>
          <p className="lede">Billed to {inv.party_name} · Date {inv.invoice_date} · Due {inv.due_date}</p>
        </div>
        <div className="row-actions">
          <Mark tone={inv.payment_status === "PAID" ? "ok" : "wait"}>{inv.payment_status}</Mark>
          <button className="btn-quiet" type="button" onClick={() => window.print()}>Print / Save PDF</button>
        </div>
      </div>

      {inv.lut_arn ? (
        <div style={{ marginTop: 18, padding: "10px 14px", background: "var(--bone)", borderRadius: 8, fontSize: 13 }}>
          Supply meant for export under LUT ARN <strong className="num">{inv.lut_arn}</strong> without payment of IGST.
        </div>
      ) : null}

      <div className="sheet">
        <table className="khata">
          <thead>
            <tr>
              <th>Description</th>
              <th>SAC</th>
              <th className="num">Qty</th>
              <th className="num">Taxable (₹)</th>
              <th className="num">Total (₹)</th>
            </tr>
          </thead>
          <tbody>
            {(inv.lines ?? []).map((l) => (
              <tr key={l.id}>
                <td>{l.description}</td>
                <td className="num">{l.hsn_sac_code}</td>
                <td className="num">{Number(l.quantity)}</td>
                <td className="num"><Money value={paise(l.taxable_inr)} /></td>
                <td className="num"><Money value={paise(l.line_total_inr)} /></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <ul className="ruled">
        <li><span>Subtotal</span><b>₹<Money value={paise(inv.subtotal_inr)} /></b></li>
        {paise(inv.cgst_inr) > 0 ? <li><span>CGST</span><b>₹<Money value={paise(inv.cgst_inr)} /></b></li> : null}
        {paise(inv.sgst_inr) > 0 ? <li><span>SGST</span><b>₹<Money value={paise(inv.sgst_inr)} /></b></li> : null}
        {paise(inv.igst_inr) > 0 ? <li><span>IGST</span><b>₹<Money value={paise(inv.igst_inr)} /></b></li> : null}
        <li><span>Total ({inv.currency})</span><b>₹<Money value={paise(inv.total_inr)} /></b></li>
        <li><span>Balance Due</span><b>₹<Money value={remaining} /></b></li>
      </ul>

      {upiURI || data.bank_account_no ? (
        <div className="sheet" style={{ padding: 18 }}>
          <p className="kicker">Payment Instructions</p>
          {data.bank_account_no ? (
            <p style={{ margin: "8px 0 0", fontSize: 14 }}>
              Bank Transfer: <strong>{data.bank_name}</strong> · A/C <span className="num">{data.bank_account_no}</span> · IFSC <span className="num">{data.bank_ifsc}</span>
            </p>
          ) : null}
          {upiURI ? (
            <div style={{ marginTop: 12, display: "flex", alignItems: "center", gap: 12, flexWrap: "wrap" }}>
              <a className="btn" href={upiURI}>Pay via UPI App ({inv.upi_id})</a>
              <span className="num" style={{ color: "var(--stone)", fontSize: 12 }}>UPI ID: {inv.upi_id}</span>
            </div>
          ) : null}
        </div>
      ) : null}
    </main>
  );
}
