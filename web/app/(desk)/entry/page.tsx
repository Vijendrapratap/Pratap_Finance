"use client";

import Link from "next/link";
import { useMemo, useState } from "react";
import { DeskGate, Money, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { api } from "@/lib/api";
import { useDesk } from "@/lib/desk";
import { paise, toDecimalString } from "@/lib/money";
import { useSession } from "@/lib/session";

const kinds = [
  ["PAYMENT", "Payment"],
  ["RECEIPT", "Receipt"],
  ["SALES", "Sales"],
  ["PURCHASE", "Purchase"],
  ["JOURNAL", "Journal"],
  ["CONTRA", "Contra"],
  ["CREDIT_NOTE", "Credit note"],
  ["DEBIT_NOTE", "Debit note"],
];

type Line = { key: string; accountId: string; partyId: string; side: "debit" | "credit"; amount: string };

function blank(): Line {
  return { key: crypto.randomUUID(), accountId: "", partyId: "", side: "debit", amount: "" };
}

export default function EntryPage() {
  return (
    <DeskGate>
      <EntryBody />
    </DeskGate>
  );
}

function EntryBody() {
  const { accounts, parties, mode, refresh } = useDesk();
  const { session } = useSession();
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
  const [kind, setKind] = useState("JOURNAL");
  const [number, setNumber] = useState("");
  const [date, setDate] = useState(today);
  const [narration, setNarration] = useState("");
  const [lines, setLines] = useState<Line[]>([
    { ...blank(), side: "debit" },
    { ...blank(), side: "credit" },
  ]);
  const [error, setError] = useState("");
  const [posted, setPosted] = useState("");
  const [busy, setBusy] = useState(false);

  const allow = session ? can(session.role, "post") && !session.specimen : false;

  const parsed = useMemo(() => {
    let debit = 0;
    let credit = 0;
    const ready = lines.map((line) => {
      const amount = toDecimalString(line.amount);
      const paiseValue = amount ? paise(amount) : 0;
      if (line.side === "debit") debit += paiseValue;
      else credit += paiseValue;
      return { ...line, amount, paiseValue };
    });
    return { ready, debit, credit, difference: debit - credit };
  }, [lines]);

  const debitLine = parsed.ready.find((line) => line.side === "debit" && line.accountId);
  const creditLine = parsed.ready.find((line) => line.side === "credit" && line.accountId);
  const debitName = accounts.find((account) => account.id === debitLine?.accountId)?.name;
  const creditName = accounts.find((account) => account.id === creditLine?.accountId)?.name;
  const reading =
    debitName && creditName && parsed.difference === 0 && parsed.debit > 0
      ? `${debitName} is debited and ${creditName} is credited for the same amount.`
      : "Add at least two lines that meet. The voucher posts only when debit equals credit.";

  function update(key: string, patch: Partial<Line>) {
    setLines((current) => current.map((line) => (line.key === key ? { ...line, ...patch } : line)));
  }

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (!session || session.specimen) {
      setError("Specimen books are read-only. Sign in to post.");
      return;
    }
    if (!allow) {
      setError("This role cannot post vouchers.");
      return;
    }
    if (parsed.difference !== 0 || parsed.debit <= 0 || parsed.ready.length < 2) {
      setError("Debit and credit have to meet before this can post.");
      return;
    }
    if (parsed.ready.some((line) => !line.accountId || !line.amount)) {
      setError("Every line needs an account and an amount.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const voucher = await api.postVoucher(session, {
        voucher_number: number.trim(),
        voucher_type: kind,
        voucher_date: `${date}T12:00:00+05:30`,
        narration: narration.trim(),
        entries: parsed.ready.map((line) => ({
          account_id: line.accountId,
          ...(line.partyId ? { party_id: line.partyId } : {}),
          debit_inr: line.side === "debit" ? line.amount : "0.0000",
          credit_inr: line.side === "credit" ? line.amount : "0.0000",
        })),
      });
      setPosted(voucher.voucher_number);
      refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "The voucher was not posted.");
    } finally {
      setBusy(false);
    }
  }

  if (posted) {
    return (
      <>
        <PageHead kicker="Posted" title={`${posted} is in the books`} lede="It can be reversed from the party khata. It cannot be edited." />
        <div className="row-actions" style={{ marginTop: 20 }}>
          <Link className="btn" href="/books">
            Back to the books
          </Link>
          <button className="btn-quiet" type="button" onClick={() => setPosted("")}>
            Record another
          </button>
        </div>
      </>
    );
  }

  return (
    <>
      <PageHead
        kicker={mode === "ca" ? "Journal" : "Movement"}
        title={mode === "ca" ? "Post a voucher" : "Record an entry"}
        lede="A posted voucher is immutable. If it is wrong, reverse it. Do not expect an edit."
      />
      {session?.specimen ? (
        <p className="lede">Specimen books are read-only. Sign in to post a voucher.</p>
      ) : !allow ? (
        <p className="lede">This role can read the books. It cannot post.</p>
      ) : null}
      <form className="stack" style={{ marginTop: 22 }} onSubmit={submit}>
        <div className="grid-2">
          <label className="lbl">
            Kind
            <select className="field" value={kind} onChange={(event) => setKind(event.target.value)}>
              {kinds.map(([value, label]) => (
                <option key={value} value={value}>
                  {label}
                </option>
              ))}
            </select>
          </label>
          <label className="lbl">
            Number
            <input className="field num" required value={number} onChange={(event) => setNumber(event.target.value)} placeholder="JV/014" />
          </label>
          <label className="lbl">
            Date
            <input className="field" type="date" required value={date} onChange={(event) => setDate(event.target.value)} />
          </label>
          <label className="lbl">
            Narration
            <input className="field" required value={narration} onChange={(event) => setNarration(event.target.value)} placeholder="What this movement is" />
          </label>
        </div>
        {lines.map((line, index) => (
          <div className="line" key={line.key}>
            <select className="field" value={line.accountId} onChange={(event) => update(line.key, { accountId: event.target.value })} aria-label={`Account ${index + 1}`}>
              <option value="">Account</option>
              {accounts.map((account) => (
                <option key={account.id} value={account.id}>
                  {account.code} {account.name}
                </option>
              ))}
            </select>
            <select className="field" value={line.partyId} onChange={(event) => update(line.key, { partyId: event.target.value })} aria-label={`Party ${index + 1}`}>
              <option value="">Party, if any</option>
              {parties.map((party) => (
                <option key={party.id} value={party.id}>
                  {party.legal_name}
                </option>
              ))}
            </select>
            <select className="field" value={line.side} onChange={(event) => update(line.key, { side: event.target.value as Line["side"] })} aria-label={`Side ${index + 1}`}>
              <option value="debit">Debit</option>
              <option value="credit">Credit</option>
            </select>
            <input className="field num" inputMode="decimal" placeholder="0.00" value={line.amount} onChange={(event) => update(line.key, { amount: event.target.value })} aria-label={`Amount ${index + 1}`} />
            {lines.length > 2 ? (
              <button className="btn-quiet" type="button" onClick={() => setLines((current) => current.filter((item) => item.key !== line.key))}>
                Remove
              </button>
            ) : (
              <span />
            )}
          </div>
        ))}
        <div>
          <button className="btn-quiet" type="button" onClick={() => setLines((current) => [...current, blank()])}>
            Add a line
          </button>
        </div>
        <div className="balance-strip">
          <span>Debit <Money value={parsed.debit} /></span>
          <span>Credit <Money value={parsed.credit} /></span>
          <span>
            Difference <Money value={parsed.difference} />
          </span>
        </div>
        <p className="whisper" style={{ marginTop: 0 }}>
          Reading: {reading}
        </p>
        {error ? <p className="err">{error}</p> : null}
        <div className="row-actions">
          <button className="btn" type="submit" disabled={busy || !allow || parsed.difference !== 0 || parsed.debit <= 0}>
            {busy ? "Posting…" : "Post voucher"}
          </button>
          <Link className="btn-quiet" href="/books">
            Cancel
          </Link>
        </div>
      </form>
    </>
  );
}
