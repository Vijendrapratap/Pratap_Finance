"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { DeskGate, Mark, Money, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { api } from "@/lib/api";
import { useDesk } from "@/lib/desk";
import { paise } from "@/lib/money";
import { useSession } from "@/lib/session";
import { specimen } from "@/lib/specimen";
import type { Citation, DraftAction, HabitInsight } from "@/lib/types";

type ChatTurn = {
  role: "user" | "assistant";
  text: string;
  citations?: Citation[];
};

const starterPrompts = [
  "What is our net profit, cash runway, and GST payable right now?",
  "What financial habits or compliance risks need my attention?",
  "How much TDS do we owe and when is it due?",
  "Create invoice for Acme for $5000",
];

export default function CopilotPage() {
  return (
    <DeskGate>
      <CopilotBody />
    </DeskGate>
  );
}

function CopilotBody() {
  const { refresh } = useDesk();
  const { session } = useSession();
  const [drafts, setDrafts] = useState<DraftAction[]>([]);
  const [insights, setInsights] = useState<HabitInsight[]>([]);
  const [chat, setChat] = useState<ChatTurn[]>([]);
  const [convId, setConvId] = useState("");
  const [prompt, setPrompt] = useState("");
  const [busyAsk, setBusyAsk] = useState(false);
  const [busyScan, setBusyScan] = useState(false);
  const [err, setErr] = useState("");

  const allowPost = session ? can(session.role, "post") && !session.specimen : false;

  async function load() {
    if (!session) return;
    if (session.specimen) {
      setDrafts(specimen.drafts);
      setInsights(specimen.insights);
      return;
    }
    try {
      const [d, ins] = await Promise.all([api.drafts(session, "PENDING_APPROVAL"), api.insights(session)]);
      setDrafts(d);
      setInsights(ins);
      setErr("");
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not load Copilot workspace.");
    }
  }

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [session]);

  async function ask(text: string) {
    const q = text.trim();
    if (!q || !session) return;
    setChat((c) => [...c, { role: "user", text: q }]);
    setPrompt("");

    if (session.specimen) {
      setChat((c) => [
        ...c,
        {
          role: "assistant",
          text: `${specimen.statements.founder_plain_summary} ${specimen.gstr3b.founder_explanation} Top habit alert: ${specimen.insights[0].title}.`,
          citations: [
            { label: "Balance Sheet & P&L", href: "/reports" },
            { label: "GST Workbench", href: "/gst" },
          ],
        },
      ]);
      return;
    }

    setBusyAsk(true);
    try {
      const reply = await api.copilot(session, q, convId || undefined);
      setConvId(reply.conversation_id);
      setChat((c) => [...c, { role: "assistant", text: reply.answer, citations: reply.citations }]);
      if (reply.draft_action) {
        await load();
      }
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Copilot could not answer.");
    } finally {
      setBusyAsk(false);
    }
  }

  async function review(draft: DraftAction, decision: "APPROVE" | "REJECT") {
    if (!session || session.specimen) return;
    try {
      await api.reviewDraft(session, draft.id, decision);
      await load();
      refresh();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not process approval.");
    }
  }

  async function runHabitScan() {
    if (!session || session.specimen) return;
    setBusyScan(true);
    try {
      const next = await api.scanInsights(session);
      setInsights(next);
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Habit scan failed.");
    } finally {
      setBusyScan(false);
    }
  }

  return (
    <>
      <PageHead
        kicker="Agentic Financial OS"
        title="Copilot, Approval Inbox & Habit Coach"
        lede="Ask questions about your company in plain English, stage actions as safe drafts with debit/credit previews, and fix compliance or cash-habit leaks early."
        actions={
          !session?.specimen ? (
            <button className="btn-quiet" type="button" disabled={busyScan} onClick={runHabitScan}>
              {busyScan ? "Scanning…" : "Run habit & compliance scan"}
            </button>
          ) : null
        }
      />

      {err ? <p className="err" style={{ marginTop: 14 }}>{err}</p> : null}

      <div className="sheet" style={{ padding: 20 }}>
        <p className="kicker">Ask Your Books & Command Copilot</p>
        <div className="row-actions" style={{ marginTop: 10 }}>
          {starterPrompts.map((s) => (
            <button key={s} className="btn-quiet" style={{ height: 30, fontSize: 12 }} type="button" onClick={() => ask(s)}>
              {s}
            </button>
          ))}
        </div>

        <div className="stack" style={{ marginTop: 16 }}>
          {chat.map((turn, idx) => (
            <div
              key={idx}
              style={{
                padding: 12,
                borderRadius: 8,
                background: turn.role === "user" ? "var(--bone)" : "var(--canvas)",
                border: "1px solid var(--hairline)",
              }}
            >
              <div style={{ fontSize: 11, textTransform: "uppercase", letterSpacing: "0.08em", color: "var(--stone)", marginBottom: 4 }}>
                {turn.role === "user" ? "You" : "FinOS Copilot"}
              </div>
              <div style={{ whiteSpace: "pre-wrap" }}>{turn.text}</div>
              {turn.citations && turn.citations.length > 0 ? (
                <div className="row-actions" style={{ marginTop: 8 }}>
                  {turn.citations.map((c) => (
                    <Link key={c.href} href={c.href} style={{ fontSize: 12, textDecoration: "underline", color: "var(--stone)" }}>
                      {c.label}
                    </Link>
                  ))}
                </div>
              ) : null}
            </div>
          ))}
        </div>

        <form
          style={{ display: "flex", gap: 8, marginTop: 14 }}
          onSubmit={(e) => {
            e.preventDefault();
            ask(prompt);
          }}
        >
          <input
            className="field"
            placeholder="Ask about profit, GST, TDS, runway — or say 'Create invoice for Acme for $5000'"
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
          />
          <button className="btn" type="submit" disabled={busyAsk || !prompt.trim()}>
            {busyAsk ? "Thinking…" : "Ask"}
          </button>
        </form>
      </div>

      <p className="kicker" style={{ marginTop: 32 }}>Approval Inbox (AI Proposals Never Auto-Post)</p>
      {drafts.length === 0 ? (
        <p className="lede">No agent drafts waiting for approval.</p>
      ) : (
        <div className="stack" style={{ marginTop: 12 }}>
          {drafts.map((d) => (
            <div key={d.id} className="sheet" style={{ marginTop: 0, padding: 18 }}>
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 12 }}>
                <div>
                  <Mark tone={d.confidence === "HIGH" ? "ok" : "wait"}>{d.confidence} CONFIDENCE</Mark>{" "}
                  <span style={{ marginLeft: 8, fontSize: 12, color: "var(--stone)" }}>{d.agent_name}</span>
                  <h2 style={{ margin: "6px 0 0", fontSize: 18 }}>{d.title}</h2>
                  <p style={{ margin: "4px 0 0", color: "var(--stone)", fontSize: 14 }}>{d.rationale}</p>
                </div>
                {allowPost ? (
                  <div className="row-actions">
                    <button className="btn-quiet" type="button" onClick={() => review(d, "REJECT")}>Reject</button>
                    <button className="btn" type="button" onClick={() => review(d, "APPROVE")}>Approve & Post</button>
                  </div>
                ) : null}
              </div>

              {d.debit_credit_preview && d.debit_credit_preview.length > 0 ? (
                <ul className="ruled" style={{ marginTop: 14 }}>
                  {d.debit_credit_preview.map((p, i) => (
                    <li key={i}>
                      <span><strong>{p.side}</strong> · {p.account}</span>
                      <b className="num">₹{p.amount_inr}</b>
                    </li>
                  ))}
                </ul>
              ) : null}

              {d.validation_errors && d.validation_errors.length > 0 ? (
                <div style={{ marginTop: 10, color: "var(--wait)", fontSize: 13 }}>
                  Checks: {d.validation_errors.join(" · ")}
                </div>
              ) : null}
            </div>
          ))}
        </div>
      )}

      <section className="look">
        <p className="kicker">Financial Habit & Compliance Coach</p>
        <ul>
          {insights.length === 0 ? (
            <li><p><span>No habit or compliance leaks detected right now.</span></p></li>
          ) : (
            insights.map((ins) => (
              <li key={ins.id}>
                <div style={{ padding: "14px 16px", background: "var(--paper)", border: "1px solid var(--hairline)", borderRadius: 10 }}>
                  <div style={{ display: "flex", justifyContent: "space-between", gap: 12 }}>
                    <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
                      <i className={`pip ${ins.severity === "CRITICAL" ? "late" : ins.severity === "WARN" ? "wait" : "ok"}`} />
                      <strong>{ins.title}</strong>
                    </div>
                    {paise(ins.potential_impact_inr) > 0 ? (
                      <span className="num" style={{ color: "var(--stone)", fontSize: 13 }}>
                        Impact: ₹<Money value={paise(ins.potential_impact_inr)} />
                      </span>
                    ) : null}
                  </div>
                  <p style={{ margin: "6px 0 0", color: "var(--stone)", fontSize: 14 }}>{ins.rationale}</p>
                  <p style={{ margin: "4px 0 0", fontSize: 13 }}><strong>Next action:</strong> {ins.recommended_action}</p>
                </div>
              </li>
            ))
          )}
        </ul>
      </section>
    </>
  );
}
