import { paise } from "./money";
import type { AgeingRow, AuditReport, TrialRow } from "./types";

export type Position = {
  bank: number;
  clearing: number;
  receivable: number;
  payable: number;
  gstOut: number;
  gstIn: number;
  gstNet: number;
  itcExcess: number;
  tds: number;
  reserved: number;
  safe: number;
  shortfall: number;
  income: number;
  expense: number;
  debit: number;
  credit: number;
  difference: number;
};

export type Attention = {
  tone: "late" | "wait" | "ok";
  text: string;
  href: string;
};

export function normalNet(row: TrialRow): number {
  const debit = paise(row.total_debit);
  const credit = paise(row.total_credit);
  return row.normal_balance === "CREDIT" ? credit - debit : debit - credit;
}

function sumWhere(rows: TrialRow[], pred: (row: TrialRow) => boolean): number {
  let total = 0;
  for (const row of rows) {
    if (pred(row)) total += normalNet(row);
  }
  return total;
}

export function derivePosition(rows: TrialRow[]): Position {
  let debit = 0;
  let credit = 0;
  let income = 0;
  let expense = 0;
  for (const row of rows) {
    debit += paise(row.total_debit);
    credit += paise(row.total_credit);
    if (row.account_type === "INCOME") income += normalNet(row);
    if (row.account_type === "EXPENSE") expense += normalNet(row);
  }

  const gstOut = sumWhere(rows, (row) => row.code.startsWith("211") || row.code.startsWith("212"));
  const gstIn = sumWhere(rows, (row) => row.code.startsWith("1210") || row.code.startsWith("1211") || row.code.startsWith("1212"));
  const gstNet = Math.max(0, gstOut - gstIn);
  const itcExcess = Math.max(0, gstIn - gstOut);
  const tds = sumWhere(rows, (row) => /^22[1-5]/.test(row.code));
  const reserved = Math.max(0, gstNet) + Math.max(0, tds);
  const bank = sumWhere(rows, (row) => row.code.startsWith("101"));
  const safe = Math.max(0, bank - reserved);
  const shortfall = Math.max(0, reserved - bank);

  return {
    bank,
    clearing: sumWhere(rows, (row) => row.code.startsWith("102")),
    receivable: sumWhere(rows, (row) => row.code.startsWith("111") || row.code.startsWith("112")),
    payable: sumWhere(rows, (row) => row.code.startsWith("201") || row.code.startsWith("202")),
    gstOut,
    gstIn,
    gstNet,
    itcExcess,
    tds,
    reserved,
    safe,
    shortfall,
    income,
    expense,
    debit,
    credit,
    difference: debit - credit,
  };
}

function owingPast45(row: AgeingRow): number {
  return Math.abs(Math.min(0, paise(row.bucket_46_90) + paise(row.bucket_90_plus)));
}

export function attention(
  ap: AgeingRow[],
  ar: AgeingRow[],
  audit: AuditReport | null,
  position: Position,
): Attention[] {
  const items: Attention[] = [];

  if (position.difference !== 0) {
    items.push({
      tone: "late",
      href: "/books",
      text: "The trial balance does not balance. Posted books should not do this.",
    });
  }

  for (const row of ap) {
    const past = owingPast45(row);
    if (row.is_msme && past > 0) {
      items.push({
        tone: "late",
        href: `/parties/${row.party_id}`,
        text: `${row.legal_name} is an MSME vendor with money open past 45 days.`,
      });
    }
  }

  for (const row of ar) {
    if (paise(row.bucket_90_plus) > 0) {
      items.push({
        tone: "wait",
        href: `/parties/${row.party_id}`,
        text: `${row.legal_name} still owes money that has been open more than 90 days.`,
      });
    }
  }

  if (audit && !audit.valid) {
    items.push({
      tone: "late",
      href: "/audit",
      text: audit.failure_seq
        ? `The audit chain broke at sequence ${audit.failure_seq}.`
        : "The audit chain does not verify.",
    });
  }

  if (items.length === 0) {
    items.push({
      tone: "ok",
      href: "/audit",
      text: audit?.valid
        ? "Nothing is waiting. No MSME bill is past 45 days, and the chain holds."
        : "No open dues need a look. The audit check was not loaded for this role.",
    });
  }

  return items.slice(0, 6);
}
