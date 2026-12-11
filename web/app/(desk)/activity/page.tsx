"use client";

import Link from "next/link";
import { useEffect, useMemo, useState } from "react";
import { DeskGate, Mark, PageHead } from "@/components/ui";
import { api } from "@/lib/api";
import { useSession } from "@/lib/session";
import { specimen } from "@/lib/specimen";
import type { ActivityItem } from "@/lib/types";

const tables = [
  { id: "", label: "All activity" },
  { id: "invoices", label: "Invoices" },
  { id: "bills", label: "Vendor Bills" },
  { id: "documents", label: "Document Vault" },
  { id: "vouchers", label: "Ledger Vouchers" },
  { id: "parties", label: "Parties" },
];

export default function ActivityPage() {
  return (
    <DeskGate>
      <ActivityBody />
    </DeskGate>
  );
}

function ActivityBody() {
  const { session } = useSession();
  const [rows, setRows] = useState<ActivityItem[]>([]);
  const [table, setTable] = useState("");
  const [query, setQuery] = useState("");
  const [loading, setLoading] = useState(true);
  const [err, setErr] = useState("");

  useEffect(() => {
    if (!session) return;
    if (session.specimen) {
      setRows(specimen.activity.filter((a) => !table || a.table_name === table));
      setLoading(false);
      return;
    }
    let cancelled = false;
    setLoading(true);
    api
      .activity(session, table)
      .then((res) => {
        if (!cancelled) {
          setRows(res);
          setErr("");
        }
      })
      .catch((e) => {
        if (!cancelled) setErr(e instanceof Error ? e.message : "Could not load activity log.");
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [session, table]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return rows;
    return rows.filter((r) => `${r.summary} ${r.actor_name} ${r.table_name}`.toLowerCase().includes(q));
  }, [rows, query]);

  return (
    <>
      <PageHead
        kicker="MCA Rule 3(1) Edit Log"
        title="Activity & change history"
        lede="Every invoice, bill, document upload, party edit, and voucher posting is logged permanently with field diffs and SHA-256 chain hashes."
        actions={
          <Link className="btn-quiet" href="/audit">
            Verify hash chain
          </Link>
        }
      />

      <div className="filters">
        <input className="field" placeholder="Search person, invoice, or action" value={query} onChange={(e) => setQuery(e.target.value)} />
        <select className="field" style={{ maxWidth: 200 }} value={table} onChange={(e) => setTable(e.target.value)}>
          {tables.map((t) => (
            <option key={t.id} value={t.id}>{t.label}</option>
          ))}
        </select>
      </div>

      {err ? <p className="err" style={{ marginTop: 14 }}>{err}</p> : null}

      {loading ? (
        <p className="lede">Reading audit trail…</p>
      ) : filtered.length === 0 ? (
        <p className="lede">No activity recorded for this filter yet.</p>
      ) : (
        <div className="sheet">
          <table className="khata">
            <thead>
              <tr>
                <th className="num">Seq</th>
                <th>When</th>
                <th>Who</th>
                <th>What happened</th>
                <th className="num">Chain Hash</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((item) => (
                <tr key={item.chain_seq}>
                  <td className="num">#{item.chain_seq}</td>
                  <td className="num" style={{ whiteSpace: "nowrap" }}>
                    {new Date(item.occurred_at).toLocaleString("en-IN", { dateStyle: "medium", timeStyle: "short" })}
                  </td>
                  <td>
                    <strong>{item.actor_name}</strong>
                    <div style={{ color: "var(--stone)", fontSize: 12 }}>{item.actor_role}</div>
                  </td>
                  <td>
                    <div>
                      <Mark>{item.action}</Mark>{" "}
                      <span style={{ marginLeft: 6 }}>{item.summary}</span>
                    </div>
                    {item.changes && item.changes.length > 0 ? (
                      <div style={{ marginTop: 6, color: "var(--stone)", fontSize: 12 }}>
                        {item.changes.map((c) => (
                          <div key={c.field}>
                            <span className="num">{c.field}</span>: {c.before} → <strong>{c.after}</strong>
                          </div>
                        ))}
                      </div>
                    ) : null}
                  </td>
                  <td className="num">{item.row_hash.slice(0, 10)}…</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  );
}
