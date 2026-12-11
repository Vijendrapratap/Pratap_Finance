"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useMemo, useState } from "react";
import { Dialog, DeskGate, Mark, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { api } from "@/lib/api";
import { useDesk } from "@/lib/desk";
import { validateGSTIN } from "@/lib/indian-tax";
import { useListKeys } from "@/lib/keys";
import { useSession } from "@/lib/session";
import { specimen } from "@/lib/specimen";
import { partyName } from "@/lib/text";

export default function PartiesPage() {
  return (
    <DeskGate>
      <PartiesBody />
    </DeskGate>
  );
}

function PartiesBody() {
  const { parties, mode, refresh } = useDesk();
  const { session } = useSession();
  const router = useRouter();
  const [query, setQuery] = useState("");
  const [kind, setKind] = useState<"ALL" | "CUSTOMER" | "VENDOR">("ALL");
  const [adding, setAdding] = useState(false);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return parties.filter((party) => {
      if (kind === "CUSTOMER" && party.party_type === "VENDOR") return false;
      if (kind === "VENDOR" && party.party_type === "CUSTOMER") return false;
      if (!q) return true;
      return `${party.legal_name} ${party.display_name} ${party.gstin}`.toLowerCase().includes(q);
    });
  }, [kind, parties, query]);

  const open = useCallback(
    (index: number) => {
      const party = filtered[index];
      if (party) router.push(`/parties/${party.id}`);
    },
    [filtered, router],
  );
  const cursor = useListKeys(filtered.length, open);
  const allowWrite = session ? can(session.role, "master") : false;

  return (
    <>
      <PageHead
        kicker={mode === "ca" ? "Party ledgers" : "People"}
        title={mode === "ca" ? "Customers and vendors" : "Who you deal with"}
        lede="Open a name to read the khata. J and K move. Enter opens."
        actions={
          allowWrite ? (
            <button className="btn" type="button" onClick={() => setAdding(true)}>
              Add a party
            </button>
          ) : null
        }
      />
      <div className="filters">
        <input className="field" placeholder="Search by name or GSTIN" value={query} onChange={(event) => setQuery(event.target.value)} />
        <div className="bind three" role="group" aria-label="Party kind">
          {(["ALL", "CUSTOMER", "VENDOR"] as const).map((item) => (
            <button key={item} type="button" data-on={kind === item} onClick={() => setKind(item)}>
              {item === "ALL" ? "All" : item === "CUSTOMER" ? "Clients" : "Vendors"}
            </button>
          ))}
        </div>
      </div>
      {filtered.length === 0 ? (
        <p className="lede">No parties yet. Add a customer or vendor, or read a Tally file to see who was in the old books.</p>
      ) : (
        <div className="sheet">
          <table className="khata">
            <thead>
              <tr>
                <th>Name</th>
                <th>Kind</th>
                <th>GSTIN</th>
                <th>Place</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((party, index) => (
                <tr key={party.id} data-active={index === cursor}>
                  <td>
                    <Link href={`/parties/${party.id}`}>
                      <strong>{partyName(party)}</strong>
                    </Link>
                    {party.legal_name !== partyName(party) ? <div style={{ color: "var(--stone)" }}>{party.legal_name}</div> : null}
                  </td>
                  <td>
                    {party.party_type === "VENDOR" ? "Vendor" : party.party_type === "CUSTOMER" ? "Client" : "Both"}
                    {party.is_msme ? <span style={{ marginLeft: 8 }}><Mark tone="wait">MSME</Mark></span> : null}
                  </td>
                  <td className="num">{party.gstin || "—"}</td>
                  <td>{party.is_foreign ? party.country_code : "India"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {adding && session ? <AddParty sessionTenant={session.specimen} onClose={() => setAdding(false)} onSaved={refresh} /> : null}
    </>
  );
}

function AddParty({ onClose, onSaved, sessionTenant }: { onClose: () => void; onSaved: () => void; sessionTenant: boolean }) {
  const { session } = useSession();
  const [legalName, setLegalName] = useState("");
  const [partyType, setPartyType] = useState("CUSTOMER");
  const [gstin, setGstin] = useState("");
  const [isMsme, setIsMsme] = useState(false);
  const [udyam, setUdyam] = useState("");
  const [foreign, setForeign] = useState(false);
  const [country, setCountry] = useState("IN");
  const [email, setEmail] = useState("");
  const [phone, setPhone] = useState("");
  const [pan, setPan] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const gstinCheck = gstin.trim() ? validateGSTIN(gstin) : null;

  async function save(event: React.FormEvent) {
    event.preventDefault();
    if (!session) return;
    if (!foreign && gstin.trim() && gstinCheck && !gstinCheck.valid) {
      setError(gstinCheck.error ?? "Invalid GSTIN checksum.");
      return;
    }
    if (pan && !/^[A-Z]{5}[0-9]{4}[A-Z]$/.test(pan.toUpperCase())) {
      setError("PAN should look like ABCDE1234F.");
      return;
    }
    if (sessionTenant) {
      specimen.parties.unshift({
        id: `p-${crypto.randomUUID().slice(0, 8)}`,
        legal_name: legalName.trim(),
        display_name: legalName.trim(),
        party_type: partyType,
        is_foreign: foreign,
        country_code: foreign ? country : "IN",
        currency: foreign ? "USD" : "INR",
        gstin,
        state_code: foreign ? "" : (gstinCheck?.stateCode ?? "27"),
        is_msme: isMsme,
        udyam_number: udyam,
        email,
        phone,
        pan_on_file: Boolean(pan),
      });
      onSaved();
      onClose();
      return;
    }
    setBusy(true);
    setError("");
    try {
      await api.createParty(session, {
        legal_name: legalName,
        party_type: partyType,
        gstin,
        is_msme: isMsme,
        udyam_number: udyam,
        is_foreign: foreign,
        country_code: foreign ? country : "IN",
        currency: foreign ? "USD" : "INR",
        email,
        phone,
        pan,
      });
      onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "The party was not saved.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog label="Add a party" onClose={onClose}>
      <form className="dialog-body" onSubmit={save}>
        <h2>Add a party</h2>
        <label className="lbl">
          Legal name
          <input className="field" required value={legalName} onChange={(event) => setLegalName(event.target.value)} />
        </label>
        <label className="lbl">
          They are
          <select className="field" value={partyType} onChange={(event) => setPartyType(event.target.value)}>
            <option value="CUSTOMER">A client</option>
            <option value="VENDOR">A vendor</option>
            <option value="BOTH">Both</option>
          </select>
        </label>
        <div className="grid-2">
          <label className="lbl">
            GSTIN
            <input
              className="field num"
              maxLength={15}
              value={gstin}
              placeholder="27AABCU9603R1ZN"
              onChange={(event) => {
                const val = event.target.value.toUpperCase().replace(/\s+/g, "");
                setGstin(val);
                const parsed = validateGSTIN(val);
                if (parsed.valid && parsed.pan) {
                  setPan(parsed.pan);
                }
              }}
            />
            {gstinCheck ? (
              <span style={{ fontSize: 12, fontWeight: 400, color: gstinCheck.valid ? "var(--ok)" : "var(--late)" }}>
                {gstinCheck.valid
                  ? `Valid · ${gstinCheck.stateCode} ${gstinCheck.stateName} · ${gstinCheck.entityTypeLabel}`
                  : gstinCheck.error}
              </span>
            ) : null}
          </label>
          <label className="lbl">
            PAN
            <input className="field num" value={pan} onChange={(event) => setPan(event.target.value.toUpperCase())} placeholder="ABCDE1234F" />
          </label>
        </div>
        <label className="check">
          <input type="checkbox" checked={isMsme} onChange={(event) => setIsMsme(event.target.checked)} />
          MSME, registered on Udyam
        </label>
        {isMsme ? (
          <label className="lbl">
            Udyam number
            <input className="field num" value={udyam} onChange={(event) => setUdyam(event.target.value)} />
          </label>
        ) : null}
        <label className="check">
          <input type="checkbox" checked={foreign} onChange={(event) => setForeign(event.target.checked)} />
          Outside India
        </label>
        {foreign ? (
          <label className="lbl">
            Country code
            <input className="field num" value={country} maxLength={2} onChange={(event) => setCountry(event.target.value.toUpperCase())} />
          </label>
        ) : null}
        <div className="grid-2">
          <label className="lbl">
            Email
            <input className="field" type="email" value={email} onChange={(event) => setEmail(event.target.value)} />
          </label>
          <label className="lbl">
            WhatsApp / Phone
            <input className="field num" type="tel" placeholder="+91 98200 11223" value={phone} onChange={(event) => setPhone(event.target.value)} />
          </label>
        </div>
        {error ? <p className="err">{error}</p> : null}
        <div className="row-actions">
          <button className="btn" type="submit" disabled={busy}>
            {busy ? "Saving…" : "Save party"}
          </button>
          <button className="btn-quiet" type="button" onClick={onClose}>
            Cancel
          </button>
        </div>
      </form>
    </Dialog>
  );
}


