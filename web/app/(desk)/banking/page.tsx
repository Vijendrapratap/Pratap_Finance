"use client";

import { useEffect, useState } from "react";
import { DeskGate, Dialog, Mark, Money, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { api } from "@/lib/api";
import { useDesk } from "@/lib/desk";
import { paise } from "@/lib/money";
import { useSession } from "@/lib/session";
import { specimen } from "@/lib/specimen";
import type { BankAccount, BankTransaction } from "@/lib/types";

export default function BankingPage() {
  return (
    <DeskGate>
      <BankingBody />
    </DeskGate>
  );
}

function BankingBody() {
  const { accounts, refresh } = useDesk();
  const { session } = useSession();
  const [bankAccounts, setBankAccounts] = useState<BankAccount[]>([]);
  const [txs, setTxs] = useState<BankTransaction[]>([]);
  const [filter, setFilter] = useState<"UNMATCHED" | "MATCHED" | "">("UNMATCHED");
  const [importing, setImporting] = useState(false);
  const [addingAcc, setAddingAcc] = useState(false);
  const [err, setErr] = useState("");
  const [loading, setLoading] = useState(true);

  const allowPost = session ? can(session.role, "post") : false;

  async function load() {
    if (!session) return;
    if (session.specimen) {
      setBankAccounts([...specimen.bankAccounts]);
      setTxs([...specimen.bankTransactions].filter((t) => !filter || t.status === filter));
      setLoading(false);
      return;
    }
    setLoading(true);
    try {
      const [accs, rows] = await Promise.all([api.bankAccounts(session), api.bankTransactions(session, filter)]);
      setBankAccounts(accs);
      setTxs(rows);
      setErr("");
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not load banking feed.");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [session, filter]);

  async function handleMatch(tx: BankTransaction, entityType: string, targetId: string) {
    if (!session) return;
    if (session.specimen) {
      const target = specimen.bankTransactions.find((x) => x.id === tx.id);
      if (target) target.status = "MATCHED";
      await load();
      return;
    }
    try {
      await api.reconcileBankTx(session, tx.id, {
        match_type: entityType,
        target_id: targetId,
        gateway_fee_inr: tx.gateway_fee_inr,
      });
      await load();
      refresh();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Reconciliation failed.");
    }
  }

  async function handleBookDirect(tx: BankTransaction) {
    if (!session || session.specimen) return;
    const expAcc = accounts.find((a) => a.code === "5010") || accounts.find((a) => a.account_type === "EXPENSE");
    if (!expAcc) return;
    try {
      await api.reconcileBankTx(session, tx.id, {
        match_type: "EXPENSE_ACCOUNT",
        expense_account_id: expAcc.id,
        narration: tx.description,
      });
      await load();
      refresh();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not book directly.");
    }
  }

  return (
    <>
      <PageHead
        kicker="Banking & FX Gateways"
        title="Bank & Payment Gateway Reconciliation"
        lede="Connect HDFC/ICICI CSVs alongside Skydo, Wise, and PayPal settlements. FinOS matches receipts to open invoices, splits gateway fees, and posts AS 11 FX gain/loss."
        actions={
          allowPost ? (
            <>
              <button className="btn-quiet" type="button" onClick={() => setAddingAcc(true)}>Add account</button>
              <button className="btn" type="button" onClick={() => setImporting(true)}>Import CSV</button>
            </>
          ) : null
        }
      />

      <div className="balance-strip" style={{ marginTop: 22, flexWrap: "wrap" }}>
        {bankAccounts.length === 0 ? (
          <span style={{ color: "var(--stone)", fontSize: 13 }}>No bank or gateway accounts linked yet.</span>
        ) : (
          bankAccounts.map((ba) => (
            <div key={ba.id}>
              <span style={{ color: "var(--stone)", fontSize: 12 }}>
                {ba.provider_name} · {ba.currency} {ba.is_gateway ? "(Gateway)" : ""}
              </span>
              <div style={{ fontWeight: 560 }}>{ba.account_label} <span className="num" style={{ color: "var(--stone)", fontSize: 12 }}>{ba.account_number_masked}</span></div>
            </div>
          ))
        )}
      </div>

      <div className="filters">
        <div className="bind three" style={{ width: 320 }} role="group" aria-label="Transaction status">
          <button type="button" data-on={filter === "UNMATCHED"} onClick={() => setFilter("UNMATCHED")}>Needs Match</button>
          <button type="button" data-on={filter === "MATCHED"} onClick={() => setFilter("MATCHED")}>Reconciled</button>
          <button type="button" data-on={filter === ""} onClick={() => setFilter("")}>All</button>
        </div>
      </div>

      {err ? <p className="err" style={{ marginTop: 14 }}>{err}</p> : null}

      {loading ? (
        <p className="lede">Reading bank lines…</p>
      ) : txs.length === 0 ? (
        <p className="lede">Nothing waiting in this view.</p>
      ) : (
        <div className="sheet">
          <table className="khata">
            <thead>
              <tr>
                <th>Date</th>
                <th>Account</th>
                <th>Narration / Ref</th>
                <th className="num">Outflow (₹)</th>
                <th className="num">Inflow (₹)</th>
                <th>Smart Match & Action</th>
              </tr>
            </thead>
            <tbody>
              {txs.map((tx) => {
                const top = tx.suggestions?.[0];
                return (
                  <tr key={tx.id}>
                    <td className="num">{tx.tx_date}</td>
                    <td>{tx.provider_name}</td>
                    <td>
                      <strong>{tx.description}</strong>
                      <div style={{ color: "var(--stone)", fontSize: 12 }}>
                        {tx.reference_no || "—"}
                        {paise(tx.gateway_fee_inr) > 0 ? ` · Fee ₹${(paise(tx.gateway_fee_inr) / 100).toFixed(2)}` : ""}
                      </div>
                    </td>
                    <td className="num">{paise(tx.debit_inr) > 0 ? <Money value={paise(tx.debit_inr)} /> : "—"}</td>
                    <td className="num">{paise(tx.credit_inr) > 0 ? <Money value={paise(tx.credit_inr)} /> : "—"}</td>
                    <td>
                      {tx.status !== "UNMATCHED" ? (
                        <Mark tone="ok">{tx.status}</Mark>
                      ) : top ? (
                        <div className="stack" style={{ gap: 6 }}>
                          <div style={{ fontSize: 12 }}>
                            <Mark tone={top.confidence === "HIGH" ? "ok" : "wait"}>{top.confidence}</Mark>{" "}
                            <span>{top.doc_number} · {top.party_name}</span>
                          </div>
                          {allowPost ? (
                            <button className="btn-quiet" style={{ height: 28, fontSize: 12 }} type="button" onClick={() => handleMatch(tx, top.entity_type, top.entity_id)}>
                              Match & Post Voucher
                            </button>
                          ) : null}
                        </div>
                      ) : allowPost ? (
                        <button className="btn-quiet" style={{ height: 28, fontSize: 12 }} type="button" onClick={() => handleBookDirect(tx)}>
                          Book to Expense
                        </button>
                      ) : (
                        <Mark tone="wait">Unmatched</Mark>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {addingAcc ? (
        <AddBankDialog
          onClose={() => setAddingAcc(false)}
          onDone={async () => {
            setAddingAcc(false);
            await load();
          }}
        />
      ) : null}

      {importing ? (
        <ImportCSVDialog
          bankAccounts={bankAccounts}
          onClose={() => setImporting(false)}
          onDone={async () => {
            setImporting(false);
            await load();
          }}
        />
      ) : null}
    </>
  );
}

function AddBankDialog({ onClose, onDone }: { onClose: () => void; onDone: () => Promise<void> }) {
  const { session } = useSession();
  const [provider, setProvider] = useState("HDFC Bank");
  const [label, setLabel] = useState("Primary Current A/C");
  const [masked, setMasked] = useState("");
  const [currency, setCurrency] = useState("INR");
  const [isGateway, setIsGateway] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!session) return;
    if (session.specimen) {
      specimen.bankAccounts.push({
        id: `ba-${crypto.randomUUID().slice(0, 8)}`,
        account_id: "a-1010",
        account_code: isGateway ? "1023" : "1010",
        provider_name: provider,
        account_label: label,
        account_number_masked: masked,
        ifsc_or_swift: "",
        currency,
        is_gateway: isGateway,
      });
      await onDone();
      return;
    }
    setBusy(true);
    setErr("");
    try {
      await api.createBankAccount(session, {
        provider_name: provider,
        account_label: label,
        account_number_masked: masked,
        currency,
        is_gateway: isGateway,
      });
      await onDone();
    } catch (error) {
      setErr(error instanceof Error ? error.message : "Could not add account");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog label="Link bank or gateway account" onClose={onClose}>
      <form className="dialog-body" onSubmit={submit}>
        <h2>Link Bank or FX Gateway</h2>
        <div className="grid-2">
          <label className="lbl">
            Provider (HDFC, ICICI, Skydo, Wise, PayPal)
            <input className="field" value={provider} onChange={(e) => setProvider(e.target.value)} required />
          </label>
          <label className="lbl">
            Account Label
            <input className="field" value={label} onChange={(e) => setLabel(e.target.value)} required />
          </label>
        </div>
        <div className="grid-2">
          <label className="lbl">
            Account No (last 4 / masked)
            <input className="field" placeholder="••••4821" value={masked} onChange={(e) => setMasked(e.target.value)} />
          </label>
          <label className="lbl">
            Currency
            <input className="field" value={currency} onChange={(e) => setCurrency(e.target.value.toUpperCase())} />
          </label>
        </div>
        <label className="check">
          <input type="checkbox" checked={isGateway} onChange={(e) => setIsGateway(e.target.checked)} />
          Payment Gateway Clearing Account (Skydo / Wise / PayPal / Stripe)
        </label>
        {err ? <p className="err">{err}</p> : null}
        <div className="row-actions" style={{ justifyContent: "flex-end" }}>
          <button className="btn-quiet" type="button" onClick={onClose}>Cancel</button>
          <button className="btn" type="submit" disabled={busy}>{busy ? "Saving…" : "Save account"}</button>
        </div>
      </form>
    </Dialog>
  );
}

function ImportCSVDialog({
  bankAccounts,
  onClose,
  onDone,
}: {
  bankAccounts: BankAccount[];
  onClose: () => void;
  onDone: () => Promise<void>;
}) {
  const { session } = useSession();
  const [bankId, setBankId] = useState(bankAccounts[0]?.id ?? "");
  const [csvText, setCsvText] = useState("date,description,reference,debit,credit,fee\n2026-11-24,NORTHLINE WIRE EXP-2627-0001,SKY-101,0,422500,2500");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!session || !bankId) return;
    setBusy(true);
    setErr("");
    try {
      await api.importBankCSV(session, bankId, csvText);
      await onDone();
    } catch (error) {
      setErr(error instanceof Error ? error.message : "CSV import failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog label="Import bank CSV" onClose={onClose}>
      <form className="dialog-body" onSubmit={submit}>
        <h2>Import Bank or Gateway CSV</h2>
        <label className="lbl">
          Target Account
          <select className="field" value={bankId} onChange={(e) => setBankId(e.target.value)} required>
            {bankAccounts.map((b) => (
              <option key={b.id} value={b.id}>{b.provider_name} — {b.account_label}</option>
            ))}
          </select>
        </label>
        <label className="lbl">
          Upload CSV File
          <input
            type="file"
            accept=".csv,text/csv"
            onChange={async (e) => {
              const f = e.target.files?.[0];
              if (f) setCsvText(await f.text());
            }}
          />
        </label>
        <label className="lbl">
          CSV Preview
          <textarea className="field num" rows={5} value={csvText} onChange={(e) => setCsvText(e.target.value)} required />
        </label>
        {err ? <p className="err">{err}</p> : null}
        <div className="row-actions" style={{ justifyContent: "flex-end" }}>
          <button className="btn-quiet" type="button" onClick={onClose}>Cancel</button>
          <button className="btn" type="submit" disabled={busy || !bankId}>{busy ? "Importing…" : "Import statement"}</button>
        </div>
      </form>
    </Dialog>
  );
}
