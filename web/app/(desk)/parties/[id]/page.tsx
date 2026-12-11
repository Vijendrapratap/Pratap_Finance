"use client";

import Link from "next/link";
import { useParams } from "next/navigation";
import { useEffect, useMemo, useState } from "react";
import { Dialog, DeskGate, Figure, Mark, Money, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { api } from "@/lib/api";
import { useDesk } from "@/lib/desk";
import { paise } from "@/lib/money";
import { useSession } from "@/lib/session";
import { specimen } from "@/lib/specimen";
import { balanceWords, formatDay, movementWords, partyName, voucherLabel } from "@/lib/text";
import type { LedgerLine } from "@/lib/types";

export default function PartyPage() {
  return (
    <DeskGate>
      <PartyBody />
    </DeskGate>
  );
}

function PartyBody() {
  const params = useParams<{ id: string }>();
  const { parties, mode, refresh } = useDesk();
  const { session } = useSession();
  const party = parties.find((item) => item.id === params.id);
  const [lines, setLines] = useState<LedgerLine[] | null>(null);
  const [error, setError] = useState("");
  const [reverseId, setReverseId] = useState<string | null>(null);

  useEffect(() => {
    if (!session || !party) return;
    let cancelled = false;
    if (session.specimen) {
      setLines(specimen.ledgers[party.id] ?? []);
      return;
    }
    api
      .ledger(session, party.id)
      .then((rows) => {
        if (!cancelled) setLines(rows);
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(err instanceof Error ? err.message : "The khata could not be opened.");
      });
    return () => {
      cancelled = true;
    };
  }, [party, session]);

  const groups = useMemo(() => {
    const map = new Map<string, LedgerLine[]>();
    for (const line of lines ?? []) {
      const list = map.get(line.voucher_id) ?? [];
      list.push(line);
      map.set(line.voucher_id, list);
    }
    return [...map.entries()];
  }, [lines]);

  if (!party) {
    return (
      <>
        <PageHead kicker="Khata" title="This party is not in the books" />
        <p className="lede">
          <Link href="/parties">Back to parties</Link>
        </p>
      </>
    );
  }

  const last = lines?.[lines.length - 1];
  const running = last ? paise(last.running_balance_inr) : 0;
  const allowReverse = session ? can(session.role, "reverse") && !session.specimen : false;

  return (
    <>
      <PageHead
        kicker={party.party_type === "VENDOR" ? "Vendor khata" : "Client khata"}
        title={partyName(party)}
        lede={mode === "ca" ? party.legal_name : balanceWords(party.party_type, running)}
        actions={
          <Link className="btn-quiet" href="/parties">
            All parties
          </Link>
        }
      />
      <p className="whisper" style={{ marginTop: 12 }}>
        {party.gstin ? <span className="num">{party.gstin}</span> : null}
        {party.gstin ? " · " : null}
        {party.is_foreign ? `Outside India · ${party.country_code}` : "India"}
        {party.pan_on_file ? " · PAN on file" : ""}
        {party.is_msme ? <span style={{ marginLeft: 8 }}><Mark tone="wait">MSME · 45 days</Mark></span> : null}
      </p>
      {lines && lines.length > 0 ? <Figure value={Math.abs(running)} /> : null}
      {error ? <p className="err">{error}</p> : null}
      {lines && lines.length === 0 ? <p className="lede">Nothing has been posted against this name.</p> : null}
      {groups.length > 0 ? (
        <div className="sheet">
          <table className="khata">
            <thead>
              <tr>
                <th>Date</th>
                <th>What happened</th>
                <th className="num">Debit</th>
                <th className="num">Credit</th>
                <th className="num">Balance</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {groups.map(([id, group]) =>
                group.map((line, index) => (
                  <tr key={`${id}-${line.line_no}`}>
                    <td className="num">{index === 0 ? formatDay(line.voucher_date) : ""}</td>
                    <td>
                      {index === 0 ? (
                        <>
                          <strong>{line.voucher_number}</strong> {voucherLabel(line.voucher_type)}
                          <div style={{ color: "var(--stone)" }}>
                            {mode === "ca" ? line.voucher_narration : movementWords(party.party_type, paise(line.debit_inr), paise(line.credit_inr))}
                            {mode === "ca" ? "" : ` · ${line.voucher_narration}`}
                          </div>
                        </>
                      ) : (
                        <span style={{ color: "var(--stone)" }}>{line.account_name}</span>
                      )}
                    </td>
                    <td className="num">{paise(line.debit_inr) ? <Money value={paise(line.debit_inr)} /> : "—"}</td>
                    <td className="num">{paise(line.credit_inr) ? <Money value={paise(line.credit_inr)} /> : "—"}</td>
                    <td className="num">
                      <Money value={paise(line.running_balance_inr)} />
                    </td>
                    <td>
                      {index === 0 && allowReverse ? (
                        <button className="btn-quiet" type="button" onClick={() => setReverseId(id)}>
                          Reverse
                        </button>
                      ) : null}
                    </td>
                  </tr>
                )),
              )}
            </tbody>
          </table>
        </div>
      ) : null}
      {mode === "founder" ? (
        <p className="whisper">A positive running balance on a client means they owe you. On a vendor, a negative balance means you owe them.</p>
      ) : null}
      {reverseId && session ? (
        <ReverseDialog
          voucherId={reverseId}
          onClose={() => setReverseId(null)}
          onDone={() => {
            setReverseId(null);
            setLines(null);
            refresh();
            api.ledger(session, party.id).then(setLines).catch(() => setError("Reversed, but the khata did not reload."));
          }}
        />
      ) : null}
    </>
  );
}

function ReverseDialog({ voucherId, onClose, onDone }: { voucherId: string; onClose: () => void; onDone: () => void }) {
  const { session } = useSession();
  const [reason, setReason] = useState("");
  const [date, setDate] = useState(new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date()));
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (!session) return;
    setBusy(true);
    setError("");
    try {
      await api.reverse(session, voucherId, { reversal_date: date, reason });
      onDone();
    } catch (err) {
      setError(err instanceof Error ? err.message : "The voucher was not reversed.");
      setBusy(false);
    }
  }

  return (
    <Dialog label="Reverse voucher" onClose={onClose}>
      <form className="dialog-body" onSubmit={submit}>
        <h2>Reverse this voucher</h2>
        <p className="lede" style={{ marginTop: 0 }}>
          The original stays in the books. A linked reversal is posted against it. This cannot be undone by editing.
        </p>
        <label className="lbl">
          Date
          <input className="field" type="date" required value={date} onChange={(event) => setDate(event.target.value)} />
        </label>
        <label className="lbl">
          Reason
          <textarea className="field" required value={reason} onChange={(event) => setReason(event.target.value)} />
        </label>
        {error ? <p className="err">{error}</p> : null}
        <div className="row-actions">
          <button className="btn" type="submit" disabled={busy}>
            {busy ? "Reversing…" : "Post the reversal"}
          </button>
          <button className="btn-quiet" type="button" onClick={onClose}>
            Cancel
          </button>
        </div>
      </form>
    </Dialog>
  );
}
