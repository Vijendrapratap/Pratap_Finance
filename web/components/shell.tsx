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
  label: string;
  hint: string;
  perm: "read" | "tally" | "audit";
};

const topLinks: NavItem[] = [
  { href: "/position", label: "Home", hint: "Cash, bank & safe to spend", perm: "read" },
  { href: "/copilot", label: "AI Copilot", hint: "Ask books & approve drafts", perm: "read" },
];

const navCategories: { id: string; title: string; items: NavItem[] }[] = [
  {
    id: "invoices",
    title: "Invoices",
    items: [
      { href: "/sales", label: "Send Invoices", hint: "GST & USD Export invoices", perm: "read" },
      { href: "/parties", label: "Clients & Vendors", hint: "GSTIN check & contacts", perm: "read" },
      { href: "/dues", label: "Pending Dues", hint: "Unpaid invoices & reminders", perm: "read" },
    ],
  },
  {
    id: "expenses",
    title: "Expenses",
    items: [
      { href: "/purchases", label: "Bills & Expenses", hint: "Vendor bills, PDFs & TDS", perm: "read" },
      { href: "/banking", label: "Bank & Payouts", hint: "Match bank, Skydo & Wise", perm: "read" },
      { href: "/payroll", label: "Salaries & TDS", hint: "Monthly salaries & 192/194J", perm: "read" },
      { href: "/assets", label: "Laptops & Gear", hint: "Hardware & depreciation", perm: "read" },
    ],
  },
  {
    id: "gst",
    title: "GST & Compliance",
    items: [
      { href: "/gst", label: "File GST", hint: "GSTR-1, 2B, 3B & due dates", perm: "read" },
      { href: "/vault", label: "Saved Bills & Docs", hint: "PDFs, FIRC & LUT docs", perm: "read" },
      { href: "/tools", label: "GST Tools & Calculators", hint: "GSTIN check, due dates & reminders", perm: "read" },
    ],
  },
  {
    id: "reports",
    title: "Reports & Setup",
    items: [
      { href: "/reports", label: "Profit & Balance Sheet", hint: "Balance sheet, P&L & cash", perm: "read" },
      { href: "/books", label: "Ledgers", hint: "Account balances", perm: "read" },
      { href: "/activity", label: "Activity Log", hint: "Who changed what", perm: "read" },
      { href: "/settings", label: "Company Setup", hint: "GSTIN, LUT, UPI & SAC codes", perm: "read" },
      { href: "/import", label: "Import from Tally", hint: "Read Tally XML/JSON", perm: "tally" },
      { href: "/audit", label: "Audit Chain", hint: "SHA-256 verification", perm: "audit" },
    ],
  },
];

export function Shell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const router = useRouter();
  const { session, signOut } = useSession();
  const { parties } = useDesk();
  const [open, setOpen] = useState(false);
  const [askOpen, setAskOpen] = useState(false);
  const [theme, setTheme] = useState<"paper" | "carbon">("paper");
  const [openCats, setOpenCats] = useState<Record<string, boolean>>({});

  useEffect(() => {
    const activeCat = navCategories.find((c) =>
      c.items.some((item) => pathname === item.href || pathname.startsWith(`${item.href}/`)),
    );
    if (activeCat) {
      setOpenCats((prev) => (prev[activeCat.id] ? prev : { ...prev, [activeCat.id]: true }));
    }
  }, [pathname]);

  function toggleCategory(id: string) {
    setOpenCats((prev) => ({ ...prev, [id]: !prev[id] }));
  }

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
          {topLinks
            .filter((item) => can(session.role, item.perm))
            .map((item) => (
              <Link
                key={item.href}
                href={item.href}
                data-active={pathname === item.href || pathname.startsWith(`${item.href}/`)}
              >
                {item.label}
              </Link>
            ))}

          {navCategories.map((cat) => {
            const visible = cat.items.filter((item) => can(session.role, item.perm));
            if (visible.length === 0) return null;
            const isOpen = Boolean(openCats[cat.id]);
            return (
              <div key={cat.id}>
                <button
                  type="button"
                  className="nav-cat"
                  data-open={isOpen}
                  aria-expanded={isOpen}
                  onClick={() => toggleCategory(cat.id)}
                >
                  <span>{cat.title}</span>
                  <span className="nav-cat-chevron" aria-hidden="true">›</span>
                </button>
                {isOpen ? (
                  <div className="nav-sub">
                    {visible.map((item) => (
                      <Link
                        key={item.href}
                        href={item.href}
                        data-active={pathname === item.href || pathname.startsWith(`${item.href}/`)}
                      >
                        {item.label}
                      </Link>
                    ))}
                  </div>
                ) : null}
              </div>
            );
          })}
        </nav>
        <div className="rail-foot">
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
      {open ? <Command onClose={() => setOpen(false)} parties={parties} canPost={can(session.role, "post")} /> : null}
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
}: {
  onClose: () => void;
  parties: { id: string; legal_name: string; display_name: string }[];
  canPost: boolean;
}) {
  const router = useRouter();
  const [query, setQuery] = useState("");
  const [cursor, setCursor] = useState(0);

  const items = useMemo(() => {
    const places = [
      ...topLinks.map((it) => ({
        href: it.href,
        label: it.label,
        hint: it.hint,
      })),
      ...navCategories.flatMap((c) =>
        c.items.map((it) => ({
          href: it.href,
          label: it.label,
          hint: `${c.title} · ${it.hint}`,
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
  }, [canPost, parties, query]);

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
