import type { Invoice } from "./types";
import { formatPaise } from "./money";

export const GST_STATE_NAMES: Record<string, string> = {
  "01": "Jammu & Kashmir",
  "02": "Himachal Pradesh",
  "03": "Punjab",
  "04": "Chandigarh",
  "05": "Uttarakhand",
  "06": "Haryana",
  "07": "Delhi",
  "08": "Rajasthan",
  "09": "Uttar Pradesh",
  "10": "Bihar",
  "11": "Sikkim",
  "12": "Arunachal Pradesh",
  "13": "Nagaland",
  "14": "Manipur",
  "15": "Mizoram",
  "16": "Tripura",
  "17": "Meghalaya",
  "18": "Assam",
  "19": "West Bengal",
  "20": "Jharkhand",
  "21": "Odisha",
  "22": "Chhattisgarh",
  "23": "Madhya Pradesh",
  "24": "Gujarat",
  "26": "Dadra & Nagar Haveli and Daman & Diu",
  "27": "Maharashtra",
  "29": "Karnataka",
  "30": "Goa",
  "31": "Lakshadweep",
  "32": "Kerala",
  "33": "Tamil Nadu",
  "34": "Puducherry",
  "35": "Andaman & Nicobar Islands",
  "36": "Telangana",
  "37": "Andhra Pradesh",
  "38": "Ladakh",
  "97": "Other Territory",
};

const PAN_ENTITY_TYPES: Record<string, string> = {
  P: "Proprietorship / Individual",
  C: "Private / Public Limited Company",
  F: "Partnership Firm / LLP",
  H: "Hindu Undivided Family (HUF)",
  A: "Association of Persons (AOP)",
  B: "Body of Individuals (BOI)",
  G: "Government Agency",
  J: "Artificial Juridical Person",
  L: "Local Authority",
  T: "Trust",
};

const GSTIN_CHARSET = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ";
const GSTIN_REGEX = /^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$/;

// States whose QRMP GSTR-3B due date is the 22nd of the following month (Group X).
const QRMP_22_STATES = new Set([
  "22", "23", "24", "25", "26", "27", "29", "30",
  "31", "32", "33", "34", "35", "36", "37",
]);

export interface GSTINValidationResult {
  valid: boolean;
  gstin: string;
  error?: string;
  stateCode?: string;
  stateName?: string;
  pan?: string;
  entityTypeCode?: string;
  entityTypeLabel?: string;
  registrationNo?: string;
  checkDigit?: string;
  expectedCheckDigit?: string;
}

export function computeGSTINCheckDigit(first14: string): string | null {
  const s = first14.trim().toUpperCase();
  if (s.length !== 14) return null;
  let sum = 0;
  for (let i = 0; i < 14; i++) {
    const idx = GSTIN_CHARSET.indexOf(s[i]!);
    if (idx < 0) return null;
    const weight = i % 2 === 1 ? 2 : 1;
    const product = idx * weight;
    sum += Math.floor(product / 36) + (product % 36);
  }
  const checkIdx = (36 - (sum % 36)) % 36;
  return GSTIN_CHARSET[checkIdx] ?? null;
}

export function validateGSTIN(raw: string): GSTINValidationResult {
  const g = raw.trim().toUpperCase().replace(/\s+/g, "");
  if (!g) {
    return { valid: false, gstin: "", error: "Enter a 15-character GSTIN." };
  }
  if (g.length !== 15) {
    return { valid: false, gstin: g, error: `Length is ${g.length} (must be 15 characters).` };
  }
  if (!GSTIN_REGEX.test(g)) {
    return {
      valid: false,
      gstin: g,
      error: "Format mismatch: expected 2-digit state + 10-char PAN + entity + Z + check digit.",
    };
  }
  const stateCode = g.slice(0, 2);
  const stateName = GST_STATE_NAMES[stateCode];
  if (!stateName) {
    return { valid: false, gstin: g, error: `Unknown GST state code "${stateCode}".` };
  }
  const expected = computeGSTINCheckDigit(g.slice(0, 14));
  const actual = g.slice(14, 15);
  if (!expected || expected !== actual) {
    return {
      valid: false,
      gstin: g,
      stateCode,
      stateName,
      expectedCheckDigit: expected ?? undefined,
      checkDigit: actual,
      error: `Invalid checksum: expected check digit "${expected}", got "${actual}".`,
    };
  }
  const pan = g.slice(2, 12);
  const entityTypeCode = pan[3] ?? "";
  return {
    valid: true,
    gstin: g,
    stateCode,
    stateName,
    pan,
    entityTypeCode,
    entityTypeLabel: PAN_ENTITY_TYPES[entityTypeCode] ?? "Registered Entity",
    registrationNo: g.slice(12, 13),
    checkDigit: actual,
    expectedCheckDigit: expected,
  };
}

