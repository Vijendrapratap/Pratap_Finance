"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useEffect, useMemo, useState } from "react";
import { Dialog, Mark } from "@/components/ui";
import { can, roleLabel } from "@/lib/access";
import { api } from "@/lib/api";
import { useDesk } from "@/lib/desk";
import { useSession } from "@/lib/session";
import { specimen, specimenCompany } from "@/lib/specimen";
import { partyName } from "@/lib/text";
import type { Citation, DraftAction } from "@/lib/types";

type NavItem = {
  href: string;
  founderLabel: string;
  caLabel: string;
  hint: string;
  perm: "read" | "tally" | "audit";
};

const navGroups: { title: string; items: NavItem[] }[] = [
  {
    title: "Overview",
    items: [
      { href: "/position", founderLabel: "Home", caLabel: "Position", hint: "Cash & safe to spend", perm: "read" },
      { href: "/copilot", founderLabel: "AI Copilot & Approvals", caLabel: "Copilot & Inbox", hint: "Ask books & approve drafts", perm: "read" },
    ],
  },
  {
    title: "Money In & Out",
    items: [
      { href: "/sales", founderLabel: "Send Invoices", caLabel: "Sales & Invoices", hint: "GST & USD Export invoices", perm: "read" },
      { href: "/purchases", founderLabel: "Bills & Expenses", caLabel: "Bills & RCM", hint: "Vendor bills, PDFs & TDS", perm: "read" },
      { href: "/banking", founderLabel: "Bank & Payouts", caLabel: "Banking & Recon", hint: "Match bank, Skydo & Wise", perm: "read" },
      { href: "/parties", founderLabel: "Clients & Vendors", caLabel: "Parties", hint: "People you deal with", perm: "read" },
      { href: "/dues", founderLabel: "Pending Dues", caLabel: "AR / AP Ageing", hint: "Who is late & MSME 45d", perm: "read" },
    ],
  },
  {
    title: "Team, Taxes & Docs",
    items: [
      { href: "/payroll", founderLabel: "Salaries & TDS", caLabel: "Payroll & TDS", hint: "Monthly salaries & 192/194J", perm: "read" },
      { href: "/gst", founderLabel: "File GST", caLabel: "GSTR-1 / 2B / 3B", hint: "GST reconciliation & filing", perm: "read" },
      { href: "/vault", founderLabel: "Saved Bills & Docs", caLabel: "Document Vault", hint: "All PDFs, FIRC & LUT docs", perm: "read" },
      { href: "/assets", founderLabel: "Laptops & Gear", caLabel: "Fixed Assets", hint: "Hardware & depreciation", perm: "read" },
    ],
  },
  {
    title: "Reports & Setup",
    items: [
      { href: "/reports", founderLabel: "Profit & Balance Sheet", caLabel: "Schedule III Statements", hint: "Balance sheet, P&L & cash", perm: "read" },
      { href: "/books", founderLabel: "Ledgers", caLabel: "Trial Balance", hint: "Account balances", perm: "read" },
      { href: "/activity", founderLabel: "Activity Log", caLabel: "MCA Edit Log", hint: "Who changed what", perm: "read" },
      { href: "/settings", founderLabel: "Company Setup & Guide", caLabel: "Profile & HSN/SAC", hint: "GSTIN, LUT, UPI & rules", perm: "read" },
      { href: "/tools", founderLabel: "GST Calculators & Tools", caLabel: "Compliance Utilities", hint: "GSTIN check, due dates & reminders", perm: "read" },
      { href: "/import", founderLabel: "Import from Tally", caLabel: "From Tally", hint: "Read Tally XML/JSON", perm: "tally" },
      { href: "/audit", founderLabel: "Audit Proof", caLabel: "Audit Chain", hint: "SHA-256 verification", perm: "audit" },
    ],
  },
];

