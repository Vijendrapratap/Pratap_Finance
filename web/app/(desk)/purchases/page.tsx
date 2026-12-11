"use client";

import { useEffect, useMemo, useState } from "react";
import { DeskGate, Dialog, Mark, Money, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { api } from "@/lib/api";
import { useDesk } from "@/lib/desk";
import { paise } from "@/lib/money";
import { useSession } from "@/lib/session";
import { specimen } from "@/lib/specimen";
import type { Bill } from "@/lib/types";

export default function PurchasesPage() {
  return (
    <DeskGate>
      <PurchasesBody />
    </DeskGate>
  );
}

function PurchasesBody() {
  const { fy, mode, parties, accounts, refresh } = useDesk();
  const { session } = useSession();
  const [rows, setRows] = useState<Bill[]>([]);
  const [loading, setLoading] = useState(true);
  const [err, setErr] = useState("");
  const [creating, setCreating] = useState(false);
  const [paying, setPaying] = useState<Bill | null>(null);

  const allowPost = session ? can(session.role, "post") : false;

  async function load() {
    if (!session) return;
    if (session.specimen) {
      setRows(fy === "2026-27" ? [...specimen.bills] : []);
      setLoading(false);
      return;
    }
    setLoading(true);
    try {
      const data = await api.bills(session, fy);
      setRows(data);
      setErr("");
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not load bills.");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [session, fy]);

  const totals = useMemo(() => {
    let billed = 0;
    let unpaid = 0;
    let tds = 0;
    for (const b of rows) {
      if (b.status === "CANCELLED") continue;
      billed += paise(b.total_inr);
      tds += paise(b.tds_amount_inr);
      unpaid += Math.max(0, paise(b.net_payable_inr) - paise(b.amount_paid_inr));
    }
    return { billed, unpaid, tds };
  }, [rows]);

  const vendors = useMemo(() => parties.filter((p) => p.party_type !== "CUSTOMER"), [parties]);
  const expenseAccounts = useMemo(() => accounts.filter((a) => a.account_type === "EXPENSE"), [accounts]);
  const bankAccounts = useMemo(() => accounts.filter((a) => a.code.startsWith("101")), [accounts]);

  async function handlePost(bill: Bill) {
    if (!session) return;
    try {
      await api.postBill(session, bill.id);
      await load();
      refresh();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Failed to post bill.");
    }
  }

  return (
    <>
      <PageHead
        kicker={mode === "ca" ? `Inward supplies & TDS · ${fy}` : `Bills & Expenses · ${fy}`}
        title={mode === "ca" ? "Vendor Bills & RCM Register" : "Bills & Cloud Subscriptions"}
        lede="Attach the vendor invoice PDF straight into your Document Vault, track MSME 45-day deadlines, deduct TDS, and flag foreign SaaS Reverse Charge (RCM)."
        actions={
          allowPost ? (
            <button className="btn" type="button" onClick={() => setCreating(true)}>
              Book a bill
            </button>
          ) : null
        }
      />

      <div className="balance-strip" style={{ marginTop: 22 }}>
        <div>
          <span style={{ color: "var(--stone)", fontSize: 13 }}>Total expenses booked</span>
          <div style={{ fontSize: 20, fontWeight: 560 }}>₹<Money value={totals.billed} /></div>
        </div>
        <div>
          <span style={{ color: "var(--stone)", fontSize: 13 }}>TDS deducted</span>
          <div style={{ fontSize: 20, fontWeight: 560 }}>₹<Money value={totals.tds} /></div>
        </div>
        <div style={{ textAlign: "right" }}>
          <span style={{ color: "var(--stone)", fontSize: 13 }}>Net payable to vendors</span>
          <div style={{ fontSize: 20, fontWeight: 560 }}>₹<Money value={totals.unpaid} /></div>
        </div>
      </div>

      {err ? <p className="err" style={{ marginTop: 14 }}>{err}</p> : null}

      {loading ? (
        <p className="lede">Loading vendor bills…</p>
      ) : rows.length === 0 ? (
        <p className="lede">No vendor bills booked in this year yet.</p>
      ) : (
        <div className="sheet">
          <table className="khata">
            <thead>
              <tr>
                <th>Bill</th>
                <th>Vendor</th>
                <th>Supplier Ref</th>
                <th>Due</th>
                <th>Tax / TDS</th>
                <th className="num">Net Payable (₹)</th>
                <th>Status</th>
                <th>Action</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((b) => (
                <tr key={b.id}>
                  <td className="num"><strong>{b.bill_number}</strong></td>
                  <td>
                    {b.party_name}
                    {b.party_is_msme ? <span style={{ marginLeft: 8 }}><Mark tone="wait">MSME</Mark></span> : null}
                    {b.is_rcm ? <span style={{ marginLeft: 8 }}><Mark>RCM</Mark></span> : null}
                  </td>
                  <td className="num">{b.supplier_invoice_no}</td>
                  <td className="num">{b.due_date}</td>
                  <td>
                    {b.tds_section !== "NONE" ? `TDS ${b.tds_section} (${b.tds_rate}%)` : "No TDS"}
                    {b.document_id ? <div style={{ color: "var(--stone)", fontSize: 12 }}>PDF in Vault</div> : null}
                  </td>
                  <td className="num"><strong><Money value={paise(b.net_payable_inr)} /></strong></td>
                  <td>
                    <Mark tone={b.status === "DRAFT" ? "wait" : b.payment_status === "PAID" ? "ok" : "wait"}>
                      {b.status === "DRAFT" ? "Draft" : b.payment_status}
                    </Mark>
                  </td>
                  <td>
                    {allowPost && b.status === "DRAFT" ? (
                      <button className="btn-quiet" type="button" onClick={() => handlePost(b)}>Post</button>
                    ) : allowPost && b.status === "POSTED" && b.payment_status !== "PAID" ? (
                      <button className="btn-quiet" type="button" onClick={() => setPaying(b)}>Pay</button>
                    ) : (
                      "—"
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {creating ? (
        <SplitPaneBillDialog
          vendors={vendors}
          expenseAccounts={expenseAccounts}
          onClose={() => setCreating(false)}
          onCreated={async () => {
            setCreating(false);
            await load();
            refresh();
          }}
        />
      ) : null}

      {paying ? (
        <PayBillDialog
          bill={paying}
          bankAccounts={bankAccounts}
          onClose={() => setPaying(null)}
          onDone={async () => {
            setPaying(null);
            await load();
            refresh();
          }}
        />
      ) : null}
    </>
  );
}

function SplitPaneBillDialog({
  vendors,
  expenseAccounts,
  onClose,
  onCreated,
}: {
  vendors: ReturnType<typeof useDesk>["parties"];
  expenseAccounts: ReturnType<typeof useDesk>["accounts"];
  onClose: () => void;
  onCreated: () => Promise<void>;
}) {
  const { session } = useSession();
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
  const [file, setFile] = useState<File | null>(null);
  const [previewUrl, setPreviewUrl] = useState("");
  const [partyId, setPartyId] = useState(vendors[0]?.id ?? "");
  const [supplierInvNo, setSupplierInvNo] = useState("");
  const [billDate, setBillDate] = useState(today);
  const [currency, setCurrency] = useState("INR");
  const [fxRate, setFxRate] = useState("1");
  const [description, setDescription] = useState("Cloud hosting / professional service");
  const [amount, setAmount] = useState("");
  const [gstRate, setGstRate] = useState("18");
  const [isRcm, setIsRcm] = useState(false);
  const [tdsSection, setTdsSection] = useState("NONE");
  const [tdsRate, setTdsRate] = useState("0");
  const [expenseAccountId, setExpenseAccountId] = useState(expenseAccounts[0]?.id ?? "");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    const v = vendors.find((x) => x.id === partyId);
    if (!v) return;
    if (v.is_foreign) {
      setCurrency(v.currency || "USD");
      setFxRate("85.00");
      setIsRcm(true);
    } else {
      setCurrency("INR");
      setFxRate("1");
      setIsRcm(false);
    }
  }, [partyId, vendors]);

  function onFilePick(f: File | null) {
    setFile(f);
    if (previewUrl) URL.revokeObjectURL(previewUrl);
    if (f) setPreviewUrl(URL.createObjectURL(f));
    else setPreviewUrl("");
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!session) return;
    if (session.specimen) {
      const v = vendors.find((x) => x.id === partyId);
      const taxableInr = Number(amount || 0) * Number(fxRate || 1);
      const gstAmt = isRcm ? 0 : (taxableInr * Number(gstRate || 0)) / 100;
      const tdsAmt = tdsSection === "NONE" ? 0 : (taxableInr * Number(tdsRate || 0)) / 100;
      const totInr = taxableInr + gstAmt;
      specimen.bills.unshift({
        id: `bill-${crypto.randomUUID().slice(0, 8)}`,
        bill_number: `BILL-2627-00${10 + specimen.bills.length}`,
        supplier_invoice_no: supplierInvNo,
        party_id: partyId,
        party_name: v?.legal_name || "Vendor",
        party_is_msme: Boolean(v?.is_msme),
        bill_date: billDate,
        due_date: billDate,
        financial_year: "2026-27",
        supply_type: isRcm ? "INTER_STATE" : "INTRA_STATE",
        currency,
        fx_rate: fxRate,
        is_rcm: isRcm,
        tds_section: tdsSection,
        tds_rate: tdsRate,
        tds_amount_inr: tdsAmt.toFixed(4),
        subtotal_inr: taxableInr.toFixed(4),
        cgst_inr: (gstAmt / 2).toFixed(4),
        sgst_inr: (gstAmt / 2).toFixed(4),
        igst_inr: "0.0000",
        rcm_igst_inr: isRcm ? ((taxableInr * 18) / 100).toFixed(4) : "0.0000",
        total_inr: totInr.toFixed(4),
        net_payable_inr: (totInr - tdsAmt).toFixed(4),
        amount_paid_inr: "0.0000",
        status: "POSTED",
        payment_status: "UNPAID",
        itc_eligible: true,
        notes: "Booked in Specimen preview",
      });
      await onCreated();
      return;
    }
    setBusy(true);
    setError("");
    try {
      let documentId: string | undefined;
      if (file) {
        const fd = new FormData();
        fd.append("file", file);
        fd.append("doc_category", "VENDOR_BILL");
        fd.append("notes", `Supplier invoice ${supplierInvNo}`);
        const doc = await api.uploadDocument(session, fd);
        documentId = doc.id;
      }

      await api.createBill(session, {
        party_id: partyId,
        supplier_invoice_no: supplierInvNo,
        bill_date: `${billDate}T00:00:00Z`,
        currency,
        fx_rate: fxRate,
        is_rcm: isRcm,
        tds_section: tdsSection,
        tds_rate: tdsSection === "NONE" ? "0" : tdsRate,
        document_id: documentId,
        post_immediately: true,
        lines: [
          {
            description,
            hsn_sac_code: "998314",
            quantity: "1",
            unit_price_foreign: amount || "0",
            gst_rate: gstRate || "0",
            expense_account_id: expenseAccountId || undefined,
          },
        ],
      });
      await onCreated();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not book bill");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog label="Book vendor bill" className="command" onClose={onClose}>
      <form className="dialog-body" style={{ width: "min(900px, 92vw)", maxHeight: "88vh", overflow: "auto" }} onSubmit={submit}>
        <h2>Split-Pane Bill Intake & Vault Archive</h2>
        <div className="grid-2" style={{ gap: 18 }}>
          <div style={{ border: "1px dashed var(--hairline)", borderRadius: 10, padding: 14, background: "var(--canvas)", display: "flex", flexDirection: "column", gap: 10 }}>
            <p className="kicker">1. Original PDF / Receipt (Saved to Vault)</p>
            <input
              type="file"
              accept=".pdf,image/png,image/jpeg,image/webp"
              onChange={(e) => onFilePick(e.target.files?.[0] ?? null)}
            />
            {previewUrl ? (
              file?.type.startsWith("image/") ? (
                <img src={previewUrl} alt="Uploaded receipt preview" style={{ maxHeight: 340, objectFit: "contain", borderRadius: 6 }} />
              ) : (
                <iframe src={previewUrl} title="Bill PDF preview" style={{ width: "100%", height: 340, border: 0, borderRadius: 6 }} />
              )
            ) : (
              <p className="lede" style={{ fontSize: 13 }}>
                Attach a vendor bill or SaaS invoice (AWS, OpenAI, Figma, contractor invoice). It is hashed (SHA-256) and stored permanently in the Document Vault.
              </p>
            )}
          </div>

          <div className="stack">
            <p className="kicker">2. Accounting, GST & TDS Details</p>
            <label className="lbl">
              Vendor
              <select className="field" value={partyId} onChange={(e) => setPartyId(e.target.value)} required>
                {vendors.map((v) => (
                  <option key={v.id} value={v.id}>{v.legal_name}{v.is_msme ? " (MSME)" : ""}</option>
                ))}
              </select>
            </label>
            <div className="grid-2">
              <label className="lbl">
                Supplier Invoice No
                <input className="field" placeholder="AWS-2026-1192" value={supplierInvNo} onChange={(e) => setSupplierInvNo(e.target.value)} required />
              </label>
              <label className="lbl">
                Bill Date
                <input className="field" type="date" value={billDate} onChange={(e) => setBillDate(e.target.value)} required />
              </label>
            </div>
            <label className="lbl">
              Expense Account
              <select className="field" value={expenseAccountId} onChange={(e) => setExpenseAccountId(e.target.value)}>
                {expenseAccounts.map((a) => (
                  <option key={a.id} value={a.id}>{a.code} · {a.name}</option>
                ))}
              </select>
            </label>
            <label className="lbl">
              Description
              <input className="field" value={description} onChange={(e) => setDescription(e.target.value)} required />
            </label>
            <div className="grid-2">
              <label className="lbl">
                Taxable Amount ({currency})
                <input className="field num" placeholder="1000.00" value={amount} onChange={(e) => setAmount(e.target.value)} required />
              </label>
              <label className="lbl">
                GST % & FX Rate
                <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8 }}>
                  <input className="field num" value={gstRate} onChange={(e) => setGstRate(e.target.value)} />
                  <input className="field num" value={fxRate} onChange={(e) => setFxRate(e.target.value)} />
                </div>
              </label>
            </div>
            <div className="grid-2">
              <label className="lbl">
                TDS Section
                <select
                  className="field"
                  value={tdsSection}
                  onChange={(e) => {
                    const s = e.target.value;
                    setTdsSection(s);
                    if (s === "194J" || s === "194I") setTdsRate("10");
                    else if (s === "194C") setTdsRate("1");
                    else if (s === "195") setTdsRate("20");
                    else setTdsRate("0");
                  }}
                >
                  <option value="NONE">None</option>
                  <option value="194J">194J — Tech / Professional (10%)</option>
                  <option value="194C">194C — Contractor (1% / 2%)</option>
                  <option value="194I">194I — Rent (10%)</option>
                  <option value="195">195 — Foreign Remittance</option>
                </select>
              </label>
              <label className="lbl">
                TDS Rate %
                <input className="field num" value={tdsRate} onChange={(e) => setTdsRate(e.target.value)} disabled={tdsSection === "NONE"} />
              </label>
            </div>
            <label className="check">
              <input type="checkbox" checked={isRcm} onChange={(e) => setIsRcm(e.target.checked)} />
              Reverse Charge (RCM) applies — e.g. foreign cloud/AI SaaS
            </label>
            {error ? <p className="err">{error}</p> : null}
            <div className="row-actions" style={{ justifyContent: "flex-end" }}>
              <button className="btn-quiet" type="button" onClick={onClose}>Cancel</button>
              <button className="btn" type="submit" disabled={busy}>{busy ? "Posting…" : "Save & post bill"}</button>
            </div>
          </div>
        </div>
      </form>
    </Dialog>
  );
}

function PayBillDialog({
  bill,
  bankAccounts,
  onClose,
  onDone,
}: {
  bill: Bill;
  bankAccounts: ReturnType<typeof useDesk>["accounts"];
  onClose: () => void;
  onDone: () => Promise<void>;
}) {
  const { session } = useSession();
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
  const remaining = ((paise(bill.net_payable_inr) - paise(bill.amount_paid_inr)) / 100).toFixed(2);
  const [date, setDate] = useState(today);
  const [bankId, setBankId] = useState(bankAccounts[0]?.id ?? "");
  const [amount, setAmount] = useState(remaining);
  const [ref, setRef] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!session) return;
    if (session.specimen) {
      const target = specimen.bills.find((b) => b.id === bill.id);
      if (target) {
        target.amount_paid_inr = target.net_payable_inr;
        target.payment_status = "PAID";
      }
      await onDone();
      return;
    }
    setBusy(true);
    setError("");
    try {
      await api.recordBillPayment(session, bill.id, {
        payment_date: `${date}T00:00:00Z`,
        bank_account_id: bankId,
        amount_inr: amount,
        reference: ref,
      });
      await onDone();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not record payment");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog label="Pay vendor bill" onClose={onClose}>
      <form className="dialog-body" onSubmit={submit}>
        <h2>Record payment for {bill.bill_number}</h2>
        <div className="grid-2">
          <label className="lbl">
            Payment date
            <input className="field" type="date" value={date} onChange={(e) => setDate(e.target.value)} required />
          </label>
          <label className="lbl">
            Paid from
            <select className="field" value={bankId} onChange={(e) => setBankId(e.target.value)}>
              {bankAccounts.map((a) => (
                <option key={a.id} value={a.id}>{a.code} · {a.name}</option>
              ))}
            </select>
          </label>
        </div>
        <label className="lbl">
          Amount paid (₹)
          <input className="field num" value={amount} onChange={(e) => setAmount(e.target.value)} required />
        </label>
        <label className="lbl">
          UTR / Reference
          <input className="field" value={ref} onChange={(e) => setRef(e.target.value)} />
        </label>
        {error ? <p className="err">{error}</p> : null}
        <div className="row-actions" style={{ justifyContent: "flex-end" }}>
          <button className="btn-quiet" type="button" onClick={onClose}>Cancel</button>
          <button className="btn" type="submit" disabled={busy}>{busy ? "Posting…" : "Record payment"}</button>
        </div>
      </form>
    </Dialog>
  );
}
