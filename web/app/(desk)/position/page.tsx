"use client";

import Link from "next/link";
import { DeskGate, Figure, Mark, Money } from "@/components/ui";
import { useDesk } from "@/lib/desk";
import { upcomingComplianceDates } from "@/lib/indian-tax";
import { formatPaise, indianFY, previousFY } from "@/lib/money";
import { attention, derivePosition } from "@/lib/position";
import { specimen } from "@/lib/specimen";

export default function PositionPage() {
  return (
    <DeskGate>
      <PositionBody />
    </DeskGate>
  );
}

function PositionBody() {
  const { mode, fy, setFy, trial, ageingAP, ageingAR, audit } = useDesk();
  const position = derivePosition(trial);
  const notes = attention(ageingAP, ageingAR, audit, position);
  const current = indianFY();
  const years = [current, previousFY(current)];
  const founderShort = position.shortfall > 0;
  const caBroken = position.difference !== 0;
  const empty = position.debit === 0 && position.credit === 0;
  const deadlines = upcomingComplianceDates({ stateCode: specimen.tenantProfile.state_code, qrmp: false }).slice(0, 4);

  return (
    <>
      <header className="head">
        <div>
          <p className="kicker">Financial year {fy}</p>
          <h1>{mode === "ca" ? "Do the books balance?" : "Where the company stands"}</h1>
        </div>
        <div className="bind" style={{ width: 220 }} role="group" aria-label="Financial year">
          {years.map((year) => (
            <button key={year} type="button" data-on={fy === year} onClick={() => setFy(year)}>
              {year}
            </button>
          ))}
        </div>
      </header>

      <div className="row-actions" style={{ marginTop: 18 }}>
        <Link className="btn" href="/sales">+ Send Invoice</Link>
        <Link className="btn-quiet" href="/purchases">+ Book Bill / Receipt</Link>
        <Link className="btn-quiet" href="/parties">+ Add Client / Vendor</Link>
        <Link className="btn-quiet" href="/gst">File GST</Link>
        <Link className="btn-gold" href="/copilot">AI Copilot & Approvals</Link>
      </div>

      <section className="folio">
        <div className="folio-rule" aria-hidden="true" />
        <div>
          {mode === "ca" ? (
            empty ? (
              <>
                <p className="kicker">Trial balance · {fy}</p>
                <Figure word="Empty" />
                <p className="lede">Nothing has been posted in this financial year.</p>
              </>
            ) : caBroken ? (
              <>
                <p className="kicker">Out of balance</p>
                <Figure value={position.difference} late />
                <p className="lede">Debits {formatPaise(position.debit)} and credits {formatPaise(position.credit)} do not meet. A posted year should not look like this.</p>
              </>
            ) : (
              <>
                <p className="kicker">Trial balance · {fy}</p>
                <Figure word="Balanced" />
                <p className="lede">
                  Debits and credits both stand at ₹{formatPaise(position.debit)}.
                </p>
              </>
            )
          ) : empty ? (
            <>
              <p className="kicker">Safe to spend</p>
              <Figure value={0} />
              <p className="lede">Nothing has been posted in this financial year, so there is no bank balance to read.</p>
            </>
          ) : founderShort ? (
            <>
              <p className="kicker">Short for tax already on the books</p>
              <Figure value={position.shortfall} late />
              <p className="lede">GST and TDS on the books are higher than the bank. Do not treat the bank balance as free to spend.</p>
            </>
          ) : (
            <>
              <p className="kicker">Safe to spend</p>
              <Figure value={position.safe} />
              <p className="lede">
                ₹{formatPaise(position.bank)} in the bank, after ₹{formatPaise(position.reserved)} set aside for GST and TDS. This is a reading of the ledger, not a payment advice.
              </p>
            </>
          )}

          <ul className="ruled">
            <li>
              <span>In the bank</span>
              <b><Money value={position.bank} /></b>
            </li>
            {position.clearing !== 0 ? (
              <li>
                <span>Still in transit — PayPal, Wise, Skydo, Payoneer</span>
                <b><Money value={position.clearing} /></b>
              </li>
            ) : null}
            <li>
              <span>Clients owe</span>
              <b><Money value={position.receivable} /></b>
            </li>
            <li>
              <span>You owe vendors</span>
              <b><Money value={position.payable} /></b>
            </li>
            <li>
              <span>{position.itcExcess > 0 ? "GST input above output tax" : "Set aside for GST"}</span>
              <b><Money value={position.itcExcess > 0 ? position.itcExcess : position.gstNet} /></b>
            </li>
            <li>
              <span>Set aside for TDS</span>
              <b><Money value={Math.max(0, position.tds)} /></b>
            </li>
          </ul>
          <p className="whisper">
            Earned <Money value={position.income} /> this year · Spent <Money value={position.expense} />. Transit money is not included in safe to spend.{" "}
            <Link href="/books">Open the books</Link>
            {" · "}
            <Link href="/dues">See who is late</Link>
          </p>
        </div>
      </section>

      <section className="look">
        <p className="kicker">Needs a look</p>
        <ul>
          {notes.map((note) => (
            <li key={note.text}>
              <Link href={note.href}>
                <i className={`pip ${note.tone}`} aria-hidden="true" />
                <span>{note.text}</span>
              </Link>
            </li>
          ))}
        </ul>
      </section>

      <section className="look">
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "baseline", gap: 12 }}>
          <p className="kicker">Upcoming statutory deadlines</p>
          <div style={{ display: "flex", gap: 14, fontSize: 13 }}>
            <Link href="/gst" style={{ textDecoration: "underline", color: "var(--stone)" }}>GST workbench</Link>
            <Link href="/tools" style={{ textDecoration: "underline", color: "var(--stone)" }}>Full calendar & calculators</Link>
          </div>
        </div>
        <ul>
          {deadlines.map((d) => (
            <li key={d.id}>
              <Link href="/gst">
                <i className={`pip ${d.status === "OVERDUE" ? "late" : d.status === "DUE_SOON" ? "wait" : "ok"}`} aria-hidden="true" />
                <span>
                  <strong>{d.dueLabel}</strong> · {d.filing} ({d.periodLabel}) — <span style={{ color: "var(--stone)" }}>{d.note}</span>
                </span>
                <span style={{ marginLeft: "auto" }}>
                  <Mark tone={d.status === "OVERDUE" ? "late" : d.status === "DUE_SOON" ? "wait" : "ok"}>
                    {d.daysLeft < 0 ? `${Math.abs(d.daysLeft)}d overdue` : d.daysLeft === 0 ? "Due today" : `In ${d.daysLeft}d`}
                  </Mark>
                </span>
              </Link>
            </li>
          ))}
        </ul>
      </section>
    </>
  );
}
