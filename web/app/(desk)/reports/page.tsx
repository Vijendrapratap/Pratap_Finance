"use client";

import { useEffect, useState } from "react";
import { DeskGate, Figure, Mark, Money, PageHead } from "@/components/ui";
import { api } from "@/lib/api";
import { useDesk } from "@/lib/desk";
import { paise } from "@/lib/money";
import { useSession } from "@/lib/session";
import { specimen } from "@/lib/specimen";
import type { FinancialStatements, StatementSection } from "@/lib/types";

export default function ReportsPage() {
  return (
    <DeskGate>
      <ReportsBody />
    </DeskGate>
  );
}

function ReportsBody() {
  const { fy, mode } = useDesk();
  const { session } = useSession();
  const [tab, setTab] = useState<"BS" | "PNL" | "CF">("BS");
  const [stmt, setStmt] = useState<FinancialStatements | null>(null);
  const [loading, setLoading] = useState(true);
  const [err, setErr] = useState("");
  const [explainedCode, setExplainedCode] = useState<string | null>(null);

  useEffect(() => {
    if (!session) return;
    if (session.specimen) {
      setStmt(fy === "2026-27" ? specimen.statements : {
        ...specimen.statements,
        financial_year: fy,
        total_assets_inr: "0",
        total_liabilities_inr: "0",
        total_equity_inr: "0",
        total_liab_and_equity_inr: "0",
        assets: [],
        liabilities: [],
        equity: [],
        total_income_inr: "0",
        total_expense_inr: "0",
        net_profit_inr: "0",
        profit_and_loss: [],
        cash_opening_inr: "0",
        cash_operating_inr: "0",
        cash_investing_inr: "0",
        cash_financing_inr: "0",
        cash_closing_inr: "0",
        founder_plain_summary: `No posted entries in FY ${fy} yet.`,
      });
      setLoading(false);
      return;
    }
    let cancelled = false;
    setLoading(true);
    api
      .statements(session, fy)
      .then((res) => {
        if (!cancelled) {
          setStmt(res);
          setErr("");
        }
      })
      .catch((e) => {
        if (!cancelled) setErr(e instanceof Error ? e.message : "Could not compute financial statements.");
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [session, fy]);

  async function downloadTally() {
    if (!session || session.specimen) return;
    try {
      const blob = await api.exportTallyXML(session, fy);
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `finos_tally_${fy}.xml`;
      a.click();
      URL.revokeObjectURL(url);
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not export Tally XML.");
    }
  }

  return (
    <>
      <PageHead
        kicker={mode === "ca" ? `Schedule III Financial Statements · ${fy}` : `Company Health · ${fy}`}
        title={mode === "ca" ? "Balance Sheet, P&L & Cash Flow" : "What the company owns, owes & earned"}
        lede="Computed live from posted ledger entries. Toggle Founder / CA mode on the left or click Explain on any line for plain English."
        actions={
          <div className="row-actions">
            {!session?.specimen ? (
              <button className="btn-quiet" type="button" onClick={downloadTally}>Export Tally XML</button>
            ) : null}
            <div className="bind three" style={{ width: 320 }} role="group" aria-label="Statement view">
              <button type="button" data-on={tab === "BS"} onClick={() => setTab("BS")}>Balance Sheet</button>
              <button type="button" data-on={tab === "PNL"} onClick={() => setTab("PNL")}>Profit & Loss</button>
              <button type="button" data-on={tab === "CF"} onClick={() => setTab("CF")}>Cash Flow</button>
            </div>
          </div>
        }
      />

      {err ? <p className="err" style={{ marginTop: 18 }}>{err}</p> : null}
      {loading || !stmt ? <p className="lede">Computing statements…</p> : (
        <>
          <section className="folio">
            <div className="folio-rule" aria-hidden="true" />
            <div>
              <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
                <p className="kicker">
                  {tab === "BS" ? "Net Assets (Assets = Liabilities + Equity)" : tab === "PNL" ? `Net Profit · Margin ${stmt.net_margin_pct}%` : "Closing Cash & Gateways"}
                </p>
                {tab === "BS" ? (
                  <Mark tone={stmt.balance_sheet_balanced ? "ok" : "late"}>
                    {stmt.balance_sheet_balanced ? "Balanced" : "Out of balance"}
                  </Mark>
                ) : null}
              </div>
              {tab === "BS" ? (
                <Figure value={paise(stmt.total_assets_inr)} />
              ) : tab === "PNL" ? (
                <Figure value={paise(stmt.net_profit_inr)} late={paise(stmt.net_profit_inr) < 0} />
              ) : (
                <Figure value={paise(stmt.cash_closing_inr)} />
              )}
              <p className="lede">{stmt.founder_plain_summary}</p>
              <p className="whisper">
                Monthly avg spend: ₹<Money value={paise(stmt.monthly_avg_expense_inr)} /> · Runway: <strong>{stmt.estimated_runway_months}</strong>
              </p>
            </div>
          </section>

          {tab === "BS" ? (
            <>
              <StatementTable
                title={mode === "ca" ? "I. Assets" : "What the company owns (Assets)"}
                sections={stmt.assets}
                totalLabel={mode === "ca" ? "Total Assets" : "Everything the company owns"}
                totalINR={stmt.total_assets_inr}
                mode={mode}
                explainedCode={explainedCode}
                onToggleExplain={(code) => setExplainedCode((cur) => (cur === code ? null : code))}
              />
              <StatementTable
                title={mode === "ca" ? "II. Liabilities" : "What the company owes (Liabilities)"}
                sections={stmt.liabilities}
                totalLabel={mode === "ca" ? "Total Liabilities" : "Total owed to vendors & government"}
                totalINR={stmt.total_liabilities_inr}
                mode={mode}
                explainedCode={explainedCode}
                onToggleExplain={(code) => setExplainedCode((cur) => (cur === code ? null : code))}
              />
              <StatementTable
                title={mode === "ca" ? "III. Equity & Reserves" : "Owner Capital & Retained Profit"}
                sections={stmt.equity}
                totalLabel={mode === "ca" ? "Total Equity + Liabilities" : "Total Liabilities + Owner Equity (must equal Assets)"}
                totalINR={stmt.total_liab_and_equity_inr}
                mode={mode}
                explainedCode={explainedCode}
                onToggleExplain={(code) => setExplainedCode((cur) => (cur === code ? null : code))}
              />
            </>
          ) : null}

          {tab === "PNL" ? (
            <StatementTable
              title={mode === "ca" ? `Statement of Profit & Loss (${fy})` : `Money Earned vs. Spent (${fy})`}
              sections={stmt.profit_and_loss}
              totalLabel={paise(stmt.net_profit_inr) >= 0 ? "Net Profit" : "Net Loss"}
              totalINR={stmt.net_profit_inr}
              mode={mode}
              explainedCode={explainedCode}
              onToggleExplain={(code) => setExplainedCode((cur) => (cur === code ? null : code))}
            />
          ) : null}

          {tab === "CF" ? (
            <div className="sheet">
              <table className="khata">
                <thead>
                  <tr>
                    <th>Cash Flow Component</th>
                    <th>What it means</th>
                    <th className="num">Amount (₹)</th>
                  </tr>
                </thead>
                <tbody>
                  <tr>
                    <td>Opening Cash & Gateways</td>
                    <td style={{ color: "var(--stone)" }}>Cash held at the start of FY {fy}</td>
                    <td className="num"><Money value={paise(stmt.cash_opening_inr)} /></td>
                  </tr>
                  <tr>
                    <td>Operating Cash Flow</td>
                    <td style={{ color: "var(--stone)" }}>Cash collected from clients minus vendor, cloud, and tax payments</td>
                    <td className="num"><Money value={paise(stmt.cash_operating_inr)} /></td>
                  </tr>
                  <tr>
                    <td>Investing Cash Flow</td>
                    <td style={{ color: "var(--stone)" }}>Laptops, servers, GPUs, and capital equipment bought</td>
                    <td className="num"><Money value={paise(stmt.cash_investing_inr)} /></td>
                  </tr>
                  <tr>
                    <td>Financing Cash Flow</td>
                    <td style={{ color: "var(--stone)" }}>Founder equity capital infused or dividends/loans</td>
                    <td className="num"><Money value={paise(stmt.cash_financing_inr)} /></td>
                  </tr>
                  <tr className="group">
                    <td colSpan={2}>Closing Cash & Gateways</td>
                    <td className="num">₹<Money value={paise(stmt.cash_closing_inr)} /></td>
                  </tr>
                </tbody>
              </table>
            </div>
          ) : null}
        </>
      )}
    </>
  );
}

function StatementTable({
  title,
  sections,
  totalLabel,
  totalINR,
  mode,
  explainedCode,
  onToggleExplain,
}: {
  title: string;
  sections: StatementSection[];
  totalLabel: string;
  totalINR: string;
  mode: "founder" | "ca";
  explainedCode: string | null;
  onToggleExplain: (code: string) => void;
}) {
  return (
    <div style={{ marginTop: 30 }}>
      <p className="kicker">{title}</p>
      <div className="sheet" style={{ marginTop: 10 }}>
        <table className="khata">
          <thead>
            <tr>
              {mode === "ca" ? <th>Code</th> : null}
              <th>Line Item</th>
              <th className="num">Amount (₹)</th>
              <th style={{ width: 90 }}></th>
            </tr>
          </thead>
          <tbody>
            {sections.length === 0 ? (
              <tr>
                <td colSpan={mode === "ca" ? 4 : 3} style={{ color: "var(--stone)" }}>No balances recorded yet.</td>
              </tr>
            ) : (
              sections.flatMap((sec) => [
                <tr className="group" key={`${sec.key}-h`}>
                  <td colSpan={mode === "ca" ? 2 : 1}>{mode === "ca" ? sec.ca_title : sec.founder_title}</td>
                  <td className="num"><Money value={paise(sec.total_inr)} /></td>
                  <td />
                </tr>,
                ...sec.lines.map((line) => (
                  <tr key={`${sec.key}-${line.code}`}>
                    {mode === "ca" ? <td className="num">{line.code}</td> : null}
                    <td>
                      <div>{line.name}</div>
                      {explainedCode === line.code ? (
                        <div style={{ marginTop: 4, color: "var(--stone)", fontSize: 13 }}>{line.plain_explanation}</div>
                      ) : null}
                    </td>
                    <td className="num"><Money value={paise(line.amount_inr)} /></td>
                    <td style={{ textAlign: "right" }}>
                      <button className="btn-quiet" style={{ height: 26, fontSize: 12, padding: "0 8px" }} type="button" onClick={() => onToggleExplain(line.code)}>
                        {explainedCode === line.code ? "Hide" : "Explain"}
                      </button>
                    </td>
                  </tr>
                )),
              ])
            )}
            <tr className="group">
              <td colSpan={mode === "ca" ? 2 : 1}>{totalLabel}</td>
              <td className="num">₹<Money value={paise(totalINR)} /></td>
              <td />
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  );
}
