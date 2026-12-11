"use client";

import { useMemo, useState } from "react";
import { Dialog } from "@/components/ui";
import { buildPaymentReminderText, buildWhatsAppLink } from "@/lib/indian-tax";

export function ReminderDialog({
  companyName,
  partyName,
  invoiceNumber,
  amountDuePaise,
  currency,
  dueDate,
  daysOverdue,
  upiId,
  shareToken,
  initialPhone,
  onClose,
}: {
  companyName: string;
  partyName: string;
  invoiceNumber: string;
  amountDuePaise: number;
  currency?: string;
  dueDate?: string;
  daysOverdue?: number;
  upiId?: string;
  shareToken?: string;
  initialPhone?: string;
  onClose: () => void;
}) {
  const [tone, setTone] = useState<"polite" | "firm">(daysOverdue && daysOverdue > 15 ? "firm" : "polite");
  const [phone, setPhone] = useState(initialPhone ?? "");
  const [copied, setCopied] = useState("");

  const shareUrl = useMemo(() => {
    if (!shareToken) return undefined;
    if (typeof window !== "undefined") {
      return `${window.location.origin}/i/${shareToken}`;
    }
    return `/i/${shareToken}`;
  }, [shareToken]);

  const { subject, message } = useMemo(
    () =>
      buildPaymentReminderText({
        companyName,
        invoiceNumber,
        partyName,
        amountDuePaise,
        currency,
        dueDate,
        daysOverdue,
        upiId,
        shareUrl,
        tone,
      }),
    [companyName, invoiceNumber, partyName, amountDuePaise, currency, dueDate, daysOverdue, upiId, shareUrl, tone],
  );

  const waHref = buildWhatsAppLink(phone, message);

  async function copy(text: string, label: string) {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(label);
      setTimeout(() => setCopied(""), 2200);
    } catch {
      setCopied("Copy blocked by browser");
    }
  }

  return (
    <Dialog label="Payment reminder" onClose={onClose}>
      <div className="dialog-body">
        <h2>1-Click Payment Reminder</h2>
        <p className="lede" style={{ marginTop: 0 }}>
          Prepared for <strong>{partyName}</strong> · {invoiceNumber}
        </p>

        <div className="grid-2">
          <div className="lbl">
            Tone
            <div className="bind" style={{ width: "100%" }}>
              <button type="button" data-on={tone === "polite"} onClick={() => setTone("polite")}>Polite nudge</button>
              <button type="button" data-on={tone === "firm"} onClick={() => setTone("firm")}>Firm overdue</button>
            </div>
          </div>
          <label className="lbl">
            Client WhatsApp (optional)
            <input
              className="field num"
              type="tel"
              placeholder="+91 98200 11223"
              value={phone}
              onChange={(e) => setPhone(e.target.value)}
            />
          </label>
        </div>

        <label className="lbl">
          Email subject
          <input className="field" readOnly value={subject} />
        </label>

        <label className="lbl">
          Message preview (ready for WhatsApp or email)
          <textarea className="field" rows={8} readOnly value={message} style={{ fontFamily: "inherit", lineHeight: 1.45 }} />
        </label>

        {copied ? <p style={{ margin: 0, fontSize: 13, color: "var(--ok)" }}>{copied}</p> : null}

        <div className="row-actions" style={{ justifyContent: "space-between", marginTop: 4 }}>
          <div className="row-actions">
            <a className="btn" href={waHref} target="_blank" rel="noreferrer">
              Open in WhatsApp
            </a>
            <button className="btn-quiet" type="button" onClick={() => copy(message, "Copied message to clipboard.")}>
              Copy message
            </button>
            <button className="btn-quiet" type="button" onClick={() => copy(`Subject: ${subject}\n\n${message}`, "Copied subject + message.")}>
              Copy email
            </button>
          </div>
          <button className="btn-quiet" type="button" onClick={onClose}>Done</button>
        </div>
      </div>
    </Dialog>
  );
}