export function Shell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const router = useRouter();
  const { session, signOut } = useSession();
  const { mode, setMode, parties } = useDesk();
  const [open, setOpen] = useState(false);
  const [askOpen, setAskOpen] = useState(false);
  const [theme, setTheme] = useState<"paper" | "carbon">("paper");

  useEffect(() => {
    setTheme(document.documentElement.dataset.theme === "dark" ? "carbon" : "paper");
  }, []);

  useEffect(() => {
    function onKey(event: KeyboardEvent) {
      const target = event.target as HTMLElement | null;
      const typing = Boolean(target?.closest("input, textarea, select"));
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setOpen(true);
      } else if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "j") {
        event.preventDefault();
        setAskOpen((prev) => !prev);
      } else if (!typing && event.key.toLowerCase() === "n" && session && can(session.role, "post")) {
        event.preventDefault();
        router.push("/entry");
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [router, session]);

  function toggleTheme() {
    const next = theme === "paper" ? "carbon" : "paper";
    setTheme(next);
    if (next === "carbon") {
      document.documentElement.dataset.theme = "dark";
      localStorage.setItem("finos.theme", "dark");
    } else {
      delete document.documentElement.dataset.theme;
      localStorage.setItem("finos.theme", "paper");
    }
  }

  if (!session) return null;

  return (
    <div className="desk">
      <aside className="rail">
        <Link href="/position" className="wordmark">
          Fin<span>OS</span>
        </Link>
        <button className="search" type="button" onClick={() => setOpen(true)}>
          <span>Search or jump</span>
          <kbd>Ctrl K</kbd>
        </button>
        <nav aria-label="Main navigation">
          {navGroups.map((group) => {
            const visible = group.items.filter((item) => can(session.role, item.perm));
            if (visible.length === 0) return null;
            return (
              <div key={group.title}>
                <div className="nav-group">{group.title}</div>
                {visible.map((item) => (
                  <Link
                    key={item.href}
                    href={item.href}
                    data-active={pathname === item.href || pathname.startsWith(`${item.href}/`)}
                  >
                    {mode === "ca" ? item.caLabel : item.founderLabel}
                  </Link>
                ))}
              </div>
            );
          })}
        </nav>
        <div className="rail-foot">
          <div className="bind" role="group" aria-label="Reading">
            <button type="button" data-on={mode === "founder"} onClick={() => setMode("founder")}>
              Founder
            </button>
            <button type="button" data-on={mode === "ca"} onClick={() => setMode("ca")}>
              CA
            </button>
          </div>
          <div className="who">
            <strong>{session.specimen ? specimenCompany : session.email}</strong>
            {roleLabel(session.role)}
            {session.specimen ? "" : ` · ${session.tenantId.slice(0, 8)}`}
          </div>
          <div className="row-actions">
            <button className="btn-quiet" type="button" onClick={toggleTheme}>
              {theme === "paper" ? "Carbon" : "Paper"}
            </button>
            <button className="btn-quiet" type="button" onClick={signOut}>
              Sign out
            </button>
          </div>
        </div>
      </aside>
      <main className="main">
        {session.specimen ? (
          <div className="banner">
            <span>
              Specimen desk · {specimenCompany}. Explore & try adding items freely — create a company workspace on Sign In to save to PostgreSQL.
            </span>
          </div>
        ) : null}
        {children}
      </main>

      <button className="ask-fab" type="button" onClick={() => setAskOpen(true)}>
        <span>Ask FinOS</span>
        <kbd style={{ fontSize: 11, opacity: 0.75 }}>Ctrl J</kbd>
      </button>

      {askOpen ? <AgentDrawer onClose={() => setAskOpen(false)} /> : null}
      {open ? <Command onClose={() => setOpen(false)} parties={parties} canPost={can(session.role, "post")} mode={mode} /> : null}
    </div>
  );
}

type DrawerTurn = {
  role: "user" | "assistant";
  text: string;
  citations?: Citation[];
  draft?: DraftAction;
};