export interface GSTCalculation {
  taxablePaise: number;
  cgstPaise: number;
  sgstPaise: number;
  igstPaise: number;
  totalTaxPaise: number;
  totalPaise: number;
}

/**
 * Exact paise-level GST calculation using integer arithmetic so CGST == SGST and no float drift occurs.
 */
export function calculateGSTPaise(
  amountPaise: number,
  gstRatePercent: number,
  supply: "INTRA_STATE" | "INTER_STATE" | "EXPORT_LUT",
  taxInclusive: boolean,
): GSTCalculation {
  const amt = Math.max(0, Math.round(amountPaise));
  if (supply === "EXPORT_LUT" || gstRatePercent <= 0 || amt === 0) {
    return { taxablePaise: amt, cgstPaise: 0, sgstPaise: 0, igstPaise: 0, totalTaxPaise: 0, totalPaise: amt };
  }
  let taxablePaise: number;
  let totalTaxPaise: number;
  if (taxInclusive) {
    taxablePaise = Math.round((amt * 100) / (100 + gstRatePercent));
    totalTaxPaise = amt - taxablePaise;
  } else {
    taxablePaise = amt;
    totalTaxPaise = Math.round((amt * gstRatePercent) / 100);
  }
  if (supply === "INTRA_STATE") {
    const half = Math.floor(totalTaxPaise / 2);
    // Keep CGST == SGST by adjusting taxable by at most 1 paisa in inclusive mode when odd,
    // or matching totalTaxPaise = half * 2 in exclusive mode.
    const cgstPaise = half;
    const sgstPaise = half;
    const sumTax = cgstPaise + sgstPaise;
    if (taxInclusive) {
      return {
        taxablePaise: amt - sumTax,
        cgstPaise,
        sgstPaise,
        igstPaise: 0,
        totalTaxPaise: sumTax,
        totalPaise: amt,
      };
    }
    return {
      taxablePaise,
      cgstPaise,
      sgstPaise,
      igstPaise: 0,
      totalTaxPaise: sumTax,
      totalPaise: taxablePaise + sumTax,
    };
  }
  return {
    taxablePaise,
    cgstPaise: 0,
    sgstPaise: 0,
    igstPaise: totalTaxPaise,
    totalTaxPaise,
    totalPaise: taxablePaise + totalTaxPaise,
  };
}

export interface StatutoryDueDate {
  id: string;
  filing: string;
  periodLabel: string;
  dueDateISO: string;
  dueLabel: string;
  daysLeft: number;
  status: "OVERDUE" | "DUE_SOON" | "UPCOMING";
  note: string;
}

function isoDate(y: number, mZeroBased: number, d: number): string {
  const mm = String(mZeroBased + 1).padStart(2, "0");
  const dd = String(d).padStart(2, "0");
  return `${y}-${mm}-${dd}`;
}

function diffDaysUTC(fromISO: string, toISO: string): number {
  const a = Date.parse(`${fromISO}T00:00:00Z`);
  const b = Date.parse(`${toISO}T00:00:00Z`);
  return Math.round((b - a) / 86_400_000);
}

const MONTH_SHORT = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

function formatHumanDate(y: number, mZeroBased: number, d: number): string {
  return `${d} ${MONTH_SHORT[mZeroBased]} ${y}`;
}

function addMonths(y: number, mZeroBased: number, delta: number): [number, number] {
  const total = y * 12 + mZeroBased + delta;
  return [Math.floor(total / 12), ((total % 12) + 12) % 12];
}

/**
 * Generates personalised upcoming Indian statutory due dates (GST GSTR-1/3B/QRMP, TDS 7th, Advance Tax).
 */
