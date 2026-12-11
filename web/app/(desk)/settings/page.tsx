"use client";

import { useEffect, useState } from "react";
import { DeskGate, Mark, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { api } from "@/lib/api";
import { GST_STATE_NAMES, validateGSTIN } from "@/lib/indian-tax";
import { useSession } from "@/lib/session";
import { specimen } from "@/lib/specimen";
import type { HSNSACCode, PlaybookEntry, TenantProfile } from "@/lib/types";

export default function SettingsPage() {
  return (
    <DeskGate>
      <SettingsBody />
    </DeskGate>
  );
}

function SettingsBody() {
  const { session } = useSession();
  const [profile, setProfile] = useState<TenantProfile | null>(null);
  const [hsnQuery, setHsnQuery] = useState("");
  const [hsnRows, setHsnRows] = useState<HSNSACCode[]>([]);
  const [playbook, setPlaybook] = useState<PlaybookEntry[]>([]);
  const [savedMsg, setSavedMsg] = useState("");
  const [err, setErr] = useState("");

  const allowWrite = session ? can(session.role, "master") : false;
  const gstinCheck = profile?.gstin ? validateGSTIN(profile.gstin) : null;

  useEffect(() => {
    if (!session) return;
    if (session.specimen) {
      setProfile(specimen.tenantProfile);
      setPlaybook(specimen.playbook);
    } else {
      api.tenantProfile(session).then(setProfile).catch((e) => setErr(e.message));
      api.playbook(session, "").then(setPlaybook).catch(() => {});
    }
    api.hsnSac("").then(setHsnRows).catch(() => {});
  }, [session]);

  async function searchHSN(q: string) {
    setHsnQuery(q);
    try {
      setHsnRows(await api.hsnSac(q));
    } catch {
      // ignore
    }
  }

  async function saveProfile(e: React.FormEvent) {
    e.preventDefault();
    if (!session || !profile) return;
    if (profile.gstin.trim() && gstinCheck && !gstinCheck.valid) {
      setErr(gstinCheck.error ?? "Invalid GSTIN checksum.");
      return;
    }
    if (session.specimen) {
      Object.assign(specimen.tenantProfile, profile);
      setSavedMsg("Updated for this specimen session.");
      return;
    }
    setSavedMsg("");
    setErr("");
    try {
      const updated = await api.updateTenantProfile(session, profile);
      setProfile(updated);
      setSavedMsg("Company profile saved.");
    } catch (error) {
      setErr(error instanceof Error ? error.message : "Could not save profile.");
    }
  }

  return (
    <>
      <PageHead
        kicker="Company Profile & Statutory Guide"
        title="GSTIN, LUT, UPI, HSN/SAC & Startup Playbook"
        lede="Configure your company tax identity, UPI collection handle, and bank details, or look up Indian HSN/SAC codes and statutory rules."
      />

      {err ? <p className="err" style={{ marginTop: 14 }}>{err}</p> : null}
      {savedMsg ? <p className="lede" style={{ color: "var(--ok)" }}>{savedMsg}</p> : null}

      {profile ? (
        <form className="sheet" style={{ padding: 20 }} onSubmit={saveProfile}>
          <p className="kicker">Company Identity & Payment Details</p>
          <div className="grid-2" style={{ marginTop: 12 }}>
            <label className="lbl">
              Legal Name
              <input className="field" value={profile.legal_name} onChange={(e) => setProfile({ ...profile, legal_name: e.target.value })} disabled={!allowWrite} />
            </label>
            <label className="lbl">
              Business Mode
              <select className="field" value={profile.business_mode} onChange={(e) => setProfile({ ...profile, business_mode: e.target.value })} disabled={!allowWrite}>
                <option value="TECH_STARTUP">Tech Startup / SaaS / AI</option>
                <option value="SERVICES_AGENCY">Services & Consulting Agency</option>
                <option value="TRADING_RETAIL">Trading & Retail</option>
                <option value="MANUFACTURING">Manufacturing</option>
              </select>
            </label>
          </div>
          <div className="grid-2" style={{ marginTop: 12 }}>
            <label className="lbl">
              GSTIN
              <input
                className="field num"
                value={profile.gstin}
                maxLength={15}
                onChange={(e) => {
                  const val = e.target.value.toUpperCase().replace(/\s+/g, "");
                  const parsed = validateGSTIN(val);
                  setProfile({
                    ...profile,
                    gstin: val,
                    state_code: parsed.valid && parsed.stateCode ? parsed.stateCode : profile.state_code,
                  });
                }}
                disabled={!allowWrite}
              />
              {gstinCheck ? (
                <span style={{ fontSize: 12, fontWeight: 400, color: gstinCheck.valid ? "var(--ok)" : "var(--late)" }}>
                  {gstinCheck.valid
                    ? `Verified checksum · ${gstinCheck.stateCode} ${gstinCheck.stateName} · PAN ${gstinCheck.pan} (${gstinCheck.entityTypeLabel})`
                    : gstinCheck.error}
                </span>
              ) : null}
            </label>
            <label className="lbl">
              State Code ({GST_STATE_NAMES[profile.state_code] ?? "Custom"}) & Active LUT ARN
              <div style={{ display: "grid", gridTemplateColumns: "80px 1fr", gap: 8 }}>
                <input className="field num" value={profile.state_code} onChange={(e) => setProfile({ ...profile, state_code: e.target.value })} disabled={!allowWrite} />
                <input className="field num" placeholder="AD270426001928L" value={profile.active_lut_arn} onChange={(e) => setProfile({ ...profile, active_lut_arn: e.target.value })} disabled={!allowWrite} />
              </div>
            </label>
          </div>
          <div className="grid-2" style={{ marginTop: 12 }}>
            <label className="lbl">
              UPI ID (Printed on Unpaid Invoices)
              <input className="field" placeholder="company@icici" value={profile.upi_id} onChange={(e) => setProfile({ ...profile, upi_id: e.target.value })} disabled={!allowWrite} />
            </label>
            <label className="lbl">
              Bank Name & IFSC
              <div style={{ display: "grid", gridTemplateColumns: "1fr 140px", gap: 8 }}>
                <input className="field" placeholder="ICICI Bank" value={profile.bank_name} onChange={(e) => setProfile({ ...profile, bank_name: e.target.value })} disabled={!allowWrite} />
                <input className="field num" placeholder="ICIC0000004" value={profile.bank_ifsc} onChange={(e) => setProfile({ ...profile, bank_ifsc: e.target.value.toUpperCase() })} disabled={!allowWrite} />
              </div>
            </label>
          </div>
          {allowWrite ? (
            <div className="row-actions" style={{ justifyContent: "flex-end", marginTop: 16 }}>
              <button className="btn" type="submit">Save company profile</button>
            </div>
          ) : null}
        </form>
      ) : null}

      <div style={{ marginTop: 32 }}>
        <p className="kicker">HSN & SAC Code Finder (Tech & Startup Defaults)</p>
        <div className="filters" style={{ marginTop: 10 }}>
          <input className="field" placeholder="Search e.g. software, cloud, consulting, 998314, laptop" value={hsnQuery} onChange={(e) => searchHSN(e.target.value)} />
        </div>
        <div className="sheet" style={{ marginTop: 12 }}>
          <table className="khata">
            <thead>
              <tr>
                <th>Code</th>
                <th>Kind</th>
                <th>Official Description</th>
                <th className="num">GST %</th>
              </tr>
            </thead>
            <tbody>
              {hsnRows.map((h) => (
                <tr key={h.code}>
                  <td className="num"><strong>{h.code}</strong></td>
                  <td><Mark>{h.kind}</Mark></td>
                  <td>{h.title}</td>
                  <td className="num">{h.default_rate}%</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>

      <section className="look">
        <p className="kicker">Plain-English Indian Startup Compliance Playbook</p>
        <ul>
          {playbook.map((p) => (
            <li key={p.slug}>
              <div style={{ padding: "14px 16px", background: "var(--paper)", border: "1px solid var(--hairline)", borderRadius: 10 }}>
                <div style={{ display: "flex", justifyContent: "space-between", gap: 12 }}>
                  <strong>{p.title}</strong>
                  <span style={{ fontSize: 12, color: "var(--stone)" }}>{p.source}</span>
                </div>
                <p style={{ margin: "6px 0 0", color: "var(--stone)", fontSize: 14 }}>{p.content}</p>
              </div>
            </li>
          ))}
        </ul>
      </section>
    </>
  );
}