function AgentDrawer({ onClose }: { onClose: () => void }) {
  const { session } = useSession();
  const { refresh } = useDesk();
  const [turns, setTurns] = useState<DrawerTurn[]>([
    {
      role: "assistant",
      text: "Ask me anything about your cash, USD invoices, GST payable, or what action to take next—or tell me to draft an invoice.",
      citations: [
        { label: "Open full Copilot & Approvals", href: "/copilot" },
        { label: "Send an Invoice", href: "/sales" },
      ],
    },
  ]);
  const [input, setInput] = useState("");
  const [convId, setConvId] = useState("");
  const [busy, setBusy] = useState(false);

  async function send(text: string) {
    const q = text.trim();
    if (!q || !session) return;
    setTurns((prev) => [...prev, { role: "user", text: q }]);
    setInput("");

    if (session.specimen) {
      const lower = q.toLowerCase();
      let reply = `${specimen.statements.founder_plain_summary} ${specimen.gstr3b.founder_explanation}`;
      if (lower.includes("usd") || lower.includes("fx") || lower.includes("exchange")) {
        reply =
          "Export invoices in USD use the invoice-date reference rate under LUT (0% IGST). When the money later lands in Skydo/Wise/HDFC at a different USD/INR rate, FinOS automatically books the difference to Realized Forex Gain or Loss (AS 11) during payment settlement.";
      } else if (lower.includes("habit") || lower.includes("action")) {
        reply = `Top priority: ${specimen.insights[0].title}. ${specimen.insights[0].recommended_action}`;
      }
      setTurns((prev) => [
        ...prev,
        {
          role: "assistant",
          text: reply,
          citations: [
            { label: "Send Invoices", href: "/sales" },
            { label: "Profit & Balance Sheet", href: "/reports" },
          ],
        },
      ]);
      return;
    }

    setBusy(true);
    try {
      const res = await api.copilot(session, q, convId || undefined);
      setConvId(res.conversation_id);
      setTurns((prev) => [
        ...prev,
        { role: "assistant", text: res.answer, citations: res.citations, draft: res.draft_action },
      ]);
    } catch (e) {
      setTurns((prev) => [
        ...prev,
        { role: "assistant", text: e instanceof Error ? e.message : "Could not reach FinOS Copilot." },
      ]);
    } finally {
      setBusy(false);
    }
  }

  async function approveDraft(draftId: string) {
    if (!session || session.specimen) return;
    try {
      await api.reviewDraft(session, draftId, "APPROVE");
      setTurns((prev) => [
        ...prev,
        { role: "assistant", text: "Approved and posted cleanly to the ledger." },
      ]);
      refresh();
    } catch (e) {
      setTurns((prev) => [
        ...prev,
        { role: "assistant", text: e instanceof Error ? e.message : "Approval failed." },
      ]);
    }
  }

  return (
    <div className="ask-drawer-backdrop" onClick={(e) => e.target === e.currentTarget && onClose()}>
      <aside className="ask-drawer" aria-label="FinOS Conversational Agent">
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
          <div>
            <p className="kicker">Conversational Agent</p>
            <strong style={{ fontSize: 18 }}>Ask FinOS</strong>
          </div>
          <button className="btn-quiet" type="button" onClick={onClose}>Close</button>
        </div>

        <div className="row-actions">
          {["How much GST do we owe?", "Explain USD exchange rate handling", "Create invoice for Acme for $3000"].map((s) => (
            <button key={s} className="btn-quiet" style={{ height: 28, fontSize: 12 }} type="button" onClick={() => send(s)}>
              {s}
            </button>
          ))}
        </div>

        <div className="stack" style={{ flex: 1, overflowY: "auto", paddingRight: 4 }}>
          {turns.map((t, i) => (
            <div
              key={i}
              style={{
                padding: 12,
                borderRadius: 8,
                background: t.role === "user" ? "var(--bone)" : "var(--canvas)",
                border: "1px solid var(--hairline)",
                fontSize: 14,
              }}
            >
              <div style={{ fontSize: 10, textTransform: "uppercase", letterSpacing: "0.08em", color: "var(--stone)", marginBottom: 4 }}>
                {t.role === "user" ? "You" : "FinOS Agent"}
              </div>
              <div style={{ whiteSpace: "pre-wrap" }}>{t.text}</div>
              {t.draft ? (
                <div style={{ marginTop: 10, paddingTop: 8, borderTop: "1px solid var(--hairline)" }}>
                  <Mark tone="wait">{t.draft.status}</Mark> <strong style={{ fontSize: 13 }}>{t.draft.title}</strong>
                  {!session?.specimen ? (
                    <div className="row-actions" style={{ marginTop: 8 }}>
                      <button className="btn" style={{ height: 30, fontSize: 12 }} type="button" onClick={() => approveDraft(t.draft!.id)}>
                        Approve & Post
                      </button>
                    </div>
                  ) : null}
                </div>
              ) : null}
              {t.citations && t.citations.length > 0 ? (
                <div className="row-actions" style={{ marginTop: 8 }}>
                  {t.citations.map((c) => (
                    <Link key={c.href} href={c.href} onClick={onClose} style={{ fontSize: 12, textDecoration: "underline", color: "var(--stone)" }}>
                      {c.label}
                    </Link>
                  ))}
                </div>
              ) : null}
            </div>
          ))}
        </div>

        <form
          style={{ display: "flex", gap: 8 }}
          onSubmit={(e) => {
            e.preventDefault();
            send(input);
          }}
        >
          <input
            autoFocus
            className="field"
            placeholder="Ask a question or give a command…"
            value={input}
            onChange={(e) => setInput(e.target.value)}
          />
          <button className="btn" type="submit" disabled={busy || !input.trim()}>
            {busy ? "…" : "Send"}
          </button>
        </form>
      </aside>
    </div>
  );
}

