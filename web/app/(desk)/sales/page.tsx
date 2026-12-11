"use client";

import { useEffect, useMemo, useState } from "react";
import { ReminderDialog } from "@/components/reminder-dialog";
import { DeskGate, Dialog, Mark, Money, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { api } from "@/lib/api";
import { useDesk } from "@/lib/desk";
import { calculateGSTPaise } from "@/lib/indian-tax";
import { formatPaise, paise } from "@/lib/money";
import { useSession } from "@/lib/session";
import { specimen, specimenCompany } from "@/lib/specimen";
import type { HSNSACCode, Invoice } from "@/lib/types";

export default function SalesPage() {
  return (
    <DeskGate>
      <SalesBody />
    </DeskGate>
  );
}

function SalesBody() {
  const { fy, mode, parties, accounts, refresh } = useDesk();
  const { session } = useSession();
  const [rows, setRows] = useState<Invoice[]>([]);
  const [loading, setLoading] = useState(true);
  const [err, setErr] = useState("");
  const [filter, setFilter] = useState<"ALL" | "UNPAID" | "EXPORT">("ALL");
  const [selected, setSelected] = useState<Invoice | null>(null);
  const [creating, setCreating] = useState(false);
  const [paying, setPaying] = useState<Invoice | null>(null);
  const [reminding, setReminding] = useState<Invoice | null>(null);

  const allowPost = session ? can(session.role, "post") : false;

  async function load() {
    if (!session) return;
    if (session.specimen) {
      setRows(fy === "2026-27" ? [...specimen.invoices] : []);
      setLoading(false);
      return;
    }
    setLoading(true);
    try {
      const data = await api.invoices(session, fy);
      setRows(data);
      setErr("");
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not load invoices.");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [session, fy]);

  const filtered = useMemo(() => {
    return rows.filter((inv) => {
      if (filter === "UNPAID") return inv.payment_status !== "PAID";
      if (filter === "EXPORT") return inv.supply_type === "EXPORT_LUT" || inv.invoice_kind === "EXPORT_LUT";
      return true;
    });
  }, [rows, filter]);

  const totals = useMemo(() => {
    let billed = 0;
    let unpaid = 0;
    for (const inv of rows) {
      if (inv.status === "CANCELLED") continue;
      const tot = paise(inv.total_inr);
      const paid = paise(inv.amount_paid_inr);
      billed += tot;
      unpaid += Math.max(0, tot - paid);
    }
    return { billed, unpaid };
  }, [rows]);

  async function openInvoice(inv: Invoice) {
    if (!session || session.specimen) {
      setSelected(inv);
      return;
    }
    try {
      const full = await api.getInvoice(session, inv.id);
      setSelected(full);
    } catch {
      setSelected(inv);
    }
  }

  async function handlePostDraft(inv: Invoice) {
    if (!session) return;
    try {
      const updated = await api.postInvoice(session, inv.id);
      setSelected(updated);
      await load();
      refresh();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not post invoice.");
    }
  }

  const customers = useMemo(() => parties.filter((p) => p.party_type !== "VENDOR"), [parties]);
  const revenueAccounts = useMemo(() => accounts.filter((a) => a.account_type === "INCOME"), [accounts]);
  const bankAccounts = useMemo(() => accounts.filter((a) => a.code.startsWith("101") || a.code.startsWith("102")), [accounts]);

  return (
    <>
      <PageHead
        kicker={mode === "ca" ? `Outward supplies · ${fy}` : `Sales & Invoices · ${fy}`}
        title={mode === "ca" ? "Tax & Export Invoices" : "Bills you sent to clients"}
        lede="Every posted invoice uses a gap-free financial year number, computes CGST/SGST or 0% Export LUT automatically, and posts straight into the double-entry books."
        actions={
          allowPost ? (
            <button className="btn" type="button" onClick={() => setCreating(true)}>
              New invoice
            </button>
          ) : null
        }
      />

      <div className="balance-strip" style={{ marginTop: 22 }}>
        <div>
          <span style={{ color: "var(--stone)", fontSize: 13 }}>Total billed ({fy})</span>
          <div style={{ fontSize: 20, fontWeight: 560 }}>
            ₹<Money value={totals.billed} />
          </div>
        </div>
        <div style={{ textAlign: "right" }}>
          <span style={{ color: "var(--stone)", fontSize: 13 }}>Waiting to be collected</span>
          <div style={{ fontSize: 20, fontWeight: 560 }}>
            ₹<Money value={totals.unpaid} />
          </div>
        </div>
      </div>

      <div className="filters">
        <div className="bind three" role="group" aria-label="Invoice filter" style={{ width: 320 }}>
          {(["ALL", "UNPAID", "EXPORT"] as const).map((f) => (
            <button key={f} type="button" data-on={filter === f} onClick={() => setFilter(f)}>
              {f === "ALL" ? "All" : f === "UNPAID" ? "Unpaid" : "Export LUT"}
            </button>
          ))}
        </div>
      </div>

      {err ? <p className="err" style={{ marginTop: 14 }}>{err}</p> : null}

      {loading ? (
        <p className="lede">Loading invoices…</p>
      ) : filtered.length === 0 ? (
        <p className="lede">No invoices in this view yet. Create your first tax or export invoice.</p>
      ) : (
        <div className="sheet">
          <table className="khata">
            <thead>
              <tr>
                <th>Invoice</th>
                <th>Client</th>
                <th>Date</th>
                <th>Supply</th>
                <th className="num">Taxable (₹)</th>
                <th className="num">GST (₹)</th>
                <th className="num">Total (₹)</th>
                <th>Status</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((inv) => {
                const gst = paise(inv.cgst_inr) + paise(inv.sgst_inr) + paise(inv.igst_inr);
                const isPaid = inv.payment_status === "PAID";
                return (
                  <tr key={inv.id} style={{ cursor: "pointer" }} onClick={() => openInvoice(inv)}>
                    <td className="num">
                      <strong>{inv.invoice_number}</strong>
                    </td>
                    <td>
                      {inv.party_name}
                      {inv.currency !== "INR" ? (
                        <div style={{ color: "var(--stone)", fontSize: 12 }}>
                          {inv.currency} {Number(inv.total_foreign).toLocaleString()} @ {Number(inv.fx_rate).toFixed(2)}
                        </div>
                      ) : null}
                    </td>
                    <td className="num">{inv.invoice_date}</td>
                    <td>{inv.supply_type.replaceAll("_", " ")}</td>
                    <td className="num"><Money value={paise(inv.subtotal_inr)} /></td>
                    <td className="num"><Money value={gst} /></td>
                    <td className="num"><strong><Money value={paise(inv.total_inr)} /></strong></td>
                    <td>
                      <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
                        <Mark tone={inv.status === "DRAFT" ? "wait" : isPaid ? "ok" : "wait"}>
                          {inv.status === "DRAFT" ? "Draft" : inv.payment_status}
                        </Mark>
                        {!isPaid ? (
                          <button
                            className="btn-quiet"
                            type="button"
                            style={{ padding: "3px 8px", fontSize: 11 }}
                            onClick={(e) => {
                              e.stopPropagation();
                              setReminding(inv);
                            }}
                          >
                            Remind
                          </button>
                        ) : null}
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {selected ? (
        <Dialog label={`Invoice ${selected.invoice_number}`} className="command" onClose={() => setSelected(null)}>
          <div className="dialog-body" style={{ maxHeight: "86vh", overflow: "auto" }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 12 }}>
              <div>
                <p className="kicker">{selected.invoice_kind.replaceAll("_", " ")}</p>
                <h2>{selected.invoice_number}</h2>
                <p style={{ margin: "4px 0 0", color: "var(--stone)", fontSize: 13 }}>
                  {selected.party_name} {selected.party_gstin ? `· GSTIN ${selected.party_gstin}` : ""}
                </p>
              </div>
              <Mark tone={selected.payment_status === "PAID" ? "ok" : "wait"}>
                {selected.status === "DRAFT" ? "DRAFT" : selected.payment_status}
              </Mark>
            </div>

            {selected.lut_arn ? (
              <div style={{ padding: "8px 12px", background: "var(--bone)", borderRadius: 8, fontSize: 13 }}>
                Export under LUT ARN <strong className="num">{selected.lut_arn}</strong> without payment of IGST.
              </div>
            ) : null}

            <div className="sheet" style={{ marginTop: 4 }}>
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
                  {(selected.lines ?? []).map((l) => (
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

            <ul className="ruled" style={{ marginTop: 6 }}>
              <li><span>Subtotal</span><b>₹<Money value={paise(selected.subtotal_inr)} /></b></li>
              {paise(selected.cgst_inr) > 0 ? <li><span>CGST</span><b>₹<Money value={paise(selected.cgst_inr)} /></b></li> : null}
              {paise(selected.sgst_inr) > 0 ? <li><span>SGST</span><b>₹<Money value={paise(selected.sgst_inr)} /></b></li> : null}
              {paise(selected.igst_inr) > 0 ? <li><span>IGST</span><b>₹<Money value={paise(selected.igst_inr)} /></b></li> : null}
              <li><span>Total ({selected.currency})</span><b>₹<Money value={paise(selected.total_inr)} /></b></li>
              <li><span>Paid so far</span><b>₹<Money value={paise(selected.amount_paid_inr)} /></b></li>
            </ul>

            {selected.upi_id && selected.payment_status !== "PAID" ? (
              <div style={{ padding: 12, border: "1px solid var(--hairline)", borderRadius: 8, fontSize: 13 }}>
                <strong>UPI Collection Ready:</strong> Pay to <span className="num">{selected.upi_id}</span>
              </div>
            ) : null}

            {selected.irn ? (
              <div style={{ padding: 10, background: "var(--bone)", borderRadius: 8, fontSize: 12 }}>
                <strong>E-Invoice IRN:</strong> <span className="num">{selected.irn.slice(0, 28)}…</span> (Ack {selected.ack_no})
              </div>
            ) : null}

            {selected.public_share_token ? (
              <div style={{ fontSize: 12, color: "var(--stone)" }}>
                Public share link: <a href={`/i/${selected.public_share_token}`} target="_blank" rel="noreferrer" style={{ textDecoration: "underline" }}>/i/{selected.public_share_token}</a>
              </div>
            ) : null}

            <div className="row-actions" style={{ justifyContent: "space-between", marginTop: 6 }}>
              <div className="row-actions">
                <button className="btn-quiet" type="button" onClick={() => window.print()}>Print / PDF</button>
                {allowPost && selected.status === "POSTED" && !selected.irn ? (
                  <button
                    className="btn-quiet"
                    type="button"
                    onClick={async () => {
                      if (!session) return;
                      const upd = await api.generateIRN(session, selected.id);
                      setSelected(upd);
                      await load();
                    }}
                  >
                    Generate IRN (Sandbox)
                  </button>
                ) : null}
                {allowPost && selected.status === "DRAFT" ? (
                  <button className="btn" type="button" onClick={() => handlePostDraft(selected)}>Post to books</button>
                ) : null}
                {allowPost && selected.status === "POSTED" && selected.payment_status !== "PAID" ? (
                  <button className="btn" type="button" onClick={() => { setPaying(selected); setSelected(null); }}>
                    Record payment
                  </button>
                ) : null}
                {selected.payment_status !== "PAID" ? (
                  <button className="btn-gold" type="button" onClick={() => setReminding(selected)}>
                    1-Click Reminder
                  </button>
                ) : null}
              </div>
              <button className="btn-quiet" type="button" onClick={() => setSelected(null)}>Close</button>
            </div>
          </div>
        </Dialog>
      ) : null}

      {creating && session ? (
        <CreateInvoiceDialog
          parties={customers}
          revenueAccounts={revenueAccounts}
          onClose={() => setCreating(false)}
          onCreated={async () => {
            setCreating(false);
            await load();
            refresh();
          }}
        />
      ) : null}

      {paying && session ? (
        <RecordReceiptDialog
          invoice={paying}
          bankAccounts={bankAccounts}
          onClose={() => setPaying(null)}
          onDone={async () => {
            setPaying(null);
            await load();
            refresh();
          }}
        />
      ) : null}

      {reminding ? (
        <ReminderDialog
          companyName={session?.specimen ? specimenCompany : "FinOS"}
          partyName={reminding.party_name || "Client"}
          invoiceNumber={reminding.invoice_number}
          amountDuePaise={Math.max(0, paise(reminding.total_inr) - paise(reminding.amount_paid_inr))}
          currency={reminding.currency}
          dueDate={reminding.due_date}
          upiId={reminding.upi_id || specimen.tenantProfile.upi_id}
          shareToken={reminding.public_share_token}
          initialPhone={parties.find((p) => p.id === reminding.party_id)?.phone}
          onClose={() => setReminding(null)}
        />
      ) : null}
    </>
  );
}

function CreateInvoiceDialog({
  parties,
  revenueAccounts,
  onClose,
  onCreated,
}: {
  parties: ReturnType<typeof useDesk>["parties"];
  revenueAccounts: ReturnType<typeof useDesk>["accounts"];
  onClose: () => void;
  onCreated: () => Promise<void>;
}) {
  const { session } = useSession();
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
  const [partyId, setPartyId] = useState(parties[0]?.id ?? "");
  const [kind, setKind] = useState("TAX_INVOICE");
  const [invoiceDate, setInvoiceDate] = useState(today);
  const [currency, setCurrency] = useState("INR");
  const [fxRate, setFxRate] = useState("1");
  const [description, setDescription] = useState("Software engineering & consulting services");
  const [sacCode, setSacCode] = useState("998314");
  const [qty, setQty] = useState("1");
  const [unitPrice, setUnitPrice] = useState("");
  const [gstRate, setGstRate] = useState("18");
  const [taxInclusive, setTaxInclusive] = useState(false);
  const [hsnList, setHsnList] = useState<HSNSACCode[]>([]);
  const [accountId, setAccountId] = useState(revenueAccounts[0]?.id ?? "");
  const [postNow, setPostNow] = useState(true);
  const [fxSource, setFxSource] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    api.hsnSac("").then(setHsnList).catch(() => {});
  }, []);

  async function fetchLiveFX(curr: string) {
    const c = curr.toUpperCase().trim();
    if (!c || c === "INR") {
      setFxRate("1");
      setFxSource("");
      return;
    }
    try {
      const q = await api.fxRate(c, "INR");
      setFxRate(q.rate);
      setFxSource(q.source === "live_reference" ? "Live reference rate" : "Indicative fallback rate (editable)");
    } catch {
      setFxSource("Enter current RBI / bank FX rate");
    }
  }

  useEffect(() => {
    const p = parties.find((x) => x.id === partyId);
    if (!p) return;
    if (p.is_foreign) {
      setKind("EXPORT_LUT");
      const curr = p.currency || "USD";
      setCurrency(curr);
      setGstRate("0");
      fetchLiveFX(curr);
    } else {
      setKind("TAX_INVOICE");
      setCurrency("INR");
      setFxRate("1");
      setFxSource("");
      setGstRate("18");
    }
  }, [partyId, parties]);

  const effectiveGstPct = kind === "EXPORT_LUT" ? 0 : Number(gstRate || 0);
  const grossEnteredINR = Math.round(Number(unitPrice || 0) * Number(qty || 1) * Number(fxRate || 1) * 100);
  const gstPreview = calculateGSTPaise(grossEnteredINR, effectiveGstPct, kind === "EXPORT_LUT" ? "EXPORT_LUT" : "INTRA_STATE", taxInclusive);
  const inrPreview = (gstPreview.taxablePaise / 100).toFixed(2);
  const unitPriceExclusiveForeign =
    taxInclusive && effectiveGstPct > 0
      ? ((Number(unitPrice || 0) * 100) / (100 + effectiveGstPct)).toFixed(4)
      : unitPrice || "0";

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!session) return;
    if (session.specimen) {
      const p = parties.find((x) => x.id === partyId);
      const foreignTot = Number(unitPriceExclusiveForeign) * Number(qty || 1);
      const taxableInr = gstPreview.taxablePaise / 100;
      const gstAmt = gstPreview.totalTaxPaise / 100;
      const totInr = gstPreview.totalPaise / 100;
      specimen.invoices.unshift({
        id: `inv-${crypto.randomUUID().slice(0, 8)}`,
        invoice_number: `${kind === "EXPORT_LUT" ? "EXP" : "INV"}-2627-00${15 + specimen.invoices.length}`,
        invoice_kind: kind,
        supply_type: kind === "EXPORT_LUT" ? "EXPORT_LUT" : "INTRA_STATE",
        party_id: partyId,
        party_name: p?.legal_name || "Client",
        party_gstin: p?.gstin,
        invoice_date: invoiceDate,
        due_date: invoiceDate,
        financial_year: "2026-27",
        currency,
        fx_rate: fxRate,
        lut_arn: kind === "EXPORT_LUT" ? "AD270426001928L" : "",
        subtotal_foreign: foreignTot.toFixed(4),
        subtotal_inr: taxableInr.toFixed(4),
        cgst_inr: (gstAmt / 2).toFixed(4),
        sgst_inr: (gstAmt / 2).toFixed(4),
        igst_inr: "0.0000",
        total_foreign: foreignTot.toFixed(4),
        total_inr: totInr.toFixed(4),
        amount_paid_inr: "0.0000",
        status: postNow ? "POSTED" : "DRAFT",
        payment_status: "UNPAID",
        notes: "Added in Specimen preview",
        lines: [
          {
            id: `il-${Date.now()}`,
            line_no: 1,
            description,
            hsn_sac_code: sacCode,
            quantity: qty || "1",
            unit_price_foreign: unitPrice || "0",
            discount_pct: "0.00",
            taxable_inr: taxableInr.toFixed(4),
            gst_rate: String(effectiveGstPct),
            cgst_inr: (gstPreview.cgstPaise / 100).toFixed(4),
            sgst_inr: (gstPreview.sgstPaise / 100).toFixed(4),
            igst_inr: "0.0000",
            line_total_inr: totInr.toFixed(4),
          },
        ],
      });
      await onCreated();
      return;
    }
    setBusy(true);
    setError("");
    try {
      await api.createInvoice(session, {
        party_id: partyId,
        invoice_kind: kind,
        invoice_date: `${invoiceDate}T00:00:00Z`,
        currency,
        fx_rate: fxRate,
        post_immediately: postNow,
        lines: [
          {
            description,
            hsn_sac_code: sacCode,
            quantity: qty || "1",
            unit_price_foreign: unitPriceExclusiveForeign,
            discount_pct: "0",
            gst_rate: String(effectiveGstPct),
            account_id: accountId || undefined,
          },
        ],
      });
      await onCreated();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to create invoice");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog label="Create invoice" className="command" onClose={onClose}>
      <form className="dialog-body" onSubmit={submit}>
        <h2>Create GST / Export Invoice</h2>
        <div className="grid-2">
          <label className="lbl">
            Client
            <select className="field" value={partyId} onChange={(e) => setPartyId(e.target.value)} required>
              {parties.map((p) => (
                <option key={p.id} value={p.id}>{p.legal_name}</option>
              ))}
            </select>
          </label>
          <label className="lbl">
            Invoice type
            <select className="field" value={kind} onChange={(e) => setKind(e.target.value)}>
              <option value="TAX_INVOICE">Domestic Tax Invoice</option>
              <option value="EXPORT_LUT">Export Invoice (LUT 0%)</option>
              <option value="PROFORMA">Proforma / Quotation</option>
            </select>
          </label>
        </div>
        <div className="grid-2">
          <label className="lbl">
            Invoice date
            <input className="field" type="date" value={invoiceDate} onChange={(e) => setInvoiceDate(e.target.value)} required />
          </label>
          <label className="lbl">
            Currency & Exchange Rate to INR
            <div style={{ display: "grid", gridTemplateColumns: "82px 1fr auto", gap: 8 }}>
              <input className="field" value={currency} onChange={(e) => setCurrency(e.target.value.toUpperCase())} />
              <input className="field num" value={fxRate} onChange={(e) => setFxRate(e.target.value)} />
              {currency !== "INR" ? (
                <button className="btn-quiet" type="button" onClick={() => fetchLiveFX(currency)}>Live FX</button>
              ) : null}
            </div>
            {currency !== "INR" ? (
              <span style={{ fontSize: 11, color: "var(--stone)", fontWeight: 400 }}>
                {fxSource ? `${fxSource} · ` : ""}Equivalent: ₹{Number(inrPreview).toLocaleString("en-IN", { minimumFractionDigits: 2 })}
              </span>
            ) : null}
          </label>
        </div>
        <label className="lbl">
          Service / deliverable description
          <input className="field" value={description} onChange={(e) => setDescription(e.target.value)} required />
        </label>
        <div className="grid-2">
          <label className="lbl">
            SAC / HSN code
            <input
              className="field num"
              list="finos-sac-list"
              value={sacCode}
              onChange={(e) => {
                const code = e.target.value;
                setSacCode(code);
                const match = hsnList.find((h) => h.code === code);
                if (match && kind !== "EXPORT_LUT") {
                  setGstRate(match.default_rate);
                }
              }}
            />
            <datalist id="finos-sac-list">
              {hsnList.map((h) => (
                <option key={h.code} value={h.code}>{h.kind} · {h.title} ({h.default_rate}%)</option>
              ))}
            </datalist>
          </label>
          <label className="lbl">
            Revenue account
            <select className="field" value={accountId} onChange={(e) => setAccountId(e.target.value)}>
              {revenueAccounts.map((a) => (
                <option key={a.id} value={a.id}>{a.code} · {a.name}</option>
              ))}
            </select>
          </label>
        </div>
        <div className="grid-2">
          <label className="lbl">
            Amount ({currency}) {taxInclusive ? "· Incl. GST" : "· Excl. GST"}
            <input className="field num" placeholder="5000.00" value={unitPrice} onChange={(e) => setUnitPrice(e.target.value)} required />
          </label>
          <label className="lbl">
            Qty & GST %
            <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8 }}>
              <input className="field num" value={qty} onChange={(e) => setQty(e.target.value)} />
              <input className="field num" value={gstRate} onChange={(e) => setGstRate(e.target.value)} disabled={kind === "EXPORT_LUT"} />
            </div>
          </label>
        </div>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 12, flexWrap: "wrap" }}>
          <label className="check" style={{ margin: 0 }}>
            <input type="checkbox" checked={taxInclusive} onChange={(e) => setTaxInclusive(e.target.checked)} disabled={kind === "EXPORT_LUT"} />
            Entered amount is GST-inclusive
          </label>
          {Number(unitPrice || 0) > 0 ? (
            <span className="num" style={{ fontSize: 12, color: "var(--stone)" }}>
              Taxable ₹{formatPaise(gstPreview.taxablePaise)} + GST ₹{formatPaise(gstPreview.totalTaxPaise)} = <strong>₹{formatPaise(gstPreview.totalPaise)}</strong>
            </span>
          ) : null}
        </div>
        {gstPreview.totalPaise > 50000_00 ? (
          <p style={{ margin: 0, fontSize: 12, color: "var(--stone)", padding: "8px 10px", background: "var(--bone)", borderRadius: 6 }}>
            Value exceeds ₹50,000: IRN e-invoice required if your AATO exceeds ₹5 Cr; E-Way Bill applies only for physical goods.
          </p>
        ) : null}
        <label className="check">
          <input type="checkbox" checked={postNow} onChange={(e) => setPostNow(e.target.checked)} />
          Post directly to ledger (creates gap-free invoice & SALES voucher)
        </label>
        {error ? <p className="err">{error}</p> : null}
        <div className="row-actions" style={{ justifyContent: "flex-end" }}>
          <button className="btn-quiet" type="button" onClick={onClose}>Cancel</button>
          <button className="btn" type="submit" disabled={busy}>{busy ? "Saving…" : "Create invoice"}</button>
        </div>
      </form>
    </Dialog>
  );
}

function RecordReceiptDialog({
  invoice,
  bankAccounts,
  onClose,
  onDone,
}: {
  invoice: Invoice;
  bankAccounts: ReturnType<typeof useDesk>["accounts"];
  onClose: () => void;
  onDone: () => Promise<void>;
}) {
  const { session } = useSession();
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
  const remainingPaise = Math.max(0, paise(invoice.total_inr) - paise(invoice.amount_paid_inr));
  const remaining = (remainingPaise / 100).toFixed(2);
  const [date, setDate] = useState(today);
  const [bankId, setBankId] = useState(bankAccounts[0]?.id ?? "");
  const [amount, setAmount] = useState(remaining);
  const [fee, setFee] = useState("0");
  const [reference, setReference] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const isForeign = invoice.currency !== "INR";
  const settledTotalINR = Number(amount || 0) + Number(fee || 0);
  const fxDiffINR = isForeign ? Number((settledTotalINR - remainingPaise / 100).toFixed(2)) : 0;

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!session) return;
    if (session.specimen) {
      const target = specimen.invoices.find((i) => i.id === invoice.id);
      if (target) {
        target.amount_paid_inr = target.total_inr;
        target.payment_status = "PAID";
      }
      await onDone();
      return;
    }
    setBusy(true);
    setError("");
    try {
      await api.recordReceipt(session, invoice.id, {
        receipt_date: `${date}T00:00:00Z`,
        bank_account_id: bankId,
        amount_inr: amount,
        gateway_fee_inr: fee || "0",
        fx_gain_loss_inr: String(fxDiffINR),
        reference,
      });
      await onDone();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not record receipt");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog label="Record client payment" onClose={onClose}>
      <form className="dialog-body" onSubmit={submit}>
        <h2>Record payment for {invoice.invoice_number}</h2>
        <p style={{ margin: 0, color: "var(--stone)", fontSize: 13 }}>
          {isForeign
            ? `Billed ${invoice.currency} ${Number(invoice.total_foreign).toLocaleString()} @ ₹${Number(invoice.fx_rate).toFixed(2)} = ₹${remaining}. Enter the exact INR that landed in your bank; any FX difference is booked automatically under AS 11.`
            : "Posts a RECEIPT voucher to your bank account and marks the invoice paid."}
        </p>
        <div className="grid-2">
          <label className="lbl">
            Receipt date
            <input className="field" type="date" value={date} onChange={(e) => setDate(e.target.value)} required />
          </label>
          <label className="lbl">
            Deposited into
            <select className="field" value={bankId} onChange={(e) => setBankId(e.target.value)}>
              {bankAccounts.map((a) => (
                <option key={a.id} value={a.id}>{a.code} · {a.name}</option>
              ))}
            </select>
          </label>
        </div>
        <div className="grid-2">
          <label className="lbl">
            Received in bank (₹)
            <input className="field num" value={amount} onChange={(e) => setAmount(e.target.value)} required />
          </label>
          <label className="lbl">
            Gateway / wire fee (₹)
            <input className="field num" value={fee} onChange={(e) => setFee(e.target.value)} />
          </label>
        </div>
        <label className="lbl">
          UTR / Skydo / Wise reference
          <input className="field" placeholder="UTR20261202..." value={reference} onChange={(e) => setReference(e.target.value)} />
        </label>
        {isForeign && fxDiffINR !== 0 ? (
          <div style={{ padding: "8px 12px", background: "var(--bone)", borderRadius: 8, fontSize: 13 }}>
            AS 11 Realized FX {fxDiffINR > 0 ? "Gain" : "Loss"}:{" "}
            <strong className="num">
              {fxDiffINR > 0 ? "+" : "-"}₹{Math.abs(fxDiffINR).toLocaleString("en-IN", { minimumFractionDigits: 2 })}
            </strong>
          </div>
        ) : null}
        {error ? <p className="err">{error}</p> : null}
        <div className="row-actions" style={{ justifyContent: "flex-end" }}>
          <button className="btn-quiet" type="button" onClick={onClose}>Cancel</button>
          <button className="btn" type="submit" disabled={busy}>{busy ? "Posting…" : "Record receipt"}</button>
        </div>
      </form>
    </Dialog>
  );
}
