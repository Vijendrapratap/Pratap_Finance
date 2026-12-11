"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { ApiError } from "@/lib/api";
import { validateGSTIN } from "@/lib/indian-tax";
import { useSession } from "@/lib/session";

const questions = [
  ["01", "Safe to spend", "Cash in the bank, after GST and TDS already on the books are set aside."],
  ["02", "Who is unpaid", "Clients, vendors, and the 45 days an MSME bill is allowed to wait."],
  ["03", "The chain", "Every posting is hashed. A posted voucher is reversed, never quietly edited."],
];

export default function SignInPage() {
  const { ready, session, signIn, register, openSpecimen } = useSession();
  const router = useRouter();
  const [mode, setMode] = useState<"signin" | "register">("signin");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [tenantId, setTenantId] = useState("");
  const [totp, setTotp] = useState("");
  const [askCode, setAskCode] = useState(false);

  const [fullName, setFullName] = useState("");
  const [companyName, setCompanyName] = useState("");
  const [entityType, setEntityType] = useState("PVT_LTD");
  const [stateCode, setStateCode] = useState("27");
  const [gstin, setGstin] = useState("");

  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (ready && session) router.replace("/position");
  }, [ready, session, router]);

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError("");
    try {
      if (mode === "signin") {
        await signIn({ email, password, tenantId, totp });
      } else {
        await register({ email, fullName, password, companyName, entityType, stateCode, gstin });
      }
      router.replace("/position");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "The books could not be opened.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="gate">
      <section className="gate-story">
        <a className="wordmark" href="/sign-in">
          Fin<span>OS</span>
        </a>
        <h1>The books, in plain language.</h1>
        <p className="lede">When you need the ledger, it is the same page with the debits showing.</p>
        <div className="questions">
          {questions.map(([no, title, body]) => (
            <article key={no}>
              <div className="q-no">{no}</div>
              <div>
                <h2>{title}</h2>
                <p>{body}</p>
              </div>
            </article>
          ))}
        </div>
      </section>
      <section className="gate-sheet">
        <form className="gate-form" onSubmit={submit}>
          <div className="bind" role="group" aria-label="Auth mode">
            <button type="button" data-on={mode === "signin"} onClick={() => { setMode("signin"); setError(""); }}>
              Sign in
            </button>
            <button type="button" data-on={mode === "register"} onClick={() => { setMode("register"); setError(""); }}>
              New company
            </button>
          </div>

          <h2>{mode === "signin" ? "Open the company books" : "Create your company workspace"}</h2>
          <p className="lede" style={{ marginTop: 0 }}>
            {mode === "signin"
              ? "Use the company id your CA sent. It chooses which set of books this login opens."
              : "Seeds your Indian Startup Chart of Accounts, SAC services, and bank accounts automatically."}
          </p>

          {mode === "register" ? (
            <>
              <label className="lbl">
                Company legal name
                <input className="field" required value={companyName} onChange={(e) => setCompanyName(e.target.value)} placeholder="Acme AI Pvt Ltd" />
              </label>
              <div className="grid-2">
                <label className="lbl">
                  Entity type
                  <select className="field" value={entityType} onChange={(e) => setEntityType(e.target.value)}>
                    <option value="PVT_LTD">Pvt Ltd</option>
                    <option value="OPC">OPC</option>
                    <option value="LLP">LLP</option>
                    <option value="SOLE_PROP">Sole Prop</option>
                  </select>
                </label>
                <label className="lbl">
                  State code (e.g. 27 MH, 29 KA)
                  <input className="field num" maxLength={2} value={stateCode} onChange={(e) => setStateCode(e.target.value)} required />
                </label>
              </div>
              <div className="grid-2">
                <label className="lbl">
                  Your name
                  <input className="field" required value={fullName} onChange={(e) => setFullName(e.target.value)} placeholder="Founder name" />
                </label>
                <label className="lbl">
                  GSTIN (optional)
                  <input
                    className="field num"
                    maxLength={15}
                    value={gstin}
                    onChange={(e) => {
                      const v = e.target.value.toUpperCase().replace(/\s+/g, "");
                      setGstin(v);
                      const parsed = validateGSTIN(v);
                      if (parsed.valid && parsed.stateCode) {
                        setStateCode(parsed.stateCode);
                      }
                    }}
                    placeholder="27AABCA1234A1Z5"
                  />
                </label>
              </div>
            </>
          ) : null}

          <label className="lbl">
            Work email
            <input className="field" type="email" autoComplete="username" required value={email} onChange={(event) => setEmail(event.target.value)} />
          </label>
          <label className="lbl">
            Password {mode === "register" ? "(8+ characters)" : ""}
            <input className="field" type="password" autoComplete={mode === "signin" ? "current-password" : "new-password"} required value={password} onChange={(event) => setPassword(event.target.value)} />
          </label>

          {mode === "signin" ? (
            <>
              <label className="lbl">
                Company id
                <input className="field num" required spellCheck={false} value={tenantId} onChange={(event) => setTenantId(event.target.value.trim())} placeholder="00000000-0000-0000-0000-000000000000" />
              </label>
              <label className="check">
                <input type="checkbox" checked={askCode} onChange={(event) => setAskCode(event.target.checked)} />
                This account asks for an authenticator code
              </label>
              {askCode ? (
                <label className="lbl">
                  Authenticator code
                  <input className="field num" inputMode="numeric" autoComplete="one-time-code" value={totp} onChange={(event) => setTotp(event.target.value)} />
                </label>
              ) : null}
            </>
          ) : null}

          {error ? <p className="err">{error}</p> : null}
          <button className="btn" type="submit" disabled={busy}>
            {busy ? "Working…" : mode === "signin" ? "Open the books" : "Create workspace & open books"}
          </button>
          <button
            className="btn-quiet"
            type="button"
            onClick={() => {
              openSpecimen();
              router.push("/position");
            }}
          >
            Look at a specimen desk
          </button>
          <div style={{ textAlign: "center", fontSize: 13, color: "var(--stone)" }}>
            <Link href="/tools" style={{ textDecoration: "underline" }}>
              Open GSTIN Validator, Due Dates & Invoice Calculators
            </Link>
          </div>
        </form>
      </section>
    </div>
  );
}
