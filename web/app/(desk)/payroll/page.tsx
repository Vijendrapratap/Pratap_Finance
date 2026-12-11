"use client";

import { useEffect, useState } from "react";
import { DeskGate, Dialog, Mark, Money, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { api } from "@/lib/api";
import { useDesk } from "@/lib/desk";
import { paise } from "@/lib/money";
import { useSession } from "@/lib/session";
import { specimen } from "@/lib/specimen";
import type { Employee, PayrollRun, TDSSectionSummary } from "@/lib/types";

export default function PayrollPage() {
  return (
    <DeskGate>
      <PayrollBody />
    </DeskGate>
  );
}

function PayrollBody() {
  const { fy, refresh } = useDesk();
  const { session } = useSession();
  const [employees, setEmployees] = useState<Employee[]>([]);
  const [runs, setRuns] = useState<PayrollRun[]>([]);
  const [tds, setTds] = useState<TDSSectionSummary[]>([]);
  const [addingEmp, setAddingEmp] = useState(false);
  const [payMonth, setPayMonth] = useState("2026-12");
  const [busyRun, setBusyRun] = useState(false);
  const [err, setErr] = useState("");

  const allowPost = session ? can(session.role, "post") : false;

  async function load() {
    if (!session) return;
    if (session.specimen) {
      setEmployees([...specimen.employees]);
      setRuns([...specimen.payrollRuns]);
      setTds([...specimen.tdsSummary]);
      return;
    }
    try {
      const [e, r, t] = await Promise.all([api.employees(session), api.payrollRuns(session), api.tdsSummary(session, fy)]);
      setEmployees(e);
      setRuns(r);
      setTds(t);
      setErr("");
    } catch (ex) {
      setErr(ex instanceof Error ? ex.message : "Could not load payroll.");
    }
  }

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [session, fy]);

  async function handleRunPayroll() {
    if (!session || session.specimen) return;
    setBusyRun(true);
    setErr("");
    try {
      await api.runPayroll(session, payMonth, true);
      await load();
      refresh();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Payroll run failed.");
    } finally {
      setBusyRun(false);
    }
  }

  return (
    <>
      <PageHead
        kicker={`Payroll & Statutory TDS · ${fy}`}
        title="Team Salaries, EPF & TDS"
        lede="Computes Basic/HRA/Special Allowance, EPF, Professional Tax, and FY 2026-27 Sec 192 New Regime TDS, posts the journal voucher, and tracks all TDS due by the 7th."
        actions={
          allowPost ? (
            <div className="row-actions">
              <button className="btn-quiet" type="button" onClick={() => setAddingEmp(true)}>Add employee</button>
              <input className="field num" style={{ width: 120 }} value={payMonth} onChange={(e) => setPayMonth(e.target.value)} placeholder="YYYY-MM" />
              <button className="btn" type="button" disabled={busyRun} onClick={handleRunPayroll}>
                {busyRun ? "Running…" : "Run & post payroll"}
              </button>
            </div>
          ) : null
        }
      />

      {err ? <p className="err" style={{ marginTop: 14 }}>{err}</p> : null}

      <p className="kicker" style={{ marginTop: 28 }}>Monthly Payroll Runs</p>
      <div className="sheet" style={{ marginTop: 10 }}>
        <table className="khata">
          <thead>
            <tr>
              <th>Month</th>
              <th className="num">Gross (₹)</th>
              <th className="num">EPF + PT (₹)</th>
              <th className="num">TDS 192 (₹)</th>
              <th className="num">Net Payout (₹)</th>
              <th>Status</th>
            </tr>
          </thead>
          <tbody>
            {runs.length === 0 ? (
              <tr><td colSpan={6} style={{ color: "var(--stone)" }}>No payroll runs yet. Add an employee and run your first month.</td></tr>
            ) : (
              runs.map((r) => (
                <tr key={r.id}>
                  <td className="num"><strong>{r.pay_month}</strong></td>
                  <td className="num"><Money value={paise(r.total_gross_inr)} /></td>
                  <td className="num"><Money value={paise(r.total_pf_inr) + paise(r.total_pt_inr)} /></td>
                  <td className="num"><Money value={paise(r.total_tds_inr)} /></td>
                  <td className="num"><strong><Money value={paise(r.total_net_inr)} /></strong></td>
                  <td><Mark tone={r.status === "POSTED" ? "ok" : "wait"}>{r.status}</Mark></td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      <p className="kicker" style={{ marginTop: 32 }}>Team Directory</p>
      <div className="sheet" style={{ marginTop: 10 }}>
        <table className="khata">
          <thead>
            <tr>
              <th>Code</th>
              <th>Name</th>
              <th>Role</th>
              <th>Regime / PF</th>
              <th className="num">Annual CTC (₹)</th>
            </tr>
          </thead>
          <tbody>
            {employees.map((e) => (
              <tr key={e.id}>
                <td className="num">{e.emp_code}</td>
                <td><strong>{e.full_name}</strong><div style={{ color: "var(--stone)", fontSize: 12 }}>{e.email}</div></td>
                <td>{e.designation}</td>
                <td>{e.tax_regime} {e.pf_enabled ? "· EPF" : ""}</td>
                <td className="num"><Money value={paise(e.annual_ctc_inr)} /></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <p className="kicker" style={{ marginTop: 32 }}>TDS Payable Summary (Deposit via ITNS 281 by 7th of Next Month)</p>
      <div className="sheet" style={{ marginTop: 10 }}>
        <table className="khata">
          <thead>
            <tr>
              <th>Section</th>
              <th>Ledger Account</th>
              <th className="num">Payable (₹)</th>
            </tr>
          </thead>
          <tbody>
            {tds.map((t) => (
              <tr key={t.code}>
                <td><strong>{t.section || t.code}</strong></td>
                <td>{t.name}</td>
                <td className="num"><Money value={paise(t.payable_inr)} /></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {addingEmp ? (
        <AddEmployeeDialog
          onClose={() => setAddingEmp(false)}
          onDone={async () => {
            setAddingEmp(false);
            await load();
          }}
        />
      ) : null}
    </>
  );
}

function AddEmployeeDialog({ onClose, onDone }: { onClose: () => void; onDone: () => Promise<void> }) {
  const { session } = useSession();
  const [code, setCode] = useState("EMP001");
  const [name, setName] = useState("");
  const [designation, setDesignation] = useState("Software Engineer");
  const [email, setEmail] = useState("");
  const [ctc, setCtc] = useState("1800000");
  const [pf, setPf] = useState(true);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!session) return;
    if (session.specimen) {
      specimen.employees.push({
        id: `emp-${crypto.randomUUID().slice(0, 8)}`,
        emp_code: code,
        full_name: name,
        designation,
        email,
        pf_enabled: pf,
        pt_state: "27",
        tax_regime: "NEW",
        annual_ctc_inr: ctc,
        bank_account_no: "",
        bank_ifsc: "",
      });
      await onDone();
      return;
    }
    setBusy(true);
    setErr("");
    try {
      await api.createEmployee(session, {
        emp_code: code,
        full_name: name,
        designation,
        email,
        annual_ctc_inr: ctc,
        pf_enabled: pf,
      });
      await onDone();
    } catch (error) {
      setErr(error instanceof Error ? error.message : "Could not add employee");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog label="Add employee" onClose={onClose}>
      <form className="dialog-body" onSubmit={submit}>
        <h2>Add Team Member</h2>
        <div className="grid-2">
          <label className="lbl">
            Employee Code
            <input className="field num" value={code} onChange={(e) => setCode(e.target.value)} required />
          </label>
          <label className="lbl">
            Full Name
            <input className="field" value={name} onChange={(e) => setName(e.target.value)} required />
          </label>
        </div>
        <div className="grid-2">
          <label className="lbl">
            Designation
            <input className="field" value={designation} onChange={(e) => setDesignation(e.target.value)} />
          </label>
          <label className="lbl">
            Annual CTC (₹)
            <input className="field num" value={ctc} onChange={(e) => setCtc(e.target.value)} required />
          </label>
        </div>
        <label className="lbl">
          Work Email
          <input className="field" type="email" value={email} onChange={(e) => setEmail(e.target.value)} />
        </label>
        <label className="check">
          <input type="checkbox" checked={pf} onChange={(e) => setPf(e.target.checked)} />
          Enable statutory EPF (12% capped at ₹1,800/month)
        </label>
        {err ? <p className="err">{err}</p> : null}
        <div className="row-actions" style={{ justifyContent: "flex-end" }}>
          <button className="btn-quiet" type="button" onClick={onClose}>Cancel</button>
          <button className="btn" type="submit" disabled={busy}>{busy ? "Saving…" : "Save employee"}</button>
        </div>
      </form>
    </Dialog>
  );
}
