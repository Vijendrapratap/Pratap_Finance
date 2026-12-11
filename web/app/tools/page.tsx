"use client";

import Link from "next/link";
import { useEffect, useMemo, useState } from "react";
import { Mark, Money } from "@/components/ui";
import { api } from "@/lib/api";
import {
  GST_STATE_NAMES,
  buildPaymentReminderText,
  buildWhatsAppLink,
  calculateGSTPaise,
  checkEInvoiceAndEWay,
  upcomingComplianceDates,
  validateGSTIN,
} from "@/lib/indian-tax";
import { useSession } from "@/lib/session";
import type { HSNSACCode } from "@/lib/types";

type ToolTab = "gstin" | "calc" | "dates" | "einvoice" | "hsn";

const TABS: Array<{ id: ToolTab; label: string }> = [
  { id: "gstin", label: "GSTIN Validator" },
  { id: "calc", label: "GST & USD→INR Calculator" },
  { id: "dates", label: "Due Dates Calendar" },
  { id: "einvoice", label: "E-Invoice & E-Way Guard" },
  { id: "hsn", label: "SAC/HSN & Reminder Builder" },
];

export default function ToolsPage() {
  const { session } = useSession();
  const [tab, setTab] = useState<ToolTab>("gstin");

  return (
    <div style={{ minHeight: "100vh", background: "var(--canvas)", color: "var(--ink)" }}>
      <header
        style={{
          borderBottom: "1px solid var(--hairline)",
          background: "var(--paper)",
          padding: "14px 28px",
          display: "flex",
          justifyContent: "space-between",
          alignItems: "center",
          gap: 16,
          flexWrap: "wrap",
        }}
      >
        <div style={{ display: "flex", alignItems: "baseline", gap: 18 }}>
          <Link className="wordmark" href={session ? "/position" : "/sign-in"}>
            Fin<span>OS</span>
          </Link>
          <span style={{ fontSize: 13, color: "var(--stone)" }}>
            Indian Startup Compliance & Accounting Utilities
          </span>
        </div>
        <div className="row-actions">
          {session ? (
            <Link className="btn" href="/position">Back to Desk</Link>
          ) : (
            <>
              <Link className="btn-quiet" href="/sign-in">Sign in</Link>
              <Link className="btn" href="/sign-in">Open Free Workspace</Link>
            </>
          )}
        </div>
      </header>

      <main className="page" style={{ maxWidth: 1080, margin: "0 auto", paddingTop: 28 }}>
        <div style={{ marginBottom: 20 }}>
          <p className="kicker">Zero-Bloat Financial Utilities</p>
          <h1 style={{ margin: "4px 0 8px" }}>GST, E-Invoice, FX & Compliance Workbench</h1>
          <p className="lede" style={{ maxWidth: 760 }}>
            Every calculation runs with deterministic integer math in Indian Rupees and paise—no rounded estimates or signup gates.
          </p>
        </div>

        <div className="row-actions" role="tablist" aria-label="Tax utilities" style={{ marginBottom: 22 }}>
          {TABS.map((t) => (
            <button
              key={t.id}
              role="tab"
              aria-selected={tab === t.id}
              type="button"
              className={tab === t.id ? "btn" : "btn-quiet"}
              onClick={() => setTab(t.id)}
            >
              {t.label}
            </button>
          ))}
        </div>

        {tab === "gstin" ? <GSTINValidatorTool /> : null}
        {tab === "calc" ? <GSTAndFXCalculator /> : null}
        {tab === "dates" ? <DueDatesTool /> : null}
        {tab === "einvoice" ? <EInvoiceTool /> : null}
        {tab === "hsn" ? <HSNAndReminderTool /> : null}
      </main>
    </div>
  );
}

