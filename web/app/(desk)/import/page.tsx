"use client";

import { useState } from "react";
import { DeskGate, Money, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { api } from "@/lib/api";
import { useDesk } from "@/lib/desk";
import { paise } from "@/lib/money";
import { useSession } from "@/lib/session";
import type { TallyResult } from "@/lib/types";

export default function ImportPage() {
  return (
    <DeskGate>
      <ImportBody />
    </DeskGate>
  );
}

function ImportBody() {
  const { mode } = useDesk();
  const { session } = useSession();
  const [result, setResult] = useState<TallyResult | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const allow = session ? can(session.role, "tally") && !session.specimen : false;

  async function read(file: File) {
    if (!session) return;
    if (session.specimen) {
      setError("Specimen books do not read files. Sign in to check a Tally export.");
      return;
    }
    setBusy(true);
    setError("");
    setResult(null);
    try {
      const text = await file.text();
      const contentType = file.name.toLowerCase().endsWith(".xml") || text.trim().startsWith("<") ? "application/xml" : "application/json";
      setResult(await api.tally(session, text, contentType));
    } catch (err) {
      setError(err instanceof Error ? err.message : "The file could not be read.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHead
        kicker={mode === "ca" ? "Tally import" : "From the old books"}
        title="Read a Tally export"
        lede="This checks masters and opening balances. It does not write them into the books. Posting opening balances stays a separate, confirmed step."
      />
      {!allow && !session?.specimen ? <p className="lede">This role cannot read a Tally export.</p> : null}
      <label
        className="drop"
        onDragOver={(event) => event.preventDefault()}
        onDrop={(event) => {
          event.preventDefault();
          const file = event.dataTransfer.files?.[0];
          if (file) void read(file);
        }}
      >
        <strong>{busy ? "Reading…" : "Drop a Tally XML or JSON file"}</strong>
        <span style={{ color: "var(--stone)" }}>or choose one from this computer</span>
        <input
          type="file"
          accept=".xml,.json,application/json,text/xml"
          hidden
          disabled={!allow && !session?.specimen}
          onChange={(event) => {
            const file = event.target.files?.[0];
            if (file) void read(file);
          }}
        />
      </label>
      {error ? <p className="err">{error}</p> : null}
      {result ? (
        <>
          <section className="folio">
            <div className="folio-rule" />
            <div>
              <p className="kicker">{result.company_name || "Tally company"} · {result.format}</p>
              <p className={result.balanced ? "figure word" : "figure is-late"} style={{ fontSize: 56 }}>
                {result.balanced ? "Balanced" : "Out"}
              </p>
              <p className="lede">
                Debits ₹{result.total_debit} and credits ₹{result.total_credit}
                {result.balanced ? " meet." : ` differ by ₹${result.imbalance_amount}. Nothing can be posted from an unbalanced file.`}
              </p>
            </div>
          </section>
          <div className="sheet">
            <table className="khata">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Group</th>
                  <th>Kind</th>
                  <th className="num">Opening</th>
                </tr>
              </thead>
              <tbody>
                {result.masters.map((master) => (
                  <tr key={`${master.name}-${master.parent_group}`}>
                    <td>{master.name}</td>
                    <td>{master.parent_group}</td>
                    <td>{master.is_party ? master.party_type || "Party" : "Ledger"}</td>
                    <td className="num">
                      <Money value={paise(master.opening_balance)} /> {master.is_debit ? "Dr" : "Cr"}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      ) : null}
    </>
  );
}