function Command({
  onClose,
  parties,
  canPost,
  mode,
}: {
  onClose: () => void;
  parties: { id: string; legal_name: string; display_name: string }[];
  canPost: boolean;
  mode: "founder" | "ca";
}) {
  const router = useRouter();
  const [query, setQuery] = useState("");
  const [cursor, setCursor] = useState(0);

  const items = useMemo(() => {
    const places = [
      ...navGroups.flatMap((g) =>
        g.items.map((it) => ({
          href: it.href,
          label: mode === "ca" ? it.caLabel : it.founderLabel,
          hint: it.hint,
        })),
      ),
      ...(canPost ? [{ href: "/entry", label: "Record journal entry", hint: "Manual debit/credit voucher" }] : []),
      ...parties.map((party) => ({
        href: `/parties/${party.id}`,
        label: partyName(party),
        hint: "Party ledger",
      })),
    ];
    const q = query.trim().toLowerCase();
    const matched = q ? places.filter((item) => `${item.label} ${item.hint}`.toLowerCase().includes(q)) : places;
    return matched.slice(0, 12);
  }, [canPost, mode, parties, query]);

  useEffect(() => {
    setCursor(0);
  }, [query]);

  function go(index: number) {
    const item = items[index];
    if (!item) return;
    router.push(item.href);
    onClose();
  }

  return (
    <Dialog className="command" label="Search the books" onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault();
          go(cursor);
        }}
      >
        <input
          autoFocus
          placeholder="Jump to a page or a party"
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === "Escape") onClose();
            if (event.key === "ArrowDown") {
              event.preventDefault();
              setCursor((current) => Math.min(items.length - 1, current + 1));
            }
            if (event.key === "ArrowUp") {
              event.preventDefault();
              setCursor((current) => Math.max(0, current - 1));
            }
          }}
        />
        <ul>
          {items.slice(0, 12).map((item, index) => (
            <li key={item.href + item.label}>
              <button type="button" data-on={index === cursor} onMouseEnter={() => setCursor(index)} onClick={() => go(index)}>
                <span>{item.label}</span>
                <span style={{ color: "var(--stone)" }}>{item.hint}</span>
              </button>
            </li>
          ))}
        </ul>
        <footer>
          <span>↵ open</span>
          <span>↑↓ move</span>
          <span>esc close</span>
          <span>Ctrl J ask AI</span>
        </footer>
      </form>
    </Dialog>
  );
}
