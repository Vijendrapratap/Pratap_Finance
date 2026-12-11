"use client";

import Link from "next/link";
import { useState } from "react";
import { DeskGate, Money, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { useDesk } from "@/lib/desk";
import { paise } from "@/lib/money";
import { normalNet } from "@/lib/position";
import { useSession } from "@/lib/session";

const groups = [
  { id: "ASSET", founder: "Money the company holds", ca: "Assets" },
  { id: "LIABILITY", founder: "Money the company owes", ca: "Liabilities" },
  { id: "EQUITY", founder: "Capital", ca: "Equity" },
  { id: "INCOME", founder: "Earned this year", ca: "Income" },
  { id: "EXPENSE", founder: "Spent this year", ca: "Expenses" },
];

export default function BooksPage() {
  return (
    <DeskGate>
      <BooksBody />
    </DeskGate>
  );
}

function BooksBody() {
  const { mode, fy, trial } = useDesk();
  const { session } = useSession();
  const [quiet, setQuiet] = useState(false);
  const allowPost = session ? can(session.role, "post") && !session.specimen : false;

  return (
    <>
      <PageHead
        kicker={`Trial balance · ${fy}`}
        title={mode === "ca" ? "The books" : "What moved this year"}
        lede={mode === "ca" ? "Debit and credit, by account. Only posted and reversed vouchers are included." : "Each figure is the balance in the account’s normal direction."}
        actions={
          <>
            <button className="btn-quiet" type="button" onClick={() => setQuiet((value) => !value)}>
              {quiet ? "Hide quiet accounts" : "Show quiet accounts"}
            </button>
            {allowPost ? (
              <Link className="btn" href="/entry">
                Record an entry
              </Link>
            ) : null}
          </>
        }
      />
      <div className="sheet">
        <table className="khata">
          <thead>
            <tr>
              {mode === "ca" ? <th>Code</th> : null}
              <th>Account</th>
              {mode === "ca" ? (
                <>
                  <th className="num">Debit</th>
                  <th className="num">Credit</th>
                </>
              ) : (
                <th className="num">Balance</th>
              )}
            </tr>
          </thead>
          <tbody>
            {groups.map((group) => {
              const rows = trial.filter((row) => row.account_type === group.id && (quiet || normalNet(row) !== 0 || paise(row.total_debit) !== 0));
              if (rows.length === 0) return null;
              return [
                <tr className="group" key={`${group.id}-h`}>
                  <td colSpan={mode === "ca" ? 4 : 2}>{mode === "ca" ? group.ca : group.founder}</td>
                </tr>,
                ...rows.map((row) => {
                  const net = normalNet(row);
                  const contra = row.account_type === "ASSET" && row.normal_balance === "CREDIT";
                  return (
                    <tr key={row.account_id}>
                      {mode === "ca" ? <td className="num">{row.code}</td> : null}
                      <td>
                        {row.name}
                        {mode === "ca" ? <div style={{ color: "var(--stone)", fontSize: 12 }}>{row.schedule_iii_group.replaceAll("_", " ").toLowerCase()}</div> : null}
                      </td>
                      {mode === "ca" ? (
                        <>
                          <td className="num">{paise(row.total_debit) ? <Money value={paise(row.total_debit)} /> : "—"}</td>
                          <td className="num">{paise(row.total_credit) ? <Money value={paise(row.total_credit)} /> : "—"}</td>
                        </>
                      ) : (
                        <td className="num">
                          <Money value={net} />
                          {contra ? <div style={{ color: "var(--stone)", fontFamily: "var(--font-sans)" }}>against assets</div> : null}
                        </td>
                      )}
                    </tr>
                  );
                }),
              ];
            })}
          </tbody>
        </table>
      </div>
    </>
  );
}
