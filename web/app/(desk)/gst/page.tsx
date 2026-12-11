"use client";

import { useEffect, useState } from "react";
import { DeskGate, Figure, Mark, Money, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { api } from "@/lib/api";
import { useDesk } from "@/lib/desk";
import { GST_STATE_NAMES, upcomingComplianceDates } from "@/lib/indian-tax";
import { paise } from "@/lib/money";
import { useSession } from "@/lib/session";
import { specimen } from "@/lib/specimen";
import type { GSTR1Summary, GSTR2BReconcileRow, GSTR3BSummary } from "@/lib/types";

function currentReturnPeriod(): string {
  const now = new Date();
  const mm = String(now.getUTCMonth() + 1).padStart(2, "0");
  return `${mm}${now.getUTCFullYear()}`;
}

export default function GSTPage() {
  return (
    <DeskGate>
      <GSTBody />
    </DeskGate>
  );
}

function GSTBody() {
  const { mode } = useDesk();
  const { session } = useSession();
  const [period, setPeriod] = useState(session?.specimen ? "112026" : currentReturnPeriod());
  const [tab, setTab] = useState<"3B" | "1" | "2B">("3B");
  const [scheme, setScheme] = useState<"MONTHLY" | "QRMP">("MONTHLY");
  const [stateCode, setStateCode] = useState("27");
  const [g1, setG1] = useState<GSTR1Summary | null>(null);
  const [g2b, setG2b] = useState<GSTR2BReconcileRow[]>([]);
  const [g3b, setG3b] = useState<GSTR3BSummary | null>(null);
  const [busyFile, setBusyFile] = useState(false);
  const [err, setErr] = useState("");
  const [note, setNote] = useState("");

  const allowPost = session ? can(session.role, "post") && !session.specimen : false;

  async function load() {
    if (!session) return;
    if (session.specimen) {
      setG1(specimen.gstr1);
      setG2b(specimen.gstr2b);
      setG3b(specimen.gstr3b);
      return;
    }
    try {
      const [r1, r2b, r3b] = await Promise.all([
        api.gstr1(session, period),
        api.gstr2b(session, period),
        api.gstr3b(session, period),
      ]);
      setG1(r1);
      setG2b(r2b);
      setG3b(r3b);
      setErr("");
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not load GST period.");
    }
  }

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [session, period]);

  useEffect(() => {
    if (!session || session.specimen) return;
    api.tenantProfile(session).then((p) => {
      if (p.state_code) setStateCode(p.state_code);
    }).catch(() => {});
  }, [session]);

  const dueDates = upcomingComplianceDates({ stateCode, qrmp: scheme === "QRMP" }).slice(0, 4);

  async function fileReturn(kind: "GSTR1" | "GSTR3B") {
    if (!session || session.specimen) return;
    setBusyFile(true);
    setErr("");
    setNote("");
    try {
      const updated = await api.fileGST(session, period, kind);
      setG3b(updated);
      setNote(`${kind} submitted via Sandbox GSP. ARN: ${kind === "GSTR1" ? updated.gstr1_arn : updated.gstr3b_arn}`);
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Filing failed.");
    } finally {
      setBusyFile(false);
    }
  }

  function downloadGSTR1JSON() {
    if (!g1) return;
    const blob = new Blob([JSON.stringify(g1.portal_json, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `GSTR1_${period}.json`;
    a.click();
    URL.revokeObjectURL(url);
  }

  return (
    <>
      <PageHead
        kicker={`GST Compliance Engine · Period ${period}`}
        title={mode === "ca" ? "GSTR-1, GSTR-2B & GSTR-3B Workbench" : "Monthly GST & Filing"}
        lede="Auto-aggregates your sales, exports under LUT, foreign SaaS Reverse Charge (RCM), and GSTR-2B credit matching, then files through the GSP adapter after your approval."
        actions={
          <div className="row-actions">
            <input
              className="field num"
              style={{ width: 110 }}
              value={period}
              maxLength={6}
              onChange={(e) => setPeriod(e.target.value.replace(/\D/g, ""))}
              aria-label="Return period MMYYYY"
            />
            <div className="bind three" style={{ width: 280 }}>
              <button type="button" data-on={tab === "3B"} onClick={() => setTab("3B")}>GSTR-3B</button>
              <button type="button" data-on={tab === "1"} onClick={() => setTab("1")}>GSTR-1</button>
              <button type="button" data-on={tab === "2B"} onClick={() => setTab("2B")}>GSTR-2B</button>
            </div>
          </div>
        }
      />

      {err ? <p className="err" style={{ marginTop: 14 }}>{err}</p> : null}
      {note ? <p className="lede" style={{ color: "var(--ok)" }}>{note}</p> : null}

      {g3b ? (
        <section className="folio">
          <div className="folio-rule" aria-hidden="true" />
          <div>
            <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
              <p className="kicker">Net Cash GST Challan (PMT-06)</p>
              <Mark tone={g3b.period_status === "FILED" ? "ok" : "wait"}>{g3b.period_status}</Mark>
            </div>
            <Figure value={paise(g3b.total_cash_challan_inr)} />
            <p className="lede">{g3b.founder_explanation}</p>
            <div className="row-actions" style={{ marginTop: 16 }}>
              {allowPost ? (
                <>
                  <button className="btn-quiet" type="button" disabled={busyFile} onClick={() => fileReturn("GSTR1")}>
                    {g3b.gstr1_arn ? `GSTR-1 Filed (${g3b.gstr1_arn})` : "Approve & File GSTR-1 (Sandbox GSP)"}
                  </button>
                  <button className="btn" type="button" disabled={busyFile} onClick={() => fileReturn("GSTR3B")}>
                    {g3b.gstr3b_arn ? `GSTR-3B Filed (${g3b.gstr3b_arn})` : "Approve & File GSTR-3B (Sandbox GSP)"}
                  </button>
                </>
              ) : null}
              {g1 ? (
                <button className="btn-gold" type="button" onClick={downloadGSTR1JSON}>Download GSTR-1 JSON</button>
              ) : null}
            </div>
          </div>
        </section>
      ) : null}

      <section className="sheet" style={{ padding: 18, marginBottom: 20 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 12, flexWrap: "wrap" }}>
          <div>
            <p className="kicker">Personalised GST, TDS & Advance Tax Calendar</p>
            <p style={{ margin: "4px 0 0", fontSize: 13, color: "var(--stone)" }}>
              State {stateCode} ({GST_STATE_NAMES[stateCode] ?? "India"}) · {scheme === "QRMP" ? "Quarterly QRMP (3B due 22nd/24th by state)" : "Monthly Regular (GSTR-1 11th · GSTR-3B 20th)"}
            </p>
          </div>
          <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
            <select className="field" style={{ width: 170 }} value={stateCode} onChange={(e) => setStateCode(e.target.value)} aria-label="Company GST state">
              {Object.entries(GST_STATE_NAMES).map(([code, name]) => (
                <option key={code} value={code}>{code} · {name}</option>
              ))}
            </select>
            <div className="bind" style={{ width: 180 }}>
              <button type="button" data-on={scheme === "MONTHLY"} onClick={() => setScheme("MONTHLY")}>Monthly</button>
              <button type="button" data-on={scheme === "QRMP"} onClick={() => setScheme("QRMP")}>QRMP</button>
            </div>
          </div>
        </div>
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))", gap: 10, marginTop: 14 }}>
          {dueDates.map((d) => (
            <div key={d.id} style={{ padding: 12, borderRadius: 8, border: "1px solid var(--hairline)", background: "var(--canvas)" }}>
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 6 }}>
                <strong style={{ fontSize: 13 }}>{d.filing}</strong>
                <Mark tone={d.status === "OVERDUE" ? "late" : d.status === "DUE_SOON" ? "wait" : "ok"}>
                  {d.daysLeft < 0 ? `${Math.abs(d.daysLeft)}d late` : d.daysLeft === 0 ? "Today" : `${d.daysLeft}d`}
                </Mark>
              </div>
              <div className="num" style={{ marginTop: 6, fontSize: 14, fontWeight: 600 }}>{d.dueLabel}</div>
              <div style={{ marginTop: 4, fontSize: 12, color: "var(--stone)" }}>{d.periodLabel} · {d.note}</div>
            </div>
          ))}
        </div>
      </section>

      {tab === "3B" && g3b ? (
        <div className="sheet">
          <table className="khata">
            <thead>
              <tr>
                <th>GSTR-3B Section</th>
                <th>What it covers</th>
                <th className="num">CGST (₹)</th>
                <th className="num">SGST (₹)</th>
                <th className="num">IGST (₹)</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>3.1(a) Outward Taxable</td>
                <td style={{ color: "var(--stone)" }}>Taxable ₹<Money value={paise(g3b.outward_taxable_inr)} /></td>
                <td className="num"><Money value={paise(g3b.output_cgst_inr)} /></td>
                <td className="num"><Money value={paise(g3b.output_sgst_inr)} /></td>
                <td className="num"><Money value={paise(g3b.output_igst_inr)} /></td>
              </tr>
              <tr>
                <td>3.1(b) Zero-Rated Exports (LUT)</td>
                <td style={{ color: "var(--stone)" }}>Export value ₹<Money value={paise(g3b.export_zero_rated_inr)} /></td>
                <td className="num">0.00</td>
                <td className="num">0.00</td>
                <td className="num">0.00</td>
              </tr>
              <tr>
                <td>3.1(d) Inward Reverse Charge (RCM)</td>
                <td style={{ color: "var(--stone)" }}>Foreign cloud/AI SaaS self-assessed GST (must be paid in cash)</td>
                <td className="num">0.00</td>
                <td className="num">0.00</td>
                <td className="num"><Money value={paise(g3b.rcm_igst_inr)} /></td>
              </tr>
              <tr>
                <td>4. Eligible Input Tax Credit (ITC)</td>
                <td style={{ color: "var(--stone)" }}>Input tax from domestic bills & RCM paid</td>
                <td className="num"><Money value={paise(g3b.eligible_itc_cgst_inr)} /></td>
                <td className="num"><Money value={paise(g3b.eligible_itc_sgst_inr)} /></td>
                <td className="num"><Money value={paise(g3b.eligible_itc_igst_inr)} /></td>
              </tr>
              <tr className="group">
                <td colSpan={2}>6.1 Net Cash Payable (after Rule 88A ITC Offset)</td>
                <td className="num"><Money value={paise(g3b.cash_cgst_payable_inr)} /></td>
                <td className="num"><Money value={paise(g3b.cash_sgst_payable_inr)} /></td>
                <td className="num"><Money value={paise(g3b.cash_igst_payable_inr)} /></td>
              </tr>
            </tbody>
          </table>
        </div>
      ) : null}

      {tab === "1" && g1 ? (
        <div className="sheet">
          <table className="khata">
            <thead>
              <tr>
                <th>Portal Table</th>
                <th className="num">Docs</th>
                <th className="num">Taxable (₹)</th>
                <th className="num">Total GST (₹)</th>
              </tr>
            </thead>
            <tbody>
              <tr>
                <td>B2B Invoices (Registered clients)</td>
                <td className="num">{g1.b2b_count}</td>
                <td className="num" colSpan={2} rowSpan={4} style={{ verticalAlign: "middle" }}>
                  <div style={{ textAlign: "right" }}>
                    <div>Taxable: <strong>₹<Money value={paise(g1.taxable_value_inr)} /></strong></div>
                    <div style={{ color: "var(--stone)", fontSize: 13 }}>
                      CGST ₹<Money value={paise(g1.cgst_inr)} /> · SGST ₹<Money value={paise(g1.sgst_inr)} /> · IGST ₹<Money value={paise(g1.igst_inr)} />
                    </div>
                  </div>
                </td>
              </tr>
              <tr><td>Exports (LUT / With Tax)</td><td className="num">{g1.export_count}</td></tr>
              <tr><td>B2C Small / Other</td><td className="num">{g1.b2cs_count}</td></tr>
              <tr><td>Credit / Debit Notes</td><td className="num">{g1.cdnr_count}</td></tr>
            </tbody>
          </table>
        </div>
      ) : null}

      {tab === "2B" ? (
        <div className="sheet">
          <table className="khata">
            <thead>
              <tr>
                <th>Source</th>
                <th>Supplier</th>
                <th>GSTIN</th>
                <th>Invoice No</th>
                <th className="num">Taxable (₹)</th>
                <th className="num">GST (₹)</th>
                <th>Match Status</th>
              </tr>
            </thead>
            <tbody>
              {g2b.length === 0 ? (
                <tr><td colSpan={7} style={{ color: "var(--stone)" }}>No GSTR-2B mismatches or entries for this period.</td></tr>
              ) : (
                g2b.map((r, i) => (
                  <tr key={`${r.invoice_number}-${i}`}>
                    <td>{r.source}</td>
                    <td>{r.supplier_name || "—"}</td>
                    <td className="num">{r.supplier_gstin || "—"}</td>
                    <td className="num">{r.invoice_number}</td>
                    <td className="num"><Money value={paise(r.taxable_inr)} /></td>
                    <td className="num"><Money value={paise(r.total_gst_inr)} /></td>
                    <td>
                      <Mark tone={r.match_status === "MATCHED" ? "ok" : r.match_status === "MISSING_IN_2B" ? "late" : "wait"}>
                        {r.match_status.replaceAll("_", " ")}
                      </Mark>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      ) : null}
    </>
  );
}