export function upcomingComplianceDates(opts?: {
  stateCode?: string;
  qrmp?: boolean;
  today?: Date;
}): StatutoryDueDate[] {
  const today = opts?.today ?? new Date();
  // Convert to IST calendar date
  const ist = new Date(today.getTime() + 5.5 * 3600 * 1000);
  const ty = ist.getUTCFullYear();
  const tm = ist.getUTCMonth();
  const td = ist.getUTCDate();
  const todayISO = isoDate(ty, tm, td);
  const stateCode = (opts?.stateCode ?? "29").padStart(2, "0");
  const qrmp = Boolean(opts?.qrmp);

  const items: StatutoryDueDate[] = [];

  const pushDue = (id: string, filing: string, periodLabel: string, y: number, m: number, d: number, note: string) => {
    const dueDateISO = isoDate(y, m, d);
    const daysLeft = diffDaysUTC(todayISO, dueDateISO);
    if (daysLeft < -7 || daysLeft > 95) return;
    const status: StatutoryDueDate["status"] =
      daysLeft < 0 ? "OVERDUE" : daysLeft <= 7 ? "DUE_SOON" : "UPCOMING";
    items.push({
      id,
      filing,
      periodLabel,
      dueDateISO,
      dueLabel: formatHumanDate(y, m, d),
      daysLeft,
      status,
      note,
    });
  };

  // Monthly filings covering current month & next month (for previous return period)
  for (const offset of [0, 1]) {
    const [fy, fm] = addMonths(ty, tm, offset);
    const [py, pm] = addMonths(fy, fm, -1);
    const prevPeriod = `${MONTH_SHORT[pm]} ${py}`;

    pushDue(
      `tds-${fy}-${fm}`,
      "TDS Deposit (Challan 281)",
      prevPeriod,
      fy,
      fm,
      7,
      "194J / 194C / 192 salary & contractor TDS deducted last month",
    );

    if (!qrmp) {
      pushDue(
        `gstr1-${fy}-${fm}`,
        "GSTR-1 (Outward Supplies)",
        prevPeriod,
        fy,
        fm,
        11,
        "Sales invoices + B2B + Export LUT details so clients get ITC",
      );
      pushDue(
        `gstr3b-${fy}-${fm}`,
        "GSTR-3B (Monthly Summary)",
        prevPeriod,
        fy,
        fm,
        20,
        "Offset output GST with GSTR-2B ITC and pay net balance",
      );
    }
  }

  if (qrmp) {
    // QRMP quarters end Mar(2), Jun(5), Sep(8), Dec(11); due dates fall in Apr(3), Jul(6), Oct(9), Jan(0)
    const gstr3bDay = QRMP_22_STATES.has(stateCode) ? 22 : 24;
    for (let q = 0; q < 5; q++) {
      const dueMonthTotal = ty * 12 + Math.floor(tm / 3) * 3 + q * 3;
      const dy = Math.floor(dueMonthTotal / 12);
      const dm = dueMonthTotal % 12;
      if (dm === 3 || dm === 6 || dm === 9 || dm === 0) {
        const [qEndY, qEndM] = addMonths(dy, dm, -1);
        const [qStartY, qStartM] = addMonths(dy, dm, -3);
        const qLabel = `${MONTH_SHORT[qStartM]}–${MONTH_SHORT[qEndM]} ${qEndY}`;
        pushDue(
          `qrmp-1-${dy}-${dm}`,
          "GSTR-1 (QRMP Quarterly)",
          qLabel,
          dy,
          dm,
          13,
          "Quarterly B2B + B2C invoice upload (IFF optional for M1/M2)",
        );
        pushDue(
          `qrmp-3b-${dy}-${dm}`,
          `GSTR-3B (QRMP State ${stateCode})`,
          qLabel,
          dy,
          dm,
          gstr3bDay,
          `State code ${stateCode} falls on the ${gstr3bDay}th under QRMP`,
        );
      }
    }
  }

  // Indian Advance Tax instalments: Jun 15 (15%), Sep 15 (45%), Dec 15 (75%), Mar 15 (100%)
  const advSchedule: Array<{ m: number; pct: string }> = [
    { m: 5, pct: "15% cumulative" },
    { m: 8, pct: "45% cumulative" },
    { m: 11, pct: "75% cumulative" },
    { m: 2, pct: "100% cumulative" },
  ];
  for (const yr of [ty, ty + 1]) {
    for (const s of advSchedule) {
      pushDue(
        `advtax-${yr}-${s.m}`,
        `Advance Tax (${s.pct})`,
        `FY ${s.m <= 2 ? `${yr - 1}-${String(yr).slice(-2)}` : `${yr}-${String(yr + 1).slice(-2)}`}`,
        yr,
        s.m,
        15,
        "Applies if estimated annual income tax payable exceeds ₹10,000",
      );
    }
  }

  items.sort((a, b) => a.dueDateISO.localeCompare(b.dueDateISO));
  return items.slice(0, 6);
}

export interface EInvoiceCheck {
  eInvoiceMandatory: boolean;
  irp30DayRule: boolean;
  eWayBillRequired: boolean;
  headline: string;
  reasons: string[];
}

