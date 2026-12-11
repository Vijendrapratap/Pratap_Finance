"use client";

import { useEffect, useRef } from "react";
import { formatPaise, splitPaise } from "@/lib/money";
import { useDesk } from "@/lib/desk";

export function Figure({ value, word, late }: { value?: number; word?: string; late?: boolean }) {
  if (word) return <p className={late ? "figure word is-late" : "figure word"}>{word}</p>;
  const parts = splitPaise(value ?? 0);
  return (
    <p className={late || (value ?? 0) < 0 ? "figure is-late" : "figure"}>
      <span className="rs">₹</span>
      <span>
        {parts.sign}
        {parts.rupees}
      </span>
      <span className="cents">.{parts.paise}</span>
    </p>
  );
}

export function Money({ value }: { value: number }) {
  return <span className="num">{formatPaise(value)}</span>;
}

export function PageHead({
  kicker,
  title,
  lede,
  actions,
}: {
  kicker: string;
  title: string;
  lede?: string;
  actions?: React.ReactNode;
}) {
  return (
    <header className="head">
      <div>
        <p className="kicker">{kicker}</p>
        <h1>{title}</h1>
        {lede ? <p className="lede">{lede}</p> : null}
      </div>
      {actions ? <div className="row-actions">{actions}</div> : null}
    </header>
  );
}

export function DeskGate({ children }: { children: React.ReactNode }) {
  const { loading, error, refresh } = useDesk();
  if (loading) {
    return (
      <div className="folio" aria-busy="true">
        <div className="folio-rule" />
        <div className="stack">
          <div className="skel" style={{ width: 140 }} />
          <div className="skel" style={{ width: 280, height: 56 }} />
          <div className="skel" style={{ width: "100%", height: 18 }} />
        </div>
      </div>
    );
  }
  if (error) {
    return (
      <div className="stack" style={{ marginTop: 28 }}>
        <p className="err">{error}</p>
        <div>
          <button className="btn" type="button" onClick={refresh}>
            Try again
          </button>
        </div>
      </div>
    );
  }
  return children;
}

export function Mark({ tone, children }: { tone?: "late" | "wait" | "ok"; children: React.ReactNode }) {
  return <span className={tone ? `mark ${tone}` : "mark"}>{children}</span>;
}

export function Dialog({
  label,
  className,
  onClose,
  children,
}: {
  label: string;
  className?: string;
  onClose: () => void;
  children: React.ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const node = ref.current;
    if (!node || node.open) return;
    node.showModal();
  }, []);
  return (
    <dialog
      ref={ref}
      className={className}
      aria-label={label}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      onClick={(event) => {
        if (event.target === ref.current) onClose();
      }}
    >
      {children}
    </dialog>
  );
}
