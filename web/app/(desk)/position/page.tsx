"use client";

import Link from "next/link";
import { DeskGate, Figure, Money } from "@/components/ui";
import { useDesk } from "@/lib/desk";
import { formatPaise, indianFY, previousFY } from "@/lib/money";
import { attention, derivePosition } from "@/lib/position";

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
    </>
  );
}