function GSTINValidatorTool() {
  const [input, setInput] = useState("27AABCU9603R1ZN");
  const result = useMemo(() => (input.trim() ? validateGSTIN(input) : null), [input]);

  return (
    <section className="sheet" style={{ padding: 24 }}>
      <p className="kicker">Mod-36 Official Check-Digit Verification</p>
      <h2 style={{ margin: "4px 0 12px" }}>Verify any 15-character Indian GSTIN</h2>
      <div style={{ display: "flex", gap: 10, flexWrap: "wrap", alignItems: "center" }}>
        <input
          className="field num"
          style={{ maxWidth: 320, fontSize: 16 }}
          maxLength={15}
          value={input}
          placeholder="27AABCU9603R1ZN"
          onChange={(e) => setInput(e.target.value.toUpperCase().replace(/\s+/g, ""))}
        />
        <button className="btn-quiet" type="button" onClick={() => setInput("27AABCU9603R1ZN")}>Sample Maharashtra</button>
        <button className="btn-quiet" type="button" onClick={() => setInput("29AAACC1206D1ZC")}>Sample Karnataka</button>
        <button className="btn-quiet" type="button" onClick={() => setInput("27AABCU9603R1Z0")}>Test bad checksum</button>
      </div>

      {result ? (
        <div style={{ marginTop: 18 }}>
          <div style={{ display: "flex", alignItems: "center", gap: 10, marginBottom: 12 }}>
            <Mark tone={result.valid ? "ok" : "late"}>
              {result.valid ? "VALID GSTIN CHECKSUM" : "INVALID GSTIN"}
            </Mark>
            {!result.valid ? <span style={{ color: "var(--late)", fontSize: 14 }}>{result.error}</span> : null}
          </div>

          {result.valid ? (
            <ul className="ruled" style={{ maxWidth: 680 }}>
              <li><span>State & Code</span><b>{result.stateCode} · {result.stateName}</b></li>
              <li><span>Embedded PAN</span><b className="num">{result.pan}</b></li>
              <li><span>Legal Constitution</span><b>{result.entityTypeLabel} (PAN 4th char {result.entityTypeCode})</b></li>
              <li><span>State Registration #</span><b className="num">{result.registrationNo} (Check digit {result.checkDigit})</b></li>
            </ul>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}

function GSTAndFXCalculator() {
  const [currency, setCurrency] = useState<"INR" | "USD" | "EUR" | "GBP" | "AED">("INR");
  const [fxRate, setFxRate] = useState("1");
  const [fxNote, setFxNote] = useState("");
  const [amountStr, setAmountStr] = useState("100000");
  const [rate, setRate] = useState(18);
  const [supply, setSupply] = useState<"INTRA_STATE" | "INTER_STATE" | "EXPORT_LUT">("INTRA_STATE");
  const [inclusive, setInclusive] = useState(false);

  async function selectCurrency(next: "INR" | "USD" | "EUR" | "GBP" | "AED") {
    setCurrency(next);
    if (next === "INR") {
      setFxRate("1");
      setFxNote("");
      if (supply === "EXPORT_LUT") setSupply("INTRA_STATE");
      return;
    }
    setSupply("EXPORT_LUT");
    setInclusive(false);
    try {
      const q = await api.fxRate(next, "INR");
      setFxRate(q.rate);
      setFxNote(q.source === "live_reference" ? "Live reference FX rate" : "Indicative fallback FX rate");
    } catch {
      setFxRate(next === "USD" ? "84.50" : "92.00");
      setFxNote("Fallback rate (editable)");
    }
  }

  const inrPaiseInput = Math.round(Number(amountStr || 0) * Number(fxRate || 1) * 100);
  const calc = calculateGSTPaise(inrPaiseInput, rate, supply, inclusive);

  return (
    <section className="sheet" style={{ padding: 24 }}>
      <p className="kicker">Zero-Drift Paise GST & Export FX Math</p>
      <h2 style={{ margin: "4px 0 14px" }}>Inclusive / Exclusive GST & USD→INR Estimator</h2>

      <div className="grid-2">
        <label className="lbl">
          Currency & FX to INR
          <div style={{ display: "grid", gridTemplateColumns: "110px 1fr", gap: 8 }}>
            <select className="field" value={currency} onChange={(e) => selectCurrency(e.target.value as typeof currency)}>
              <option value="INR">INR (₹)</option>
              <option value="USD">USD ($)</option>
              <option value="EUR">EUR (€)</option>
              <option value="GBP">GBP (£)</option>
              <option value="AED">AED</option>
            </select>
            <input className="field num" value={fxRate} onChange={(e) => setFxRate(e.target.value)} disabled={currency === "INR"} />
          </div>
          {fxNote ? <span style={{ fontSize: 12, color: "var(--stone)", fontWeight: 400 }}>{fxNote}</span> : null}
        </label>

        <label className="lbl">
          Amount ({currency})
          <input className="field num" value={amountStr} onChange={(e) => setAmountStr(e.target.value)} />
        </label>
      </div>

      <div className="grid-2" style={{ marginTop: 12 }}>
        <div className="lbl">
          Supply Type
          <div className="bind three" style={{ width: "100%" }}>
            <button type="button" data-on={supply === "INTRA_STATE"} onClick={() => setSupply("INTRA_STATE")}>Intra-State</button>
            <button type="button" data-on={supply === "INTER_STATE"} onClick={() => setSupply("INTER_STATE")}>Inter-State</button>
            <button type="button" data-on={supply === "EXPORT_LUT"} onClick={() => setSupply("EXPORT_LUT")}>Export LUT (0%)</button>
          </div>
        </div>

        <div className="lbl">
          GST Slab
          <div className="row-actions" style={{ marginTop: 2 }}>
            {[0, 5, 12, 18, 28].map((r) => (
              <button
                key={r}
                type="button"
                className={rate === r ? "btn" : "btn-quiet"}
                style={{ padding: "6px 12px" }}
                onClick={() => setRate(r)}
                disabled={supply === "EXPORT_LUT"}
              >
                {r}%
              </button>
            ))}
          </div>
        </div>
      </div>

      <label className="check" style={{ marginTop: 14 }}>
        <input type="checkbox" checked={inclusive} onChange={(e) => setInclusive(e.target.checked)} disabled={supply === "EXPORT_LUT"} />
        Tax-Inclusive (entered price already includes GST — back-compute taxable base)
      </label>

      <ul className="ruled" style={{ marginTop: 16, maxWidth: 680 }}>
        <li><span>Taxable Value (INR)</span><b>₹<Money value={calc.taxablePaise} /></b></li>
        {calc.cgstPaise > 0 ? <li><span>CGST ({rate / 2}%)</span><b>₹<Money value={calc.cgstPaise} /></b></li> : null}
        {calc.sgstPaise > 0 ? <li><span>SGST ({rate / 2}%)</span><b>₹<Money value={calc.sgstPaise} /></b></li> : null}
        {calc.igstPaise > 0 ? <li><span>IGST ({rate}%)</span><b>₹<Money value={calc.igstPaise} /></b></li> : null}
        <li><span>Total GST</span><b>₹<Money value={calc.totalTaxPaise} /></b></li>
        <li><span>Total Invoice Value (INR)</span><b>₹<Money value={calc.totalPaise} /></b></li>
      </ul>
    </section>
  );
}

function DueDatesTool() {
  const [stateCode, setStateCode] = useState("27");
  const [qrmp, setQrmp] = useState(false);
  const dates = useMemo(() => upcomingComplianceDates({ stateCode, qrmp }), [stateCode, qrmp]);

  return (
    <section className="sheet" style={{ padding: 24 }}>
      <p className="kicker">Personalised GST, TDS & Advance Tax Schedule</p>
      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 12, flexWrap: "wrap", marginBottom: 16 }}>
        <h2 style={{ margin: 0 }}>Upcoming Statutory Deadlines</h2>
        <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
          <select className="field" style={{ width: 220 }} value={stateCode} onChange={(e) => setStateCode(e.target.value)}>
            {Object.entries(GST_STATE_NAMES).map(([code, name]) => (
              <option key={code} value={code}>{code} · {name}</option>
            ))}
          </select>
          <div className="bind" style={{ width: 200 }}>
            <button type="button" data-on={!qrmp} onClick={() => setQrmp(false)}>Monthly</button>
            <button type="button" data-on={qrmp} onClick={() => setQrmp(true)}>QRMP</button>
          </div>
        </div>
      </div>

      <table className="khata">
        <thead>
          <tr>
            <th>Due Date</th>
            <th>Return / Challan</th>
            <th>Period</th>
            <th>Details</th>
            <th>Countdown</th>
          </tr>
        </thead>
        <tbody>
          {dates.map((d) => (
            <tr key={d.id}>
              <td className="num"><strong>{d.dueLabel}</strong></td>
              <td>{d.filing}</td>
              <td>{d.periodLabel}</td>
              <td style={{ color: "var(--stone)" }}>{d.note}</td>
              <td>
                <Mark tone={d.status === "OVERDUE" ? "late" : d.status === "DUE_SOON" ? "wait" : "ok"}>
                  {d.daysLeft < 0 ? `${Math.abs(d.daysLeft)}d overdue` : d.daysLeft === 0 ? "Today" : `In ${d.daysLeft} days`}
                </Mark>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}

function EInvoiceTool() {
  const [turnover, setTurnover] = useState("6");
  const [txType, setTxType] = useState<"B2B" | "B2C" | "EXPORT">("B2B");
  const [nature, setNature] = useState<"SERVICES" | "GOODS">("SERVICES");
  const [valueINR, setValueINR] = useState("120000");
  const [interState, setInterState] = useState(true);
  const [exempt, setExempt] = useState(false);

  const check = checkEInvoiceAndEWay({
    annualTurnoverCrores: Number(turnover || 0),
    transactionType: txType,
    supplyNature: nature,
    invoiceValueINR: Number(valueINR || 0),
    interState,
    exemptSector: exempt,
  });

  return (
    <section className="sheet" style={{ padding: 24 }}>
      <p className="kicker">CBIC Threshold Rules (₹5 Cr / ₹10 Cr 30-Day IRP & ₹50,000 E-Way Bill)</p>
      <h2 style={{ margin: "4px 0 14px" }}>Do you need an IRN E-Invoice or E-Way Bill?</h2>

      <div className="grid-2">
        <label className="lbl">
          Highest Annual Turnover Since FY 2017-18 (₹ Crore)
          <input className="field num" value={turnover} onChange={(e) => setTurnover(e.target.value)} />
        </label>
        <label className="lbl">
          Consignment / Invoice Value (₹)
          <input className="field num" value={valueINR} onChange={(e) => setValueINR(e.target.value)} />
        </label>
      </div>

      <div className="grid-2" style={{ marginTop: 12 }}>
        <div className="lbl">
          Transaction Type
          <div className="bind three" style={{ width: "100%" }}>
            <button type="button" data-on={txType === "B2B"} onClick={() => setTxType("B2B")}>B2B</button>
            <button type="button" data-on={txType === "EXPORT"} onClick={() => setTxType("EXPORT")}>Export</button>
            <button type="button" data-on={txType === "B2C"} onClick={() => setTxType("B2C")}>B2C</button>
          </div>
        </div>
        <div className="lbl">
          Supply Nature
          <div className="bind" style={{ width: "100%" }}>
            <button type="button" data-on={nature === "SERVICES"} onClick={() => setNature("SERVICES")}>Software / Services</button>
            <button type="button" data-on={nature === "GOODS"} onClick={() => setNature("GOODS")}>Physical Goods</button>
          </div>
        </div>
      </div>

      <div style={{ display: "flex", gap: 18, marginTop: 12, flexWrap: "wrap" }}>
        <label className="check">
          <input type="checkbox" checked={interState} onChange={(e) => setInterState(e.target.checked)} />
          Inter-state movement
        </label>
        <label className="check">
          <input type="checkbox" checked={exempt} onChange={(e) => setExempt(e.target.checked)} />
          Exempt sector (SEZ unit, Bank/NBFC, GTA, Passenger transport)
        </label>
      </div>

      <div style={{ marginTop: 18, padding: 16, borderRadius: 10, border: "1px solid var(--hairline)", background: "var(--canvas)" }}>
        <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
          <Mark tone={check.eInvoiceMandatory || check.eWayBillRequired ? "wait" : "ok"}>{check.headline}</Mark>
          {check.irp30DayRule ? <Mark tone="late">30-Day IRP Limit</Mark> : null}
        </div>
        <ul style={{ margin: "10px 0 0", paddingLeft: 18, fontSize: 14, color: "var(--stone)" }}>
          {check.reasons.map((r) => (
            <li key={r} style={{ marginBottom: 4 }}>{r}</li>
          ))}
        </ul>
      </div>
    </section>
  );
}

function HSNAndReminderTool() {
  const [query, setQuery] = useState("");
  const [rows, setRows] = useState<HSNSACCode[]>([]);
  const [company, setCompany] = useState("Kalakriti Studio Pvt Ltd");
  const [party, setParty] = useState("Zepto Cloud Pvt Ltd");
  const [invNo, setInvNo] = useState("INV-2627-014");
  const [amtINR, setAmtINR] = useState("141600");
  const [upi, setUpi] = useState("kalakriti@icici");
  const [phone, setPhone] = useState("");
  const [days, setDays] = useState("7");
  const [copied, setCopied] = useState("");

  useEffect(() => {
    api.hsnSac(query).then(setRows).catch(() => {});
  }, [query]);

  const reminder = useMemo(
    () =>
      buildPaymentReminderText({
        companyName: company,
        invoiceNumber: invNo,
        partyName: party,
        amountDuePaise: Math.round(Number(amtINR || 0) * 100),
        daysOverdue: Number(days || 0),
        upiId: upi || undefined,
      }),
    [company, invNo, party, amtINR, days, upi],
  );

  return (
    <div style={{ display: "grid", gap: 22 }}>
      <section className="sheet" style={{ padding: 24 }}>
        <p className="kicker">40+ Startup, SaaS, Consulting & Tech Hardware Codes</p>
        <h2 style={{ margin: "4px 0 12px" }}>SAC & HSN Code Finder</h2>
        <input
          className="field"
          placeholder="Search e.g. software, saas, consulting, cloud, marketing, laptop, 998314"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        <div style={{ marginTop: 14, maxHeight: 320, overflow: "auto" }}>
          <table className="khata">
            <thead>
              <tr>
                <th>Code</th>
                <th>Kind</th>
                <th>Official Description</th>
                <th className="num">GST %</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((h) => (
                <tr key={h.code}>
                  <td className="num"><strong>{h.code}</strong></td>
                  <td><Mark>{h.kind}</Mark></td>
                  <td>{h.title}</td>
                  <td className="num">{h.default_rate}%</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section className="sheet" style={{ padding: 24 }}>
        <p className="kicker">Instant Collection Nudge</p>
        <h2 style={{ margin: "4px 0 12px" }}>Payment Reminder Generator (WhatsApp + Email)</h2>
        <div className="grid-2">
          <label className="lbl">Your company<input className="field" value={company} onChange={(e) => setCompany(e.target.value)} /></label>
          <label className="lbl">Client name<input className="field" value={party} onChange={(e) => setParty(e.target.value)} /></label>
        </div>
        <div className="grid-2" style={{ marginTop: 10 }}>
          <label className="lbl">Invoice number<input className="field num" value={invNo} onChange={(e) => setInvNo(e.target.value)} /></label>
          <label className="lbl">Amount due (₹)<input className="field num" value={amtINR} onChange={(e) => setAmtINR(e.target.value)} /></label>
        </div>
        <div className="grid-2" style={{ marginTop: 10 }}>
          <label className="lbl">UPI ID<input className="field" value={upi} onChange={(e) => setUpi(e.target.value)} /></label>
          <label className="lbl">Client WhatsApp & Days Overdue
            <div style={{ display: "grid", gridTemplateColumns: "1fr 90px", gap: 8 }}>
              <input className="field num" placeholder="+91 98200..." value={phone} onChange={(e) => setPhone(e.target.value)} />
              <input className="field num" value={days} onChange={(e) => setDays(e.target.value)} />
            </div>
          </label>
        </div>
        <textarea className="field" rows={6} readOnly value={reminder.message} style={{ marginTop: 12, fontFamily: "inherit" }} />
        {copied ? <p style={{ margin: "8px 0 0", color: "var(--ok)", fontSize: 13 }}>{copied}</p> : null}
        <div className="row-actions" style={{ marginTop: 12 }}>
          <a className="btn" href={buildWhatsAppLink(phone, reminder.message)} target="_blank" rel="noreferrer">Open in WhatsApp</a>
          <button
            className="btn-quiet"
            type="button"
            onClick={() => {
              navigator.clipboard?.writeText(reminder.message);
              setCopied("Reminder copied to clipboard.");
            }}
          >
            Copy text
          </button>
        </div>
      </section>
    </div>
  );
}
