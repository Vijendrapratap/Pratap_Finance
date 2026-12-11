"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useState } from "react";
import { ReminderDialog } from "@/components/reminder-dialog";
import { DeskGate, Mark, Money, PageHead } from "@/components/ui";
import { useDesk } from "@/lib/desk";
import { useListKeys } from "@/lib/keys";
import { paise } from "@/lib/money";
import { specimen, specimenCompany } from "@/lib/specimen";
import type { AgeingRow } from "@/lib/types";

const buckets = [
  ["bucket_0_15", "0–15"],
  ["bucket_16_30", "16–30"],
  ["bucket_31_45", "31–45"],
  ["bucket_46_90", "46–90"],
  ["bucket_90_plus", "90+"],
] as const;

export default function DuesPage() {
  return (
    <DeskGate>
      <DuesBody />
    </DeskGate>
  );
}

function DuesBody() {
  const { mode, ageingAR, ageingAP, parties } = useDesk();
  const [view, setView] = useState<"AR" | "AP">("AR");
  const [reminding, setReminding] = useState<AgeingRow | null>(null);
  const router = useRouter();
  const rows = view === "AR" ? ageingAR : ageingAP;
  const open = useCallback(
    (index: number) => {
      const row = rows[index];
      if (row) router.push(`/parties/${row.party_id}`);
    },
    [router, rows],
  );
  const cursor = useListKeys(rows.length, open);

  return (
    <>
      <PageHead
        kicker={mode === "ca" ? "Ageing" : "Dues"}
        title={view === "AR" ? (mode === "ca" ? "Receivables" : "Who still owes you") : mode === "ca" ? "Payables" : "Who you still owe"}
        lede={
          view === "AP"
            ? "MSME vendors must be paid inside 45 days. Money in the last two columns is already outside that window."
            : "How long client money has been open. Dues are aged as of today, not by financial year."
        }
        actions={
          <div className="bind" style={{ width: 240 }} role="group" aria-label="Which dues">
            <button type="button" data-on={view === "AR"} onClick={() => setView("AR")}>
              Clients
            </button>
            <button type="button" data-on={view === "AP"} onClick={() => setView("AP")}>
              Vendors
            </button>
          </div>
        }
      />
      {rows.length === 0 ? (
        <p className="lede">Nobody has an open balance on this side.</p>
      ) : (
        <div className="sheet">
          <table className="khata">
            <thead>
              <tr>
                <th>Party</th>
                {buckets.map(([, label]) => (
                  <th key={label} className="num">
                    {label}
                  </th>
                ))}
                <th className="num">Open</th>
                {view === "AR" ? <th className="num">Action</th> : null}
              </tr>
            </thead>
            <tbody>
              {rows.map((row, index) => (
                <tr key={row.party_id} data-active={index === cursor}>
                  <td>
                    <Link href={`/parties/${row.party_id}`}>{row.legal_name}</Link>
                    {row.is_msme ? <span style={{ marginLeft: 8 }}><Mark tone={pastMsme(row) ? "late" : "wait"}>{pastMsme(row) ? "Past 45 days" : "MSME"}</Mark></span> : null}
                  </td>
                  {buckets.map(([key]) => (
                    <td key={key} className="num">
                      <Bucket view={view} value={paise(row[key])} />
                    </td>
                  ))}
                  <td className="num">
                    <strong>
                      <Bucket view={view} value={paise(row.net_balance)} always />
                    </strong>
                  </td>
                  {view === "AR" ? (
                    <td className="num">
                      {paise(row.net_balance) > 0 ? (
                        <button
                          className="btn-quiet"
                          type="button"
                          style={{ padding: "4px 10px", fontSize: 12 }}
                          onClick={(e) => {
                            e.stopPropagation();
                            setReminding(row);
                          }}
                        >
                          Remind
                        </button>
                      ) : null}
                    </td>
                  ) : null}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {reminding ? (
        <ReminderDialog
          companyName={specimenCompany}
          partyName={reminding.legal_name}
          invoiceNumber="Open Receivable Balance"
          amountDuePaise={Math.max(0, paise(reminding.net_balance))}
          daysOverdue={
            paise(reminding.bucket_90_plus) > 0
              ? 90
              : paise(reminding.bucket_46_90) > 0
                ? 46
                : paise(reminding.bucket_31_45) > 0
                  ? 31
                  : undefined
          }
          upiId={specimen.tenantProfile.upi_id}
          initialPhone={parties.find((p) => p.id === reminding.party_id)?.phone}
          onClose={() => setReminding(null)}
        />
      ) : null}
    </>
  );
}

function pastMsme(row: AgeingRow) {
  return row.is_msme && paise(row.bucket_46_90) + paise(row.bucket_90_plus) < 0;
}

function Bucket({ view, value, always }: { view: "AR" | "AP"; value: number; always?: boolean }) {
  if (value === 0 && !always) return <span style={{ color: "var(--faint)" }}>—</span>;
  const shown = view === "AP" ? -value : value;
  const otherWay = view === "AP" ? value > 0 : value < 0;
  return (
    <span>
      <Money value={shown} />
      {otherWay ? <span style={{ color: "var(--stone)" }}> other way</span> : null}
    </span>
  );
}