export function checkEInvoiceAndEWay(input: {
  annualTurnoverCrores: number;
  transactionType: "B2B" | "B2C" | "EXPORT";
  supplyNature: "SERVICES" | "GOODS";
  invoiceValueINR: number;
  interState?: boolean;
  exemptSector?: boolean;
}): EInvoiceCheck {
  const reasons: string[] = [];
  const b2bOrExport = input.transactionType === "B2B" || input.transactionType === "EXPORT";
  const eInvoiceMandatory = !input.exemptSector && input.annualTurnoverCrores >= 5 && b2bOrExport;
  const irp30DayRule = eInvoiceMandatory && input.annualTurnoverCrores >= 10;
  const eWayBillRequired = input.supplyNature === "GOODS" && input.invoiceValueINR > 50000;

  if (input.exemptSector) {
    reasons.push("Exempt entity class (SEZ Unit, Bank/NBFC/Insurer, GTA, or Passenger Transport).");
  } else if (input.annualTurnoverCrores >= 5 && b2bOrExport) {
    reasons.push(
      `AATO ₹${input.annualTurnoverCrores} Cr crosses ₹5 Cr threshold — generate IRN & QR on NIC/IRP before sharing this ${input.transactionType} invoice.`,
    );
    if (irp30DayRule) {
      reasons.push("AATO ≥ ₹10 Cr: strict 30-day IRP reporting limit applies (late reporting rejected by IRP).");
    }
  } else if (!b2bOrExport) {
    reasons.push("B2C invoices do not require IRN e-invoicing (Dynamic QR applies only above ₹500 Cr).");
  } else {
    reasons.push(`AATO ₹${input.annualTurnoverCrores} Cr is below ₹5 Cr e-invoicing threshold.`);
  }

  if (input.supplyNature === "SERVICES") {
    reasons.push("E-Way Bill is NOT required for pure services / software SAC supplies.");
  } else if (eWayBillRequired) {
    reasons.push(
      `Consignment exceeds ₹50,000${input.interState ? " (inter-state)" : ""} — E-Way Bill Part A + Part B mandatory before dispatch.`,
    );
  } else {
    reasons.push("Goods value ≤ ₹50,000 — E-Way Bill not triggered (check state intra-state limit if higher).");
  }

  const headline = eInvoiceMandatory
    ? eWayBillRequired
      ? "IRN E-Invoice + E-Way Bill Required"
      : "IRN E-Invoice Required"
    : eWayBillRequired
      ? "E-Way Bill Required (No IRN)"
      : "Standard Tax Invoice Sufficient";

  return { eInvoiceMandatory, irp30DayRule, eWayBillRequired, headline, reasons };
}

export function buildPaymentReminderText(opts: {
  companyName: string;
  invoiceNumber: string;
  partyName: string;
  amountDuePaise: number;
  currency?: string;
  dueDate?: string;
  daysOverdue?: number;
  upiId?: string;
  shareUrl?: string;
  tone?: "polite" | "firm";
}): { subject: string; message: string } {
  const amtText = formatPaise(opts.amountDuePaise);
  const overduePart =
    opts.daysOverdue && opts.daysOverdue > 0
      ? ` (overdue by ${opts.daysOverdue} day${opts.daysOverdue === 1 ? "" : "s"})`
      : opts.dueDate
        ? ` (due ${opts.dueDate})`
        : "";
  const isForeign = opts.currency && opts.currency !== "INR";
  const subject =
    opts.tone === "firm"
      ? `Overdue Payment Reminder: Invoice ${opts.invoiceNumber} — ${amtText}`
      : `Payment Reminder: Invoice ${opts.invoiceNumber} from ${opts.companyName}`;

  const lines: string[] = [
    `Hi ${opts.partyName} team,`,
    "",
    opts.tone === "firm"
      ? `Following up on Invoice ${opts.invoiceNumber} for ${amtText}${overduePart}, which remains unpaid in our books.`
      : `Hope you are doing well. Quick reminder regarding Invoice ${opts.invoiceNumber} for ${amtText}${overduePart}.`,
  ];

  if (opts.shareUrl) {
    lines.push(`View & download GST invoice PDF: ${opts.shareUrl}`);
  }
  if (!isForeign && opts.upiId) {
    lines.push(`Pay via UPI: ${opts.upiId}`);
  } else if (isForeign) {
    lines.push(`Currency: ${opts.currency} wire / SWIFT transfer (INR book value ${amtText}).`);
  }
  lines.push("", "Please share the UTR / payment confirmation once remitted so we can mark it settled.", "", `Thanks,`, opts.companyName);
  return { subject, message: lines.join("\n") };
}

export function buildWhatsAppLink(phone: string | undefined, message: string): string {
  const digits = (phone ?? "").replace(/\D/g, "");
  const normalized = digits.length === 10 ? `91${digits}` : digits;
  const encoded = encodeURIComponent(message);
  return normalized ? `https://wa.me/${normalized}?text=${encoded}` : `https://wa.me/?text=${encoded}`;
}
