"use client";

import { useEffect, useMemo, useState } from "react";
import { DeskGate, Dialog, Mark, PageHead } from "@/components/ui";
import { can } from "@/lib/access";
import { api } from "@/lib/api";
import { useDesk } from "@/lib/desk";
import { useSession } from "@/lib/session";
import { specimen } from "@/lib/specimen";
import type { DocumentRecord } from "@/lib/types";

const categories = [
  { id: "", label: "All categories" },
  { id: "VENDOR_BILL", label: "Vendor Bills" },
  { id: "EXPENSE_RECEIPT", label: "Expense Receipts" },
  { id: "SALES_INVOICE_PDF", label: "Sales PDFs" },
  { id: "FIRC_EFIRA", label: "FIRC / e-FIRA" },
  { id: "LUT_CERT", label: "LUT Certificates" },
  { id: "BANK_STATEMENT", label: "Bank Statements" },
  { id: "GST_CHALLAN", label: "GST / TDS Challans" },
  { id: "CONTRACT", label: "Contracts" },
];

export default function VaultPage() {
  return (
    <DeskGate>
      <VaultBody />
    </DeskGate>
  );
}

function VaultBody() {
  const { fy } = useDesk();
  const { session } = useSession();
  const [docs, setDocs] = useState<DocumentRecord[]>([]);
  const [category, setCategory] = useState("");
  const [query, setQuery] = useState("");
  const [uploading, setUploading] = useState(false);
  const [err, setErr] = useState("");
  const [note, setNote] = useState("");
  const [loading, setLoading] = useState(true);

  const allowWrite = session ? can(session.role, "master") : false;

  async function load() {
    if (!session) return;
    if (session.specimen) {
      setDocs(fy === "2026-27" ? [...specimen.documents].filter((d) => !category || d.doc_category === category) : []);
      setLoading(false);
      return;
    }
    setLoading(true);
    try {
      const data = await api.documents(session, fy, category);
      setDocs(data);
      setErr("");
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not load Document Vault.");
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [session, fy, category]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return docs;
    return docs.filter((d) => `${d.file_name} ${d.notes} ${d.tags.join(" ")}`.toLowerCase().includes(q));
  }, [docs, query]);

  async function openDoc(doc: DocumentRecord) {
    if (!session || session.specimen) return;
    try {
      const blob = await api.downloadDocumentBlob(session, doc.id);
      const url = URL.createObjectURL(blob);
      window.open(url, "_blank", "noopener,noreferrer");
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not open file.");
    }
  }

  async function proposeDraft(doc: DocumentRecord) {
    if (!session || session.specimen) return;
    setErr("");
    setNote("");
    try {
      const draft = await api.proposeBillFromDoc(session, doc.id, doc.notes);
      setNote(`Draft queued in Copilot Inbox: ${draft.title}`);
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Could not extract draft.");
    }
  }

  return (
    <>
      <PageHead
        kicker={`Document Vault · ${fy}`}
        title="Saved bills, receipts & compliance docs"
        lede="Every file is SHA-256 checksummed, tenant-isolated, and linked to its accounting voucher so your CA never has to chase missing PDFs."
        actions={
          allowWrite ? (
            <button className="btn" type="button" onClick={() => setUploading(true)}>
              Upload document
            </button>
          ) : null
        }
      />

      <div className="filters">
        <input className="field" placeholder="Search filename, tag, or note" value={query} onChange={(e) => setQuery(e.target.value)} />
        <select className="field" style={{ maxWidth: 220 }} value={category} onChange={(e) => setCategory(e.target.value)}>
          {categories.map((c) => (
            <option key={c.id} value={c.id}>{c.label}</option>
          ))}
        </select>
      </div>

      {err ? <p className="err" style={{ marginTop: 14 }}>{err}</p> : null}
      {note ? <p className="lede" style={{ color: "var(--ok)" }}>{note}</p> : null}

      {loading ? (
        <p className="lede">Opening the vault…</p>
      ) : filtered.length === 0 ? (
        <p className="lede">No documents saved in this category yet.</p>
      ) : (
        <div className="sheet">
          <table className="khata">
            <thead>
              <tr>
                <th>Document</th>
                <th>Category</th>
                <th>Tags / Notes</th>
                <th className="num">Size</th>
                <th className="num">SHA-256</th>
                <th>File</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((doc) => (
                <tr key={doc.id}>
                  <td>
                    <strong>{doc.file_name}</strong>
                    <div style={{ color: "var(--stone)", fontSize: 12 }}>{doc.mime_type}</div>
                  </td>
                  <td><Mark>{doc.doc_category.replaceAll("_", " ")}</Mark></td>
                  <td>
                    {doc.notes || "—"}
                    {doc.tags.length > 0 ? (
                      <div style={{ color: "var(--stone)", fontSize: 12 }}>{doc.tags.join(" · ")}</div>
                    ) : null}
                  </td>
                  <td className="num">{Math.max(1, Math.round(doc.byte_size / 1024))} KB</td>
                  <td className="num">{doc.sha256_checksum.slice(0, 10)}…</td>
                  <td>
                    {session?.specimen ? (
                      <span style={{ color: "var(--stone)", fontSize: 12 }}>Specimen</span>
                    ) : (
                      <div className="row-actions">
                        <button className="btn-quiet" type="button" onClick={() => openDoc(doc)}>Open</button>
                        {(doc.doc_category === "VENDOR_BILL" || doc.doc_category === "EXPENSE_RECEIPT") && allowWrite ? (
                          <button className="btn-quiet" type="button" onClick={() => proposeDraft(doc)}>Extract Draft</button>
                        ) : null}
                      </div>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {uploading ? (
        <UploadVaultDialog
          fy={fy}
          onClose={() => setUploading(false)}
          onDone={async () => {
            setUploading(false);
            await load();
          }}
        />
      ) : null}
    </>
  );
}

function UploadVaultDialog({ fy, onClose, onDone }: { fy: string; onClose: () => void; onDone: () => Promise<void> }) {
  const { session } = useSession();
  const [file, setFile] = useState<File | null>(null);
  const [cat, setCat] = useState("VENDOR_BILL");
  const [tags, setTags] = useState("");
  const [notes, setNotes] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!session || !file) return;
    if (session.specimen) {
      specimen.documents.unshift({
        id: `doc-${crypto.randomUUID().slice(0, 8)}`,
        file_name: file.name,
        mime_type: file.type || "application/pdf",
        byte_size: file.size,
        sha256_checksum: crypto.randomUUID().replaceAll("-", "") + crypto.randomUUID().replaceAll("-", ""),
        doc_category: cat,
        financial_year: fy,
        ocr_status: "NONE",
        tags: tags.split(",").map((s) => s.trim()).filter(Boolean),
        notes,
        created_at: new Date().toISOString(),
      });
      await onDone();
      return;
    }
    setBusy(true);
    setError("");
    try {
      const fd = new FormData();
      fd.append("file", file);
      fd.append("doc_category", cat);
      fd.append("financial_year", fy);
      fd.append("tags", tags);
      fd.append("notes", notes);
      await api.uploadDocument(session, fd);
      await onDone();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Upload failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog label="Upload to Document Vault" onClose={onClose}>
      <form className="dialog-body" onSubmit={submit}>
        <h2>Upload to Document Vault</h2>
        <label className="lbl">
          File (PDF, PNG, JPEG, CSV, JSON, XML — max 25MB)
          <input type="file" onChange={(e) => setFile(e.target.files?.[0] ?? null)} required />
        </label>
        <label className="lbl">
          Category
          <select className="field" value={cat} onChange={(e) => setCat(e.target.value)}>
            {categories.filter((c) => c.id !== "").map((c) => (
              <option key={c.id} value={c.id}>{c.label}</option>
            ))}
          </select>
        </label>
        <label className="lbl">
          Tags (comma-separated)
          <input className="field" placeholder="aws, cloud, rcm" value={tags} onChange={(e) => setTags(e.target.value)} />
        </label>
        <label className="lbl">
          Notes
          <input className="field" placeholder="FY 2026-27 LUT certificate or invoice ref" value={notes} onChange={(e) => setNotes(e.target.value)} />
        </label>
        {error ? <p className="err">{error}</p> : null}
        <div className="row-actions" style={{ justifyContent: "flex-end" }}>
          <button className="btn-quiet" type="button" onClick={onClose}>Cancel</button>
          <button className="btn" type="submit" disabled={busy || !file}>{busy ? "Uploading…" : "Save to vault"}</button>
        </div>
      </form>
    </Dialog>
  );
}
