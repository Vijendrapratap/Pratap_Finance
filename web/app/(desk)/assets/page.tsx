"use client";

import { useEffect, useState } from "react";
import { DeskGate, Dialog, Money, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { api } from "@/lib/api";
import { useDesk } from "@/lib/desk";
import { paise } from "@/lib/money";
import { useSession } from "@/lib/session";
import { specimen } from "@/lib/specimen";
import type { FixedAsset } from "@/lib/types";

export default function AssetsPage() {
  return (
    <DeskGate>
      <AssetsBody />
    </DeskGate>
  );
}

function AssetsBody() {
  const { refresh } = useDesk();
  const { session } = useSession();
  const [rows, setRows] = useState<FixedAsset[]>([]);
  const [adding, setAdding] = useState(false);
  const [busyDep, setBusyDep] = useState(false);
  const [note, setNote] = useState("");
  const [err, setErr] = useState("");

  const allowPost = session ? can(session.role, "post") : false;

  async function load() {
    if (!session) return;
    if (session.specimen) {
      setRows([...specimen.fixedAssets]);
      return;
    }
    try {
      setRows(await api.assets(session));
      setErr("");
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not load fixed assets.");
    }
  }

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [session]);

  async function runDepreciation() {
    if (!session || session.specimen) return;
    setBusyDep(true);
    setErr("");
    setNote("");
    try {
      const res = await api.runDepreciation(session);
      setNote(
        res.assets_updated > 0
          ? `Posted depreciation ₹${res.total_dep_inr} across ${res.assets_updated} asset(s) (${res.voucher_number}).`
          : "All active assets are already depreciated up to this month.",
      );
      await load();
      refresh();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Depreciation run failed.");
    } finally {
      setBusyDep(false);
    }
  }

  return (
    <>
      <PageHead
        kicker="Fixed Assets & Depreciation"
        title="Laptops, GPUs, Servers & Software"
        lede="Capitalize hardware and software purchases onto the Balance Sheet and post monthly SLM/WDV depreciation cleanly."
        actions={
          allowPost ? (
            <>
              <button className="btn-quiet" type="button" disabled={busyDep} onClick={runDepreciation}>
                {busyDep ? "Posting…" : "Run monthly depreciation"}
              </button>
              <button className="btn" type="button" onClick={() => setAdding(true)}>Register asset</button>
            </>
          ) : null
        }
      />

      {err ? <p className="err" style={{ marginTop: 14 }}>{err}</p> : null}
      {note ? <p className="lede" style={{ color: "var(--ok)" }}>{note}</p> : null}

      <div className="sheet">
        <table className="khata">
          <thead>
            <tr>
              <th>Code</th>
              <th>Asset</th>
              <th>Category</th>
              <th>Method / Life</th>
              <th className="num">Cost (₹)</th>
              <th className="num">Depreciated (₹)</th>
              <th className="num">Net Book Value (₹)</th>
            </tr>
          </thead>
          <tbody>
            {rows.length === 0 ? (
              <tr><td colSpan={7} style={{ color: "var(--stone)" }}>No fixed assets registered yet.</td></tr>
            ) : (
              rows.map((a) => (
                <tr key={a.id}>
                  <td className="num"><strong>{a.asset_code}</strong></td>
                  <td>{a.name}<div style={{ color: "var(--stone)", fontSize: 12 }}>Bought {a.purchase_date}</div></td>
                  <td>{a.category.replaceAll("_", " ")}</td>
                  <td>{a.depreciation_method} · {a.useful_life_months}m</td>
                  <td className="num"><Money value={paise(a.cost_inr)} /></td>
                  <td className="num"><Money value={paise(a.accumulated_dep_inr)} /></td>
                  <td className="num"><strong><Money value={paise(a.net_book_value_inr)} /></strong></td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      {adding ? (
        <AddAssetDialog
          onClose={() => setAdding(false)}
          onDone={async () => {
            setAdding(false);
            await load();
            refresh();
          }}
        />
      ) : null}
    </>
  );
}

function AddAssetDialog({ onClose, onDone }: { onClose: () => void; onDone: () => Promise<void> }) {
  const { session } = useSession();
  const today = new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Kolkata" }).format(new Date());
  const [code, setCode] = useState("GPU-001");
  const [name, setName] = useState("");
  const [category, setCategory] = useState("COMPUTERS_GPUS");
  const [date, setDate] = useState(today);
  const [cost, setCost] = useState("");
  const [life, setLife] = useState("36");
  const [postEntry, setPostEntry] = useState(true);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!session) return;
    if (session.specimen) {
      specimen.fixedAssets.unshift({
        id: `fa-${crypto.randomUUID().slice(0, 8)}`,
        asset_code: code,
        name,
        category,
        purchase_date: date,
        cost_inr: cost,
        salvage_value_inr: "0",
        useful_life_months: Number(life) || 36,
        depreciation_method: "SLM",
        accumulated_dep_inr: "0",
        net_book_value_inr: cost,
      });
      await onDone();
      return;
    }
    setBusy(true);
    setErr("");
    try {
      await api.registerAsset(session, {
        asset_code: code,
        name,
        category,
        purchase_date: `${date}T00:00:00Z`,
        cost_inr: cost,
        useful_life_months: Number(life) || 36,
        depreciation_method: "SLM",
        post_purchase_entry: postEntry,
      });
      await onDone();
    } catch (error) {
      setErr(error instanceof Error ? error.message : "Could not register asset");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog label="Register fixed asset" onClose={onClose}>
      <form className="dialog-body" onSubmit={submit}>
        <h2>Register Fixed Asset</h2>
        <div className="grid-2">
          <label className="lbl">
            Asset Code
            <input className="field num" value={code} onChange={(e) => setCode(e.target.value)} required />
          </label>
          <label className="lbl">
            Category
            <select className="field" value={category} onChange={(e) => setCategory(e.target.value)}>
              <option value="COMPUTERS_GPUS">Computers, Servers & GPUs</option>
              <option value="SOFTWARE">Software & Intangibles</option>
              <option value="OFFICE_EQUIPMENT">Office Equipment & Furniture</option>
            </select>
          </label>
        </div>
        <label className="lbl">
          Asset Name
          <input className="field" placeholder="MacBook Pro M4 / H100 Workstation" value={name} onChange={(e) => setName(e.target.value)} required />
        </label>
        <div className="grid-2">
          <label className="lbl">
            Cost (₹)
            <input className="field num" value={cost} onChange={(e) => setCost(e.target.value)} required />
          </label>
          <label className="lbl">
            Useful life (months)
            <input className="field num" value={life} onChange={(e) => setLife(e.target.value)} required />
          </label>
        </div>
        <label className="lbl">
          Purchase Date
          <input className="field" type="date" value={date} onChange={(e) => setDate(e.target.value)} required />
        </label>
        <label className="check">
          <input type="checkbox" checked={postEntry} onChange={(e) => setPostEntry(e.target.checked)} />
          Post acquisition entry (Dr Fixed Asset / Cr Primary Bank)
        </label>
        {err ? <p className="err">{err}</p> : null}
        <div className="row-actions" style={{ justifyContent: "flex-end" }}>
          <button className="btn-quiet" type="button" onClick={onClose}>Cancel</button>
          <button className="btn" type="submit" disabled={busy}>{busy ? "Saving…" : "Register asset"}</button>
        </div>
      </form>
    </Dialog>
  );
}
